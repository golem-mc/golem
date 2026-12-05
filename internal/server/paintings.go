package server

import (
	"math"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func paintingCandidate(variant int32) (rules.PaintingCandidate, bool) {
	width, height, ok := registry.PaintingSize(variant)
	return rules.PaintingCandidate{Variant: variant, Width: width, Height: height}, ok
}

type paintingEntity struct {
	entityCounters
	entity.Filing
	id      int32
	uuid    uuid.UUID
	w       *world.World
	variant int32
	dir     int32
	x, y, z int32

	width, height int32

	minX, minY, minZ, maxX, maxY, maxZ float64

	checkInterval int
	neighboursGen uint64

	invulnerable bool
	bodyTrack[struct{}]

	tags nbt.StringSet

	custom customName
	look   entityLook
}

var paintingTracker = trackedKind[*paintingEntity, struct{}]{
	admitsType:  func(typ string) bool { return typ == paintingEntityID },
	rangeChunks: registry.EntityTypePainting.Size().TrackingRange,
	lock:        func(s *Server) *sync.Mutex { return &s.paintingsMu },
	list:        func(s *Server) *[]*paintingEntity { return &s.paintings },
	chunks:      func(s *Server) *entity.ChunkIndex[*paintingEntity] { return &s.paintingChunks },
	filing:      func(it *paintingEntity) *entity.Filing { return &it.Filing },
	uuid:        func(it *paintingEntity) uuid.UUID { return it.uuid },
	listed:      func(*Server, *paintingEntity) { hangingChanged() },
	anchor:      func(it *paintingEntity) (float64, float64) { return paintingCentreX(it), paintingCentreZ(it) },
	track:       func(p *paintingEntity) *bodyTrack[struct{}] { return &p.bodyTrack },
	world:       func(p *paintingEntity) *world.World { return p.w },
	id:          func(p *paintingEntity) int32 { return p.id },
	dead:        func(*paintingEntity) bool { return false },
	pose: func(p *paintingEntity) bodyPose {
		return bodyPose{x: float64(p.x), y: float64(p.y), z: float64(p.z)}
	},
	pairing: paintingPairing,
}

func sendPainting(w *world.World, shown []outbound, watching []*client) {
	sendPacketsToAll(w, watching, shown)
}

func newPainting(id int32, identity uuid.UUID, w *world.World, x, y, z, dir, variant, width, height int32) *paintingEntity {
	p := &paintingEntity{
		id: id, uuid: identity, w: w,
		variant: variant, dir: dir, x: x, y: y, z: z,
		width: width, height: height,
	}
	p.minX, p.minY, p.minZ, p.maxX, p.maxY, p.maxZ = rules.PaintingBox(x, y, z, dir, width, height)
	return p
}

func isDiode(state uint16) bool {
	block := registry.BlockOf(state)
	return block == registry.BlockRepeater || block == registry.BlockComparator
}

func paintingSurvives(w *world.World, x, y, z, dir, width, height int32, others []*paintingEntity, frames []*frameEntity) bool {
	minX, minY, minZ, maxX, maxY, maxZ := rules.PaintingBox(x, y, z, dir, width, height)
	if w.BoxCollides(minX, minY, minZ, maxX, maxY, maxZ) {
		return false
	}
	for _, cell := range rules.PaintingSupportCells(x, y, z, dir, width, height) {
		if state := w.BlockAt(cell[0], cell[1], cell[2]); !registry.IsSolid(state) && !isDiode(state) {
			return false
		}
	}
	for _, p := range others {
		if rules.BoxesIntersect(
			[3]float64{minX, minY, minZ}, [3]float64{maxX, maxY, maxZ},
			[3]float64{p.minX, p.minY, p.minZ}, [3]float64{p.maxX, p.maxY, p.maxZ}) {
			return false
		}
	}
	for _, o := range frames {
		if rules.BoxesIntersect(
			[3]float64{minX, minY, minZ}, [3]float64{maxX, maxY, maxZ},
			[3]float64{o.minX, o.minY, o.minZ}, [3]float64{o.maxX, o.maxY, o.maxZ}) {
			return false
		}
	}
	return true
}

func (s *Server) hangPainting(w *world.World, x, y, z, dir int32, stack protocol.ItemStack) (paintingTell, bool) {
	return s.hangPaintingWhere(w, x, y, z, dir, stack,
		func(id int32, others []*paintingEntity, frames []*frameEntity) (rules.PaintingCandidate, bool) {
			dice := newDice(s.entitySeed(id))
			placeable := registry.PaintingVariantTagIDs("minecraft:placeable")
			candidates := make([]rules.PaintingCandidate, 0, len(placeable))
			for _, variant := range placeable {
				if c, ok := paintingCandidate(variant); ok {
					candidates = append(candidates, c)
				}
			}
			return rules.ChoosePainting(candidates,
				func(c rules.PaintingCandidate) bool {
					return paintingSurvives(w, x, y, z, dir, c.Width, c.Height, others, frames)
				},
				func(n int) int { return dice.Intn(n) })
		})
}

func (s *Server) hangPaintingVariant(w *world.World, x, y, z, dir int32, candidate rules.PaintingCandidate, stack protocol.ItemStack) (paintingTell, bool) {
	return s.hangPaintingWhere(w, x, y, z, dir, stack,
		func(_ int32, others []*paintingEntity, frames []*frameEntity) (rules.PaintingCandidate, bool) {
			if !paintingSurvives(w, x, y, z, dir, candidate.Width, candidate.Height, others, frames) {
				return rules.PaintingCandidate{}, false
			}
			return candidate, true
		})
}

func (s *Server) hangPaintingWhere(w *world.World, x, y, z, dir int32, stack protocol.ItemStack, choose func(id int32, others []*paintingEntity, frames []*frameEntity) (rules.PaintingCandidate, bool)) (paintingTell, bool) {
	id := s.nextEntity()
	s.mu.RLock()
	watchers := s.trackingWatchersLocked()

	s.paintingsMu.Lock()
	s.framesMu.Lock()
	others, frames := s.hangingNearCell(w, x, z)
	chosen, ok := choose(id, others, frames)
	if !ok {
		s.framesMu.Unlock()
		s.paintingsMu.Unlock()
		s.mu.RUnlock()
		return paintingTell{}, false
	}
	p := newPainting(id, uuid.New(), w, x, y, z, dir, chosen.Variant, chosen.Width, chosen.Height)
	if tag := itemEntityTag(paintingTag(p).Entries(), stack, protocol.EntityTypePainting); tag != nil {
		if loaded := paintingOfTag(s, w, tag); loaded != nil {
			loaded.id = id
			p = loaded
			others, frames := s.hangingNearCell(w, p.x, p.z)
			if !paintingSurvives(w, p.x, p.y, p.z, p.dir, p.width, p.height, others, frames) {
				s.framesMu.Unlock()
				s.paintingsMu.Unlock()
				s.mu.RUnlock()
				return paintingTell{}, false
			}
		}
	}
	s.registerPaintingLocked(p)
	watching := paintingTracker.showLocked(p, watchers)
	tell := paintingTellOf(p)
	shown := paintingPairing(p)
	s.framesMu.Unlock()
	s.paintingsMu.Unlock()
	s.mu.RUnlock()

	sendPainting(w, shown, watching)
	return tell, true
}

func (s *Server) summonPainting(w *world.World, _ plugin.SpawnReason, _ string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	compound := summonTag(tag, paintingEntityID, x, y, z)
	compound["block_pos"] = nbt.IntArray{rules.BlockOf(x), rules.BlockOf(y), rules.BlockOf(z)}
	if woken, fresh := s.wakeChunkOnce(s.dimensionOfWorld(w),
		world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}); fresh {
		s.registerWake(woken)
	}
	pos := world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}
	w.Acquire(pos)
	p := paintingOfTag(s, w, compound)
	w.Release(pos)
	if p == nil {
		return 0, uuid.Nil, errNotSimulated
	}
	if s.summonDuplicate(p.uuid) {
		return 0, uuid.Nil, command.ErrDuplicateUUID
	}
	s.registerPainting(p)
	return p.id, p.uuid, nil
}

