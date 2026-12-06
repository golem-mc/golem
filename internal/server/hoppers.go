package server

import (
	"cmp"
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

// Take container locks in transfer order and release them before notifying viewers.

func oppositeFace(face int32) int32 {
	switch face {
	case protocol.FaceBottom:
		return protocol.FaceTop
	case protocol.FaceTop:
		return protocol.FaceBottom
	case protocol.FaceNorth:
		return protocol.FaceSouth
	case protocol.FaceSouth:
		return protocol.FaceNorth
	case protocol.FaceWest:
		return protocol.FaceEast
	default:
		return protocol.FaceWest
	}
}

func faceOffset(x, y, z int32, face int32) (int32, int32, int32) {
	offset := protocol.FaceOffset[face]
	return x + offset[0], y + offset[1], z + offset[2]
}

func faceStep(face int32) (int32, int32, int32) {
	offset := protocol.FaceOffset[face]
	return offset[0], offset[1], offset[2]
}

func stateFacing(id uint16) int32 {
	if !registry.StateHasFacing(id) {
		return protocol.FaceBottom
	}
	return int32(registry.StateFacing(id))
}

func containerBlockEntity(w *world.World, x, y, z int32) *world.BlockEntity {
	be := w.BlockEntity(x, y, z)
	if be == nil {
		return nil
	}
	if world.ContainerSize(be.Kind) == 0 {
		return nil
	}
	return be
}

type containerTarget interface {
	use(w *world.World, move containerMove) bool
	entity() *world.BlockEntity
	sync(s *Server, w *world.World)
	settle(s *Server, w *world.World)
}

type singleTarget struct{ be *world.BlockEntity }

type bookshelfTarget struct {
	singleTarget
	slot int
}

type bookshelfTransferSlots struct {
	blockEntitySlots
	slot *int
}

func (b bookshelfTransferSlots) Put(slot int, stack protocol.ItemStack) {
	b.blockEntitySlots.Put(slot, stack)
	*b.slot = slot
}

func (b bookshelfTransferSlots) AdjustCount(slot int, delta int32) {
	b.blockEntitySlots.AdjustCount(slot, delta)
	*b.slot = slot
}

func blockEntityTarget(be *world.BlockEntity) containerTarget {
	target := singleTarget{be}
	if be.Kind == world.KindChiseledBookshelf {
		return &bookshelfTarget{singleTarget: target, slot: -1}
	}
	return target
}

type pairTarget [2]*world.BlockEntity

type containerMove struct {
	self  blockEntitySlots
	pull  bool
	face  int32
	fn    func(inventory.Block)
	cache *world.HopperTargetCache

	gate inventory.Gate
}

func applyContainerMove[B inventory.Block](move containerMove, slots B, entity *world.BlockEntity) bool {
	if move.fn != nil {
		move.fn(slots)
		return false
	}
	var moved, intoEmpty bool
	if move.pull {
		moved, intoEmpty = inventory.SuckGated(slots, move.self, move.gate)
		if intoEmpty {
			move.self.be.HopperReceived(entity)
		}
	} else {
		moved, intoEmpty = inventory.EjectGated(move.self, slots, move.face, move.gate)
		if intoEmpty && entity != nil {
			entity.HopperReceived(move.self.be)
		}
	}
	return moved
}

func (t singleTarget) use(w *world.World, move containerMove) (moved bool) {
	t.be.UseLiveSlots(func(b *world.BlockEntity) {
		moved = applyContainerMove(move, containerSlots(b, w), b)
	})
	return moved
}

func (t *bookshelfTarget) use(w *world.World, move containerMove) (moved bool) {
	t.be.UseLive(func(b *world.BlockEntity) {
		moved = applyContainerMove(move, bookshelfTransferSlots{containerSlots(b, w), &t.slot}, b)
	})
	return moved
}

func (t *pairTarget) use(w *world.World, move containerMove) (moved bool) {
	t[0].UseLiveSlots(func(right *world.BlockEntity) {
		t[1].UseLiveSlots(func(left *world.BlockEntity) {
			moved = applyContainerMove(move, doubleChestSlots(right, left, w), right)
		})
	})
	return moved
}

func (t singleTarget) entity() *world.BlockEntity { return t.be }
func (t *pairTarget) entity() *world.BlockEntity  { return t[0] }

func (t singleTarget) sync(s *Server, w *world.World) {
	s.syncContainerViewers(w, t.be.X, t.be.Y, t.be.Z)
}
func (t *pairTarget) sync(s *Server, w *world.World) {
	for _, be := range t {
		singleTarget{be}.sync(s, w)
	}
}

func (t singleTarget) settle(s *Server, w *world.World) {
	be := t.be
	switch be.Kind {
	case world.KindJukebox:
		s.syncJukeboxRecord(w, be)
	case world.KindDecoratedPot:
		s.broadcastBlockEntity(w, be.X, be.Y, be.Z, be)
	case world.KindShelf:
		s.broadcastBlockEntity(w, be.X, be.Y, be.Z, be)
		s.shelfActivated(w, be.X, be.Y, be.Z)
	}
}

func (s *Server) shelfActivated(w *world.World, x, y, z int32) {
	s.gameEvent(w, world.GameEventBlockActivate, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5,
		rules.GameEventContext{Affected: w.BlockAt(x, y, z)})
}
func (t *bookshelfTarget) settle(s *Server, w *world.World) {
	if t.slot >= 0 {
		s.setBookshelfState(w, t.be, t.slot)
	}
}

func (t *pairTarget) settle(s *Server, w *world.World) {
	for _, be := range t {
		singleTarget{be}.settle(s, w)
	}
}

// Settle the composter after releasing the hopper lock, since a block change wakes the engine.
type composterTarget struct {
	x, y, z int32

	moves inventory.ComposterMoves
}

func (t *composterTarget) use(w *world.World, move containerMove) bool {
	state := w.BlockAt(t.x, t.y, t.z)
	if registry.BlockOf(state) != registry.BlockComposter {
		return false
	}
	level, _ := registry.StateInt(state, registry.PropLevel)
	switch level {
	case 8:
		return applyContainerMove(move, t.moves.Output(protocol.ItemStack{ItemID: int32(registry.ItemBoneMeal), Count: 1}), nil)
	case 7:
		return applyContainerMove(move, inventory.ComposterFull{}, nil)
	default:
		return applyContainerMove(move, t.moves.Input(), nil)
	}
}

func (t *composterTarget) entity() *world.BlockEntity { return nil }

func (t *composterTarget) sync(*Server, *world.World) {}

func (t *composterTarget) settle(s *Server, w *world.World) {
	if t.moves.Received != nil {
		s.composterFed(w, t.x, t.y, t.z, *t.moves.Received)
	}
	if t.moves.Emptied {
		s.composterEmptied(w, t.x, t.y, t.z)
	}
}

func (s *Server) containerAt(w *world.World, x, y, z int32) containerTarget {
	return s.containerAtExcept(w, x, y, z, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, nil)
}

func (s *Server) containerAtExcept(w *world.World, x, y, z int32, cx, cy, cz float64, self *minecartEntity) containerTarget {
	if target := blockContainerAt(w, x, y, z); target != nil {
		return target
	}
	return s.entityContainerAt(w, cx, cy, cz, self)
}

var containerBlocks = registry.BlocksOf(func(b registry.Block) bool {
	kind, ok := containerEntityKindOf(b)
	return ok && world.ContainerSize(kind) > 0
})

func blockContainerAt(w *world.World, x, y, z int32) containerTarget {
	return blockContainerForState(w, x, y, z, w.BlockAt(x, y, z))
}

func blockContainerForState(w *world.World, x, y, z int32, state uint16) containerTarget {
	block := registry.BlockOf(state)
	if block == registry.BlockComposter {
		return &composterTarget{x: x, y: y, z: z}
	}
	if !containerBlocks[block] {
		return nil
	}
	be := containerBlockEntity(w, x, y, z)
	if be == nil {
		return nil
	}
	if !world.IsChestBlock(block) {
		return blockEntityTarget(be)
	}
	if first, second, ok := w.ChestPairForState(x, y, z, state); ok {
		right := containerBlockEntity(w, first[0], first[1], first[2])
		left := containerBlockEntity(w, second[0], second[1], second[2])
		if right != nil && left != nil {
			return &pairTarget{right, left}
		}
	}
	return singleTarget{be}
}

func (s *Server) composterFed(w *world.World, x, y, z int32, fed protocol.ItemStack) {
	one := fed
	one.Count = min(one.Count, 1)
	state := w.BlockAt(x, y, z)
	ctx := s.blockInteractLootContext(w, x, y, z, state, protocol.ItemStack{}, rules.LootEntity{})
	after, inserted, used := rules.ComposterInsert(state, one, &ctx, s.levelRng)
	if !used || !inserted {
		s.spawnPoppedItem(w, x, y, z, one)
		return
	}
	rose := int32(0)
	if after != state {
		rose = 1
		s.setComposterLevel(w, x, y, z, after)
	}
	s.broadcastLevelEvent(w,
		rules.LevelEventComposterFill, x, y, z, rose)
}

func (s *Server) composterEmptied(w *world.World, x, y, z int32) {
	if !rules.ComposterReady(w.BlockAt(x, y, z)) {
		return
	}
	s.setComposterLevel(w, x, y, z, registry.BlockComposter.DefaultState())
}

func (s *Server) setComposterLevel(w *world.World, x, y, z int32, state uint16) {
	s.setBlockAndTell(w, x, y, z, state)
	s.gameEvent(w, rules.GameEventBlockChange, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, rules.GameEventContext{Affected: state})
}

func pourInto[B inventory.Block](src, into *world.BlockEntity, dest B, stack protocol.ItemStack, face int32, throughFace bool) protocol.ItemStack {
	left, intoEmpty := inventory.AddItem(dest, stack, face, throughFace)
	if intoEmpty && into != nil {
		into.HopperReceived(src)
	}
	return left
}

// Release the hopper lock before syncing viewers or settling the composter.
func (s *Server) tickHopper(w *world.World, be *world.BlockEntity, age int64) {
	var gate *hopperGate
	if s.hopperListening() {
		var due bool
		be.Tick(func(b *world.BlockEntity) bool {
			due = b.Cooldown <= 1
			if !due {
				b.HopperReady(age)
			}
			return false
		})
		if !due {
			return
		}
		gate = s.askHopper(w, be)
	}
	var synced [1]*world.BlockEntity
	var turn hopperTurn
	// Revalidate the hopper after locking so a concurrent break cannot duplicate its items.
	be.Tick(func(b *world.BlockEntity) bool {
		if !b.HopperReady(age) {
			return false
		}
		state, stamp := hopperSelf(w, b)
		if !registry.StateEnabled(state) {
			return true
		}
		s.hopperStep(w, b, state, stamp, gate, &turn)
		if turn.moved || (gate != nil && gate.vetoed()) {
			b.Cooldown = world.HopperMoveInterval
			if !turn.moved {
				w.Touch(b.X, b.Y, b.Z)
			}
		}
		if turn.moved || turn.partial {
			synced[0] = b
		}
		return false
	})
	if gate != nil {
		gate.release()
	}
	if !turn.moved && !turn.partial {
		return
	}
	sets := [2]containerTarget{turn.pushed, turn.pulled}
	if c := synced[0]; c != nil {
		s.syncContainerViewers(w, c.X, c.Y, c.Z)
	}
	for _, target := range sets {
		if target != nil {
			target.sync(s, w)
		}
	}
	for _, target := range sets {
		if target != nil {
			target.settle(s, w)
		}
	}
	s.notifyItemsAbsorbed(w, turn.taken, turn.shrunk)
}

type hopperTurn struct {
	moved, partial bool
	pushed, pulled containerTarget
	taken          *itemEntity
	shrunk         []*itemEntity
}

func (s *Server) hopperStep(w *world.World, b *world.BlockEntity, state uint16, stamp world.ContainerStamp, gate *hopperGate, t *hopperTurn) {
	self := containerSlots(b, w)
	tags := registry.TagsGeneration()
	if b.FilledSlots() != 0 {
		t.pushed = s.hopperEject(w, self, stateFacing(state), stamp, tags, gate)
		t.moved = t.pushed != nil
	}
	if !b.HopperFull() {
		var suckMoved bool
		suckMoved, t.pulled, t.partial, t.taken, t.shrunk = s.hopperSuck(w, self, stamp, tags, gate)
		t.moved = suckMoved || t.moved
	}
}

func (s *Server) hopperEject(w *world.World, self blockEntitySlots, face int32, selfStamp world.ContainerStamp, tags uint64, gate *hopperGate) containerTarget {
	b := self.be
	tx, ty, tz := faceOffset(b.X, b.Y, b.Z, face)
	cache := &b.HopperTargets.Push
	stamp := selfStamp
	if tx>>4 != b.X>>4 || tz>>4 != b.Z>>4 {
		stamp = w.ContainerStamp(tx, tz)
	}
	hopperRefresh(w, cache, tx, ty, tz, stamp, tags)
	move := containerMove{self: self, face: oppositeFace(face)}
	var slot *moveGate
	if gate != nil {
		slot = &gate.push
	}
	target, moved, _ := s.hopperMove(w, cache, tx, ty, tz, move, slot)
	if !moved {
		return nil
	}
	return target
}

func (s *Server) hopperSuck(w *world.World, self blockEntitySlots, stamp world.ContainerStamp, tags uint64, gate *hopperGate) (moved bool, pulled containerTarget, partial bool, taken *itemEntity, shrunk []*itemEntity) {
	b := self.be
	cache := &b.HopperTargets.Pull
	hopperRefresh(w, cache, b.X, b.Y+1, b.Z, stamp, tags)
	move := containerMove{self: self, pull: true}
	var slot *moveGate
	if gate != nil {
		slot = &gate.pull
	}
	above, moved, skipped := s.hopperMove(w, cache, b.X, b.Y+1, b.Z, move, slot)
	if moved {
		return true, above, false, nil, nil
	}
	if skipped || above != nil || cache.MouthBlocked {
		return false, nil, false, nil, nil
	}
	if s.itemCount.Load() == 0 {
		return false, nil, false, nil, nil
	}
	x0, y0, z0, x1, y1, z1 := b.HopperSuckBox()
	if !s.itemsOverColumn(w, b, entity.NewAABB(x0, y0, z0, x1, y1, z1)) {
		return false, nil, false, nil, nil
	}
	var buf [64]*itemEntity
	for _, it := range s.itemEntitiesIn(buf[:0], w, x0, y0, z0, x1, y1, z1) {
		if it.item.Stack.Empty() {
			continue
		}
		if gate != nil {
			cancelled, decided := gate.pickup[it]
			if gate.probing {
				if !decided {
					gate.pending = it
					return false, nil, false, nil, nil
				}
				if !cancelled {
					return false, nil, false, nil, nil
				}
			}
			if cancelled {
				continue
			}
		}
		left := pourInto(nil, b, self, it.item.Stack, 0, false)
		if left.Empty() {
			it.item.Dead = true
			return true, nil, false, it, shrunk
		}
		it.item.Stack = left
		shrunk = append(shrunk, it)
		partial = true
	}
	return false, nil, partial, nil, shrunk
}

func (s *Server) notifyItemsAbsorbed(w *world.World, taken *itemEntity, shrunk []*itemEntity) {
	if taken == nil && len(shrunk) == 0 {
		return
	}
	var buf [64]*client
	recipients := buf[:0]
	var removedID int32
	var updates []itemMetadataUpdate
	s.itemsMu.Lock()
	if taken != nil {
		s.itemHasDead = true
		s.entityDestroyed(taken.uuid)
		removedID = taken.item.ID
		for c := range taken.tracked.clients() {
			recipients = append(recipients, c)
		}
	}
	for _, it := range shrunk {
		watchers := trackedWatchers(it.tracked)
		if len(watchers) == 0 {
			continue
		}
		updates = append(updates, itemMetadataUpdate{it: it, metadata: itemMetadataPayload(it), watchers: watchers})
	}
	s.itemsMu.Unlock()

	if len(recipients) > 0 {
		data := removeEntitiesPayload([]int32{removedID})
		sendPacketsToAll(w, recipients, []outbound{{id: protocol.IDPlayRemoveEntities, data: data}})
	}
	s.sendItemMetadata(updates)
}

func itemChunkArea(minX, minZ, maxX, maxZ float64) chunkArea {
	return chunkArea{
		minX: world.ChunkOf(minX - entity.ItemHalfSize),
		minZ: world.ChunkOf(minZ - entity.ItemHalfSize),
		maxX: world.ChunkOf(maxX + entity.ItemHalfSize),
		maxZ: world.ChunkOf(maxZ + entity.ItemHalfSize),
	}
}

func (s *Server) itemEntitiesIn(dst []*itemEntity, w *world.World, minX, minY, minZ, maxX, maxY, maxZ float64) []*itemEntity {
	found := dst[:0]
	if minX >= maxX || minY >= maxY || minZ >= maxZ {
		return found
	}
	area := itemChunkArea(minX, minZ, maxX, maxZ)
	box := entity.NewAABB(minX, minY, minZ, maxX, maxY, maxZ)
	s.itemsMu.Lock()
	defer s.itemsMu.Unlock()
	var prevSec int64
	var prevOrder uint64
	needsSort := false
	for pos := range area.each {
		for it := range s.itemChunks.In(pos) {
			if !it.liveIn(w) || !box.CrossesBounds(it.item.BlastBox()) {
				continue
			}
			if !needsSort {
				sec := world.PackSectionPos(pos.X, world.ChunkOf(it.item.Y-entity.ItemHalfSize), pos.Z)
				needsSort = len(found) > 0 && (sec < prevSec || sec == prevSec && it.sectionOrder < prevOrder)
				prevSec, prevOrder = sec, it.sectionOrder
			}
			found = append(found, it)
		}
	}
	if needsSort {
		slices.SortFunc(found, func(a, b *itemEntity) int {
			return cmp.Or(cmp.Compare(itemSectionOf(a), itemSectionOf(b)), cmp.Compare(a.sectionOrder, b.sectionOrder))
		})
	}
	return found
}

func (it *itemEntity) liveIn(w *world.World) bool {
	return it.w == w && !it.item.Dead
}

func (s *Server) syncContainerViewers(w *world.World, x, y, z int32) {
	var slots []protocol.ItemStack
	read := false
	s.containerViewers(w, x, y, z, nil, func(c *client) {
		window := c.openContainerWindow()
		if window == nil {
			return
		}
		if !read {
			be := w.BlockEntity(x, y, z)
			if be == nil {
				return
			}
			read = true
			be.Use(func(b *world.BlockEntity) {
				slots = slices.Clone(b.Slots)
			})
		}
		c.sendContainerChanges(window, window.slotBase(x, y, z), slots)
	})
}

// itemsMu guards the section and column indices.
type itemColumns struct {
	w       *world.World
	cols    map[int64]struct{}
	scanned map[world.ChunkPos]uint8
}

const (
	chunkQueried uint8 = iota + 1
	chunkIndexed
)

func (c *itemColumns) add(it *itemEntity) {
	if it.w != c.w || it.item.Dead {
		return
	}
	x0, y0, z0, x1, y1, z1 := it.item.BlastBox()
	minY := max(math.Floor(y0)-1, float64(c.w.MinY()))
	maxY := min(math.Floor(y1), float64(c.w.MaxY()-1))
	if minY > maxY {
		return
	}
	for x := int32(math.Floor(x0)); x <= int32(math.Floor(x1)); x++ {
		for z := int32(math.Floor(z0)); z <= int32(math.Floor(z1)); z++ {
			for y := int32(minY); y <= int32(maxY); y++ {
				c.cols[entity.PackBlockPos(x, y, z)] = struct{}{}
			}
		}
	}
}

func (s *Server) indexItemColumns(w *world.World) {
	s.itemsMu.Lock()
	defer s.itemsMu.Unlock()
	idx := &s.itemColBuffer
	idx.w = w
	if idx.cols == nil {
		idx.cols = make(map[int64]struct{})
		idx.scanned = make(map[world.ChunkPos]uint8)
	} else {
		clear(idx.cols)
		clear(idx.scanned)
	}
	s.itemCols = idx
	s.itemCount.Store(int32(len(s.items)))
}

func (s *Server) dropItemColumns() {
	s.itemsMu.Lock()
	s.itemCols = nil
	s.itemsMu.Unlock()
}

func (s *Server) itemsOverColumn(w *world.World, h *world.BlockEntity, box entity.AABB) bool {
	s.itemsMu.Lock()
	defer s.itemsMu.Unlock()
	if len(s.items) == 0 {
		return false
	}
	idx := s.itemCols
	if idx == nil || idx.w != w {
		return true
	}
	bx0, _, bz0, bx1, _, bz1 := box.Corners()
	hit := false
	for pos := range itemChunkArea(bx0, bz0, bx1, bz1).each {
		switch idx.scanned[pos] {
		case 0:
			idx.scanned[pos] = chunkQueried
			if hit {
				continue
			}
			for it := range s.itemChunks.In(pos) {
				if it.liveIn(w) && box.CrossesBounds(it.item.BlastBox()) {
					hit = true
					break
				}
			}
		case chunkQueried:
			idx.scanned[pos] = chunkIndexed
			for it := range s.itemChunks.In(pos) {
				idx.add(it)
			}
		}
	}
	_, ok := idx.cols[entity.PackBlockPos(h.X, h.Y, h.Z)]
	return hit || ok
}