func (s *Server) registerPainting(p *paintingEntity) {
	s.mu.RLock()
	watchers := s.trackingWatchersLocked()

	s.paintingsMu.Lock()
	s.registerPaintingLocked(p)
	watching := paintingTracker.showLocked(p, watchers)
	shown := paintingPairing(p)
	s.paintingsMu.Unlock()
	s.mu.RUnlock()

	sendPainting(p.w, shown, watching)
}

func (s *Server) registerPaintingLocked(p *paintingEntity) {
	s.paintings = append(s.paintings, p)
	paintingTracker.file(s, p)
}

var hangingGen atomic.Uint64

func hangingChanged() { hangingGen.Add(1) }

// Hold both kind locks and consume the slices before the next call reuses them.
func (s *Server) hangingNear(w *world.World, minX, minZ, maxX, maxZ float64) ([]*paintingEntity, []*frameEntity) {
	paintings, frames := s.hangingScratchP[:0], s.hangingScratchF[:0]
	for pos := range s.paintingChunks.ChunksIn(entity.ChunkAt(minX-2, minZ-2), entity.ChunkAt(maxX+2, maxZ+2)) {
		for p := range s.paintingChunks.In(pos) {
			if p.w == w && p.maxX >= minX && p.minX <= maxX && p.maxZ >= minZ && p.minZ <= maxZ && !p.held && !paintingTracker.dead(p) {
				paintings = append(paintings, p)
			}
		}
	}
	for pos := range s.frameChunks.ChunksIn(entity.ChunkAt(minX-0.5, minZ-0.5), entity.ChunkAt(maxX+0.5, maxZ+0.5)) {
		for f := range s.frameChunks.In(pos) {
			if f.w == w && f.maxX >= minX && f.minX <= maxX && f.maxZ >= minZ && f.minZ <= maxZ && !f.held && !frameTracker.dead(f) {
				frames = append(frames, f)
			}
		}
	}
	s.hangingScratchP, s.hangingScratchF = paintings, frames
	return paintings, frames
}

func (s *Server) hangingNearCell(w *world.World, x, z int32) ([]*paintingEntity, []*frameEntity) {
	return s.hangingNear(w, float64(x-4), float64(z-4), float64(x+5), float64(z+5))
}

func (c *client) placePainting(hand, x, y, z, face int32) (handled bool, err error) {
	c.useSwing = swingNone
	stack := c.heldItem(hand)
	if registry.Item(stack.ItemID) != registry.ItemPainting {
		return false, nil
	}
	if face == protocol.FaceTop || face == protocol.FaceBottom {
		c.useSwing = swingNone
		return true, nil
	}
	w := c.theWorld()
	off := protocol.FaceOffset[face]
	hx, hy, hz := x+off[0], y+off[1], z+off[2]
	var tell paintingTell
	var ok bool
	if variant, named := stack.PaintingVariantOf(); named {
		if candidate, sized := paintingCandidate(variant); sized {
			tell, ok = c.srv.hangPaintingVariant(w, hx, hy, hz, face, candidate, stack)
		} else {
			tell, ok = c.srv.hangPainting(w, hx, hy, hz, face, stack)
		}
	} else {
		tell, ok = c.srv.hangPainting(w, hx, hy, hz, face, stack)
	}
	if !ok {
		c.useSwing = swingNone
		return true, nil
	}
	if !c.srv.hangingPlaced(c, w, tell.uuid, tell.id, x, y, z, face) {
		return true, nil
	}
	if !tell.silent {
		c.srv.broadcastNear(w, tell.centreX, tell.centreY, tell.centreZ,
			soundRange(1.0), protocol.IDPlaySoundEffect,
			soundEffectIDAt(soundPaintingPlace, protocol.SoundCategoryNeutral,
				tell.centreX, tell.centreY, tell.centreZ, 1.0, 1.0))
	}
	c.gameEventAt(rules.GameEventEntityPlace, tell.centreX, tell.centreY, tell.centreZ, 0)
	c.useSwing = swingPredicted
	c.awardUsedHeld(hand)
	if c.player.GameMode() != protocol.GameModeCreative {
		if err := c.consumeHeld(hand); err != nil {
			return true, err
		}
	}
	return true, nil
}

func (c *client) attackPainting(target int32) bool {
	s := c.srv
	s.paintingsMu.Lock()
	p := s.paintingByIDLocked(c.theWorld(), target)
	if p == nil {
		s.paintingsMu.Unlock()
		return false
	}
	creative := c.player.GameMode() == protocol.GameModeCreative
	inReach := c.withinAttackRange(p.minX, p.minY, p.minZ, p.maxX, p.maxY, p.maxZ)
	if inReach && !c.mayInteractAt(p.x, p.z) {
		s.paintingsMu.Unlock()
		return true
	}
	refused := inReach && p.invulnerable && !creative
	var tell paintingTell
	if inReach && !refused {
		tell = paintingTellOf(p)
		if !s.removePaintingAsked(p, removedByEntity(c.player.UUID)) {
			return true
		}
	} else {
		s.paintingsMu.Unlock()
	}
	switch {
	case refused:
		c.attackSound(soundAttackNoDamage)
	case inReach:
		s.nonLivingDied(tell.w, tell.centreX, tell.centreY, tell.centreZ, rules.GameEventContext{})
		s.breakPaintingTail(tell, creative)
	}
	return true
}

func (s *Server) paintingByIDLocked(w *world.World, id int32) *paintingEntity {
	for _, p := range s.paintings {
		if p.id == id && p.w == w {
			return p
		}
	}
	return nil
}

func (s *Server) unlistPaintingLocked(p *paintingEntity) {
	paintingTracker.unfile(p)
	s.paintings = slices.DeleteFunc(s.paintings, func(o *paintingEntity) bool { return o == p })
}

func (s *Server) removePaintingLocked(p *paintingEntity) {
	s.unlistPaintingLocked(p)
	s.entityDestroyed(p.uuid)
}

func (s *Server) killPainting(p *paintingEntity) {
	s.paintingsMu.Lock()
	s.removePaintingLocked(p)
	s.paintingsMu.Unlock()
	s.broadcastWorld(p.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{p.id}))
}

func (s *Server) teleportPainting(p *paintingEntity, to player.Position, by string) {
	x, y, z := int32(math.Floor(to.X)), int32(math.Floor(to.Y)), int32(math.Floor(to.Z))
	paintingTracker.teleport(s, p, func() {
		p.x, p.y, p.z = x, y, z
		p.minX, p.minY, p.minZ, p.maxX, p.maxY, p.maxZ = rules.PaintingBox(x, y, z, p.dir, p.width, p.height)
		p.Refile(entity.ChunkAt(paintingCentreX(p), paintingCentreZ(p)))
		hangingChanged()
	})
}

func (s *Server) paintingTwinAt(p *paintingEntity, to *dimension, pos player.Position) *paintingEntity {
	tag := paintingTag(p)
	tag.Set("Pos", vec3Tag(pos.X, pos.Y, pos.Z))
	tag.Set("block_pos", nbt.IntArray{rules.BlockOf(pos.X), rules.BlockOf(pos.Y), rules.BlockOf(pos.Z)})
	return paintingOfTag(s, to.w, tag.Entries())
}

func (s *Server) breakPaintingTail(tell paintingTell, dropless bool) {
	s.broadcastWorld(tell.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{tell.id}))
	if !tell.w.BoolRule(world.RuleEntityDrops) {
		return
	}
	if !tell.silent {
		s.broadcastNear(tell.w, tell.centreX, tell.centreY, tell.centreZ,
			soundRange(1.0), protocol.IDPlaySoundEffect,
			soundEffectIDAt(soundPaintingBreak, protocol.SoundCategoryNeutral,
				tell.centreX, tell.centreY, tell.centreZ, 1.0, 1.0))
	}
	if dropless {
		return
	}
	item := int32(registry.ItemPainting)
	s.spawnHangingDrop(tell.w, tell.dir, tell.centreX, tell.centreY, tell.centreZ,
		protocol.ItemStack{ItemID: item, Count: 1, CustomName: customNameText(tell.custom.tag())})
}

type paintingHit struct {
	hitSound   registry.Sound
	damageType registry.DamageType
	w          *world.World
	paintingID int32
	dropless   bool
	mob        bool
	arrow      *arrowEntity
}

func (s *Server) hitPainting(hit paintingHit) bool {
	s.paintingsMu.Lock()
	p := s.paintingByIDLocked(hit.w, hit.paintingID)
	if p == nil {
		s.paintingsMu.Unlock()
		return true
	}
	if (p.invulnerable && !hit.dropless && !rules.InvulnerabilityBypassed(hit.damageType)) || (hit.mob && !p.w.BoolRule(world.RuleMobGriefing)) {
		s.paintingsMu.Unlock()
		return false
	}
	tell := paintingTellOf(p)
	by := hangingRemover{cause: plugin.HangingBreakEntity}
	if hit.arrow != nil {
		by = removedByEntity(hit.arrow.ownerUUID)
	}
	if !s.removePaintingAsked(p, by) {
		return false
	}
	s.nonLivingDied(tell.w, tell.centreX, tell.centreY, tell.centreZ, rules.GameEventContext{})
	s.breakPaintingTail(tell, hit.dropless)
	return true
}

type paintingTell struct {
	w       *world.World
	id      int32
	uuid    uuid.UUID
	dir     int32
	custom  customName
	silent  bool
	centreX float64
	centreY float64
	centreZ float64
}

func paintingTellOf(p *paintingEntity) paintingTell {
	return paintingTell{
		w: p.w, id: p.id, uuid: p.uuid, dir: p.dir, custom: p.custom, silent: p.look.silent,
		centreX: paintingCentreX(p), centreY: paintingCentreY(p), centreZ: paintingCentreZ(p),
	}
}

type paintingSnapshot struct {
	byWorld   map[*world.World][]entitySliver
	byIDWorld map[*world.World]map[int32]bool
}

func (s *Server) snapshotPaintingsLocked(reach *thrownReach) paintingSnapshot {
	snap := paintingSnapshot{
		byWorld:   make(map[*world.World][]entitySliver),
		byIDWorld: make(map[*world.World]map[int32]bool),
	}
	for p := range reachedBodies(reach, s.paintings, &s.paintingChunks, func(e *paintingEntity) *world.World { return e.w }) {
		sliver := entitySliver{
			id:   p.id,
			minX: p.minX, minY: p.minY, minZ: p.minZ,
			maxX: p.maxX, maxY: p.maxY, maxZ: p.maxZ,
		}
		snap.byWorld[p.w] = append(snap.byWorld[p.w], sliver)
		byID := snap.byIDWorld[p.w]
		if byID == nil {
			byID = make(map[int32]bool)
			snap.byIDWorld[p.w] = byID
		}
		byID[p.id] = true
	}
	sortSlivers(reach, snap.byWorld)
	return snap
}

func (s *Server) pollPaintings() {
	s.lockTick(&s.paintingsMu)
	s.lockTick(&s.framesMu)
	var doomed []*paintingEntity
	var tells []paintingTell
	for _, p := range s.paintings {
		p.checkInterval++
		if p.checkInterval <= 100 {
			continue
		}
		p.checkInterval = 0
		var others []*paintingEntity
		var frames []*frameEntity
		gen := hangingGen.Load()
		if p.neighboursGen != gen {
			others, frames = s.hangingNear(p.w, p.minX, p.minZ, p.maxX, p.maxZ)
			others = slices.DeleteFunc(others, func(o *paintingEntity) bool { return o == p })
		}
		if paintingSurvives(p.w, p.x, p.y, p.z, p.dir, p.width, p.height, others, frames) {
			p.neighboursGen = gen
		} else {
			doomed = append(doomed, p)
			tells = append(tells, paintingTellOf(p))
		}
	}
	s.unlockTick(&s.framesMu)
	s.unlockTick(&s.paintingsMu)
	for i, p := range doomed {
		s.paintingsMu.Lock()
		if s.removePaintingAsked(p, hangingRemover{}) {
			s.breakPaintingTail(tells[i], false)
		}
	}
}

func paintingPairing(p *paintingEntity) []outbound {
	return spawnAndMetadata(spawnPaintingPayload(p), paintingMetadataPayload(p))
}

func spawnPaintingPayload(p *paintingEntity) []byte {
	var b protocol.Buffer
	b.PutVarInt(p.id)
	b.PutUUID(p.uuid)
	b.PutVarInt(protocol.EntityTypePainting)
	b.PutF64(float64(p.x))
	b.PutF64(float64(p.y))
	b.PutF64(float64(p.z))
	b.PutLpVec3(0, 0, 0) // velocity
	b.PutAngle(0)        // pitch
	b.PutAngle(float32(painting2DOf(p.dir) * 90))
	b.PutAngle(0) // head yaw
	b.PutVarInt(p.dir)
	return b.Bytes()
}

func paintingMetadataPayload(p *paintingEntity) []byte {
	return paintingMetadataTable(p, nil)
}

type paintingMetadataState struct {
	dir, variant int32
	name         customName
	silent       bool
	flags        uint8
	noGravity    bool
}

func paintingMetadataStateOf(p *paintingEntity) paintingMetadataState {
	return paintingMetadataState{dir: p.dir, variant: p.variant, name: p.custom, silent: p.look.silent, flags: p.look.glowFlags(), noGravity: p.look.noGravity}
}

func paintingMetadataTable(p *paintingEntity, was *paintingMetadataState) []byte {
	now := paintingMetadataStateOf(p)
	spawn := was == nil
	if spawn {
		was = &paintingMetadataState{}
	}
	var b protocol.Buffer
	b.PutVarInt(p.id)
	head := b.Len()
	if now.flags != was.flags {
		b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
		b.PutU8(now.flags)
	}
	p.look.putSilent(&b, was.silent)
	p.look.putNoGravity(&b, was.noGravity)
	if spawn || now.dir != was.dir {
		b.PutMetadata(protocol.MetadataIndexHangingDirection, protocol.MetadataDirection)
		b.PutVarInt(now.dir)
	}
	if spawn || now.variant != was.variant {
		b.PutMetadata(protocol.MetadataIndexPaintingVariant, protocol.MetadataPaintingVariant)
		b.PutVarInt(now.variant + 1)
	}
	now.name.putMetadata(&b, was.name)
	if b.Len() == head {
		return nil
	}
	b.EndMetadata()
	return b.Bytes()
}

func painting2DOf(dir int32) int32 {
	switch dir {
	case protocol.FaceSouth:
		return 0
	case protocol.FaceWest:
		return 1
	case protocol.FaceNorth:
		return 2
	default:
		return 3
	}
}

func directionOfPainting2D(twoD int32) int32 {
	switch twoD % 4 {
	case 0:
		return protocol.FaceSouth
	case 1:
		return protocol.FaceWest
	case 2:
		return protocol.FaceNorth
	default:
		return protocol.FaceEast
	}
}

const (
	soundPaintingPlace = registry.SoundEntityPaintingPlace
	soundPaintingBreak = registry.SoundEntityPaintingBreak
)

func paintingCentreX(p *paintingEntity) float64 { return (p.minX + p.maxX) / 2 }
func paintingCentreY(p *paintingEntity) float64 { return (p.minY + p.maxY) / 2 }
func paintingCentreZ(p *paintingEntity) float64 { return (p.minZ + p.maxZ) / 2 }

func (s *Server) tickPaintings() {
	s.pollPaintings()
	paintingTracker.frozenPass(s, s.trackingWatchers())
}
