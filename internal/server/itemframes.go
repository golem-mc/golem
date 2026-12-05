package server

import (
	"math"
	"slices"
	"sync"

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

type frameEntity struct {
	bodySeat
	entityCounters
	entity.Filing
	id   int32
	uuid uuid.UUID
	w    *world.World

	glow    bool
	dir     int32
	x, y, z int32

	minX, minY, minZ, maxX, maxY, maxZ float64
	cells                              [][3]int32

	item         protocol.ItemStack
	rotation     int32
	fixed        bool
	invulnerable bool
	invisible    bool
	dropChance   float32

	order uint64 // registration order survives refiling across chunks

	checkInterval int
	neighboursGen uint64
	bodyTrack[struct{}]

	tags nbt.StringSet

	custom customName
	look   entityLook
}

var frameTracker = trackedKind[*frameEntity, struct{}]{
	admitsType:  func(typ string) bool { return typ == frameEntityID || typ == glowFrameEntityID },
	rangeChunks: registry.EntityTypeItemFrame.Size().TrackingRange,
	lock:        func(s *Server) *sync.Mutex { return &s.framesMu },
	list:        func(s *Server) *[]*frameEntity { return &s.frames },
	chunks:      func(s *Server) *entity.ChunkIndex[*frameEntity] { return &s.frameChunks },
	filing:      func(it *frameEntity) *entity.Filing { return &it.Filing },
	uuid:        func(it *frameEntity) uuid.UUID { return it.uuid },
	listed:      func(*Server, *frameEntity) { hangingChanged() },
	anchor:      func(it *frameEntity) (float64, float64) { return frameCentreX(it), frameCentreZ(it) },
	track:       func(f *frameEntity) *bodyTrack[struct{}] { return &f.bodyTrack },
	world:       func(f *frameEntity) *world.World { return f.w },
	id:          func(f *frameEntity) int32 { return f.id },
	dead:        func(*frameEntity) bool { return false },
	pose: func(f *frameEntity) bodyPose {
		return bodyPose{x: float64(f.x), y: float64(f.y), z: float64(f.z)}
	},
	tellPose: frameCentre,
	pairing:  framePairing,
	seat:     (*frameEntity).riderSeat,
}

func frameSliverOf(f *frameEntity) entitySliver {
	return entitySliver{
		id: f.id, typ: frameEntityType(f), fixed: f.fixed,
		minX: f.minX, minY: f.minY, minZ: f.minZ,
		maxX: f.maxX, maxY: f.maxY, maxZ: f.maxZ,
	}
}

func (s *Server) snapshotFramesLocked(reach *thrownReach) map[*world.World][]entitySliver {
	byWorld := make(map[*world.World][]entitySliver)
	for f := range reachedBodies(reach, s.frames, &s.frameChunks, func(e *frameEntity) *world.World { return e.w }) {
		byWorld[f.w] = append(byWorld[f.w], frameSliverOf(f))
	}
	sortSlivers(reach, byWorld)
	return byWorld
}

type frameTell struct {
	w            *world.World
	id           int32
	uuid         uuid.UUID
	glow         bool
	dir          int32
	custom       customName
	fixed        bool
	invulnerable bool
	silent       bool
	item         protocol.ItemStack
	dropChance   float32
	x, y, z      int32
	centreX      float64
	centreY      float64
	centreZ      float64
}

func frameTellOf(f *frameEntity) frameTell {
	return frameTell{
		w: f.w, id: f.id, uuid: f.uuid, glow: f.glow, dir: f.dir, custom: f.custom, fixed: f.fixed, silent: f.look.silent,
		item: f.item, dropChance: f.dropChance, x: f.x, y: f.y, z: f.z,
		centreX: frameCentreX(f), centreY: frameCentreY(f), centreZ: frameCentreZ(f),
	}
}

type frameCell struct {
	w       *world.World
	x, y, z int32
}

func newFrame(id int32, identity uuid.UUID, w *world.World, x, y, z, dir int32, glow bool) *frameEntity {
	f := &frameEntity{id: id, uuid: identity, w: w, glow: glow, dropChance: 1}
	f.hangAt(x, y, z, dir)
	return f
}

func (f *frameEntity) hangAt(x, y, z, dir int32) {
	f.x, f.y, f.z, f.dir = x, y, z, dir
	f.reshape()
	f.cells = [][3]int32{{x, y, z}, rules.ItemFrameSupportCell(x, y, z, dir)}
}

// Hold the frame lock once the frame is registered.
func (f *frameEntity) setItem(stack protocol.ItemStack) {
	f.item = stack
	f.reshape()
}

func (f *frameEntity) reshape() {
	_, framedMap := f.item.MapIDOf()
	f.minX, f.minY, f.minZ, f.maxX, f.maxY, f.maxZ = rules.ItemFrameBox(f.x, f.y, f.z, f.dir, framedMap)
	f.Refile(entity.ChunkAt(frameCentreX(f), frameCentreZ(f)))
	hangingChanged()
}

func (s *Server) frameBoxTaken(w *world.World, box entity.AABB) bool {
	s.framesMu.Lock()
	defer s.framesMu.Unlock()
	minX, _, minZ, maxX, _, maxZ := box.Corners()
	for pos := range s.frameChunks.ChunksIn(entity.ChunkAt(minX-0.5, minZ-0.5), entity.ChunkAt(maxX+0.5, maxZ+0.5)) {
		for f := range s.frameChunks.In(pos) {
			if f.w != w || f.held || frameTracker.dead(f) {
				continue
			}
			if box.Crosses(entity.NewAABB(f.minX, f.minY, f.minZ, f.maxX, f.maxY, f.maxZ)) {
				return true
			}
		}
	}
	return false
}

func frameSurvives(w *world.World, x, y, z, dir int32, fixed bool, paintings []*paintingEntity, frames []*frameEntity) bool {
	if fixed {
		return true
	}
	minX, minY, minZ, maxX, maxY, maxZ := rules.ItemFrameBox(x, y, z, dir, false)
	if w.BoxCollides(minX, minY, minZ, maxX, maxY, maxZ) {
		return false
	}
	support := rules.ItemFrameSupportCell(x, y, z, dir)
	state := w.BlockAt(support[0], support[1], support[2])
	onWall := protocol.FaceOffset[dir][1] == 0
	supported := registry.IsSolid(state) || isDiode(state) && onWall
	if !supported {
		return false
	}
	for _, p := range paintings {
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

// Take the painting and frame locks together to validate the placement.
func (s *Server) hangFrame(w *world.World, x, y, z, dir int32, glow bool, stack protocol.ItemStack) (frameTell, bool) {
	id := s.nextEntity()
	s.mu.RLock()
	watchers := s.trackingWatchersLocked()

	s.paintingsMu.Lock()
	s.framesMu.Lock()
	f := newFrame(id, uuid.New(), w, x, y, z, dir, glow)
	if tag := itemEntityTag(frameTag(f).Entries(), stack, frameEntityType(f)); tag != nil {
		if loaded := frameOfTag(s, w, tag); loaded != nil {
			loaded.id = id
			f = loaded
		}
	}
	paintings, frames := s.hangingNearCell(w, f.x, f.z)
	if !frameSurvives(f.w, f.x, f.y, f.z, f.dir, f.fixed, paintings, frames) {
		s.framesMu.Unlock()
		s.paintingsMu.Unlock()
		s.mu.RUnlock()
		return frameTell{}, false
	}
	s.registerFrameLocked(f)
	watching := frameTracker.showLocked(f, watchers)
	tell := frameTellOf(f)
	shown := framePairing(f)
	s.framesMu.Unlock()
	s.paintingsMu.Unlock()
	s.mu.RUnlock()

	sendFrame(w, shown, watching)
	return tell, true
}

func (s *Server) summonFrame(w *world.World, _ plugin.SpawnReason, name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	compound := summonTag(tag, name, x, y, z)
	compound["block_pos"] = nbt.IntArray{rules.BlockOf(x), rules.BlockOf(y), rules.BlockOf(z)}
	if woken, fresh := s.wakeChunkOnce(s.dimensionOfWorld(w),
		world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}); fresh {
		s.registerWake(woken)
	}
	pos := world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}
	w.Acquire(pos)
	f := frameOfTag(s, w, compound)
	w.Release(pos)
	if f == nil {
		return 0, uuid.Nil, errNotSimulated
	}
	if s.summonDuplicate(f.uuid) {
		return 0, uuid.Nil, command.ErrDuplicateUUID
	}
	s.registerFrame(f)
	return f.id, f.uuid, nil
}

func (s *Server) registerFrame(f *frameEntity) {
	s.mu.RLock()
	watchers := s.trackingWatchersLocked()

	s.framesMu.Lock()
	s.registerFrameLocked(f)
	watching := frameTracker.showLocked(f, watchers)
	shown := framePairing(f)
	s.framesMu.Unlock()
	s.mu.RUnlock()

	sendFrame(f.w, shown, watching)
}

func (s *Server) registerFrameLocked(f *frameEntity) {
	s.frameOrder++
	f.order = s.frameOrder
	s.frames = append(s.frames, f)
	frameTracker.file(s, f)
	s.addFrameCellsLocked(f)
}

func (s *Server) addFrameCellsLocked(f *frameEntity) {
	for _, cell := range f.cells {
		key := frameCell{w: f.w, x: cell[0], y: cell[1], z: cell[2]}
		s.frameCells[key] = append(s.frameCells[key], f)
	}
}

func (s *Server) rehangFrameLocked(f *frameEntity, x, y, z, dir int32) {
	s.removeFrameCellsLocked(f)
	f.hangAt(x, y, z, dir)
	s.addFrameCellsLocked(f)
}

func (s *Server) unlistFrameLocked(f *frameEntity) {
	frameTracker.unfile(f)
	s.frames = slices.DeleteFunc(s.frames, func(o *frameEntity) bool { return o == f })
	s.removeFrameCellsLocked(f)
}

func (s *Server) removeFrameLocked(f *frameEntity) {
	s.unlistFrameLocked(f)
	s.entityDestroyed(f.uuid)
}

func (s *Server) removeFrameCellsLocked(f *frameEntity) {
	for _, cell := range f.cells {
		key := frameCell{w: f.w, x: cell[0], y: cell[1], z: cell[2]}
		s.frameCells[key] = slices.DeleteFunc(s.frameCells[key],
			func(o *frameEntity) bool { return o == f })
		if len(s.frameCells[key]) == 0 {
			delete(s.frameCells, key)
		}
	}
}

func (s *Server) killFrame(f *frameEntity) {
	s.framesMu.Lock()
	s.removeFrameLocked(f)
	s.framesMu.Unlock()
	s.broadcastWorld(f.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{f.id}))
}

func (s *Server) teleportFrame(f *frameEntity, to player.Position, by string) {
	x, y, z := int32(math.Floor(to.X)), int32(math.Floor(to.Y)), int32(math.Floor(to.Z))
	frameTracker.teleport(s, f, func() { s.rehangFrameLocked(f, x, y, z, f.dir) })
}

// Hold the frames lock while copying a registered frame.
func (s *Server) frameTwinAt(f *frameEntity, to *dimension, pos player.Position) *frameEntity {
	tag := frameTag(f)
	tag.Set("block_pos", nbt.IntArray{rules.BlockOf(pos.X), rules.BlockOf(pos.Y), rules.BlockOf(pos.Z)})
	return frameOfTag(s, to.w, tag.Entries())
}

func (s *Server) frameByIDLocked(w *world.World, id int32) *frameEntity {
	for _, f := range s.frames {
		if f.id == id && f.w == w {
			return f
		}
	}
	return nil
}

// This field is read before taking the frame lock.
func (s *Server) frameByEntityID(w *world.World, id int32) *frameEntity {
	s.framesMu.Lock()
	defer s.framesMu.Unlock()
	return s.frameByIDLocked(w, id)
}

func frameSees(f *frameEntity, x, z float64, chunkRadius int32, pct int) bool {
	return inTrackingRange(x, z, float64(f.x), float64(f.z), frameTracker.rangeChunks, pct, chunkRadius)
}

func sendFrame(w *world.World, shown []outbound, watching []*client) {
	sendPacketsToAll(w, watching, shown)
}

func (c *client) placeItemFrame(hand, x, y, z, face int32) (handled bool, err error) {
	c.useSwing = swingNone
	stack := c.heldItem(hand)
	var glow bool
	switch registry.Item(stack.ItemID) {
	case registry.ItemItemFrame:
	case registry.ItemGlowItemFrame:
		glow = true
	default:
		return false, nil
	}
	w := c.theWorld()
	off := protocol.FaceOffset[face]
	if hy := y + off[1]; hy < w.MinY() || hy >= w.MinY()+w.Height() {
		return true, nil
	}
	tell, hangs := c.srv.hangFrame(w, x+off[0], y+off[1], z+off[2], face, glow, stack)
	if !hangs {
		return true, nil
	}
	if !c.srv.hangingPlaced(c, w, tell.uuid, tell.id, x, y, z, face) {
		return true, nil
	}
	if !tell.silent {
		c.srv.broadcastSoundID(w, soundFrame(tell.glow, framePlace), protocol.SoundCategoryNeutral,
			tell.centreX, tell.centreY, tell.centreZ, 1.0, 1.0)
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

func (c *client) useItemFrame(target, hand int32) error {
	pos := c.player.Position()
	s := c.srv
	held := c.heldItem(hand)
	s.framesMu.Lock()
	f := s.frameByIDLocked(c.theWorld(), target)
	if f == nil {
		s.framesMu.Unlock()
		return nil
	}
	if !rules.WithinEntityInteractionRange(c.entityRange(),
		pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z,
		f.minX, f.minY, f.minZ, f.maxX, f.maxY, f.maxZ) {
		s.framesMu.Unlock()
		return nil
	}
	var (
		sound    registry.Sound
		metadata []byte
		filled   bool
	)
	switch {
	case f.fixed, f.item.Empty() && held.Empty():
	case f.item.Empty():
		stored := held
		stored.Count = 1
		f.setItem(stored)
		sound = soundFrame(f.glow, frameAddItem)
		metadata = frameMetadataPayload(f, false)
		filled = true
	default:
		f.rotation = (f.rotation + 1) % 8
		sound = soundFrame(f.glow, frameRotateItem)
		metadata = frameMetadataPayload(f, false)
	}
	tell := frameTellOf(f)
	s.framesMu.Unlock()
	if sound == registry.SoundNone {
		return nil
	}
	c.useSwing = swingPredicted
	s.broadcastWorld(tell.w, protocol.IDPlayEntityMetadata, metadata)
	if !tell.silent {
		s.broadcastSoundID(tell.w, sound, protocol.SoundCategoryNeutral,
			tell.centreX, tell.centreY, tell.centreZ, 1.0, 1.0)
	}
	s.frameSignalChanged(tell)
	if filled && c.player.GameMode() != protocol.GameModeCreative {
		return c.consumeHeld(hand)
	}
	return nil
}

func (c *client) attackItemFrame(target int32) bool {
	s := c.srv
	creative := c.player.GameMode() == protocol.GameModeCreative
	s.framesMu.Lock()
	f := s.frameByIDLocked(c.theWorld(), target)
	if f == nil {
		s.framesMu.Unlock()
		return false
	}
	if !c.withinAttackRange(f.minX, f.minY, f.minZ, f.maxX, f.maxY, f.maxZ) {
		s.framesMu.Unlock()
		return true
	}
	if !c.mayInteractAt(f.x, f.z) {
		s.framesMu.Unlock()
		return true
	}
	if (f.fixed || f.invulnerable) && !creative {
		s.framesMu.Unlock()
		return true
	}
	if s.entityDamageListened() {
		id := f.uuid
		s.framesMu.Unlock()
		cause := &damageCause{entityID: c.player.EntityID}
		if _, ok := s.askNonlivingDamage(c.theWorld(), id, meleeDamageType(c.heldItem(protocol.HandMain)), cause, 1); !ok {
			return true
		}
		s.framesMu.Lock()
		if f = s.frameByIDLocked(c.theWorld(), target); f == nil {
			s.framesMu.Unlock()
			return true
		}
	}
	if f.fixed || f.item.Empty() {
		tell := frameTellOf(f)
		if s.removeFrameAsked(f, removedByEntity(c.player.UUID)) {
			s.nonLivingDied(tell.w, tell.centreX, tell.centreY, tell.centreZ, rules.GameEventContext{})
			s.breakFrameTail(tell, creative)
		}
		return true
	}
	held := f.item
	f.setItem(protocol.ItemStack{})
	metadata := frameMetadataPayload(f, false)
	tell := frameTellOf(f)
	s.framesMu.Unlock()
	s.popFrameItemTail(tell, metadata, held, creative)
	return true
}

type arrowFrameHit struct {
	hitSound   registry.Sound
	w          *world.World
	frameID    int32
	damageType registry.DamageType
	dropless   bool
	mob        bool
	arrow      *arrowEntity

	cause *damageCause
}

func (s *Server) arrowHitFrame(hit arrowFrameHit) bool {
	return s.hurtFrame(hit, false)
}

func (s *Server) hurtFrame(hit arrowFrameHit, explosion bool) bool {
	if s.entityDamageListened() {
		s.framesMu.Lock()
		f := s.frameByIDLocked(hit.w, hit.frameID)
		var id uuid.UUID
		if f != nil {
			id = f.uuid
		}
		s.framesMu.Unlock()
		if f == nil {
			return true
		}
		if _, ok := s.askNonlivingDamage(hit.w, id, hit.damageType, hit.cause, 1); !ok {
			return false
		}
	}
	s.framesMu.Lock()
	f := s.frameByIDLocked(hit.w, hit.frameID)
	if f == nil {
		s.framesMu.Unlock()
		return true
	}
	if (f.fixed || f.invulnerable) && !hit.dropless && !rules.InvulnerabilityBypassed(hit.damageType) {
		s.framesMu.Unlock()
		return false
	}
	if (explosion || f.fixed || f.item.Empty()) && hit.mob && !f.w.BoolRule(world.RuleMobGriefing) {
		s.framesMu.Unlock()
		return false
	}
	if explosion || f.fixed || f.item.Empty() {
		tell := frameTellOf(f)
		by := hangingRemover{cause: plugin.HangingBreakEntity}
		if hit.arrow != nil {
			by = removedByEntity(hit.arrow.ownerUUID)
		}
		if !s.removeFrameAsked(f, by) {
			return false
		}
		s.nonLivingDied(tell.w, tell.centreX, tell.centreY, tell.centreZ, rules.GameEventContext{})
		s.breakFrameTail(tell, hit.dropless)
		return true
	}
	held := f.item
	f.setItem(protocol.ItemStack{})
	metadata := frameMetadataPayload(f, false)
	tell := frameTellOf(f)
	s.framesMu.Unlock()
	s.popFrameItemTail(tell, metadata, held, hit.dropless)
	return true
}

func (s *Server) popFrameItemTail(tell frameTell, metadata []byte, held protocol.ItemStack, dropless bool) {
	s.broadcastWorld(tell.w, protocol.IDPlayEntityMetadata, metadata)
	if !tell.silent {
		s.broadcastSoundID(tell.w, soundFrame(tell.glow, frameRemoveItem), protocol.SoundCategoryNeutral,
			tell.centreX, tell.centreY, tell.centreZ, 1.0, 1.0)
	}
	s.frameSignalChanged(tell)
	if !tell.w.BoolRule(world.RuleEntityDrops) || dropless {
		return
	}
	if s.popRng.Float64() < float64(tell.dropChance) {
		s.spawnHangingDrop(tell.w, tell.dir, tell.centreX, tell.centreY, tell.centreZ, held)
	}
}

func (s *Server) breakFrameTail(tell frameTell, dropless bool) {
	s.broadcastWorld(tell.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{tell.id}))
	if !tell.silent {
		s.broadcastSoundID(tell.w, soundFrame(tell.glow, frameBreak), protocol.SoundCategoryNeutral,
			tell.centreX, tell.centreY, tell.centreZ, 1.0, 1.0)
	}
	if tell.fixed {
		return
	}
	held := tell.item
	s.frameSignalChanged(tell)
	if !tell.w.BoolRule(world.RuleEntityDrops) || dropless {
		return
	}
	name := "minecraft:item_frame"
	if tell.glow {
		name = "minecraft:glow_item_frame"
	}
	id, ok := registry.ItemID(name)
	if !ok {
		return
	}
	s.spawnHangingDrop(tell.w, tell.dir, tell.centreX, tell.centreY, tell.centreZ,
		protocol.ItemStack{ItemID: id, Count: 1, CustomName: customNameText(tell.custom.tag())})
	if !held.Empty() {
		if s.popRng.Float64() < float64(tell.dropChance) {
			s.spawnHangingDrop(tell.w, tell.dir, tell.centreX, tell.centreY, tell.centreZ, held)
		}
	}
}

func (s *Server) frameSignalChanged(tell frameTell) {
	s.physicsFor(tell.w).EntityOutputChanged(tell.x, tell.y, tell.z)
}

func (s *Server) pollFrames() {
	s.lockTick(&s.paintingsMu)
	s.lockTick(&s.framesMu)
	var doomed []*frameEntity
	var tells []frameTell
	for _, f := range s.frames {
		f.checkInterval++
		if f.checkInterval <= 100 {
			continue
		}
		f.checkInterval = 0
		var paintings []*paintingEntity
		var frames []*frameEntity
		gen := hangingGen.Load()
		if f.neighboursGen != gen {
			paintings, frames = s.hangingNear(f.w, f.minX, f.minZ, f.maxX, f.maxZ)
			frames = slices.DeleteFunc(frames, func(o *frameEntity) bool { return o == f })
		}
		if frameSurvives(f.w, f.x, f.y, f.z, f.dir, f.fixed, paintings, frames) {
			f.neighboursGen = gen
		} else {
			doomed = append(doomed, f)
			tells = append(tells, frameTellOf(f))
		}
	}
	s.unlockTick(&s.framesMu)
	s.unlockTick(&s.paintingsMu)
	for i, f := range doomed {
		s.framesMu.Lock()
		if s.removeFrameAsked(f, hangingRemover{}) {
			s.breakFrameTail(tells[i], false)
		}
	}
}

func framePairing(f *frameEntity) []outbound {
	return f.seatPairing(spawnAndMetadata(frameSpawnPayload(f), frameMetadataPayload(f, false)))
}

func frameSpawnPayload(f *frameEntity) []byte {
	var b protocol.Buffer
	b.PutVarInt(f.id)
	b.PutUUID(f.uuid)
	b.PutVarInt(frameEntityType(f))
	b.PutF64(frameCentreX(f))
	b.PutF64(frameCentreY(f))
	b.PutF64(frameCentreZ(f))
	b.PutLpVec3(0, 0, 0) // velocity
	b.PutAngle(float32(framePitch(f.dir)))
	b.PutAngle(float32(frameYaw(f.dir)))
	b.PutAngle(0) // head yaw
	b.PutVarInt(f.dir)
	return b.Bytes()
}

func frameMetadataPayload(f *frameEntity, all bool) []byte {
	var b protocol.Buffer
	b.PutVarInt(f.id)
	f.look.putSilent(&b, all && !f.look.silent)
	f.look.putNoGravity(&b, all && !f.look.noGravity)
	flags := f.look.glowFlags()
	if f.invisible {
		flags |= protocol.EntityFlagInvisible
	}
	if flags != 0 || all {
		b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
		b.PutU8(flags)
	}
	b.PutMetadata(protocol.MetadataIndexHangingDirection, protocol.MetadataDirection)
	b.PutVarInt(f.dir)
	b.PutMetadata(protocol.MetadataIndexFrameItem, protocol.MetadataSlot)
	b.PutSlot(f.item)
	b.PutMetadata(protocol.MetadataIndexFrameRotation, protocol.MetadataVarInt)
	b.PutVarInt(f.rotation)
	f.custom.putMetadata(&b, customName{})
	b.EndMetadata()
	return b.Bytes()
}

func frameEntityType(f *frameEntity) int32 {
	if f.glow {
		return protocol.EntityTypeGlowItemFrame
	}
	return protocol.EntityTypeItemFrame
}

func frameYaw(dir int32) int32 {
	if protocol.FaceOffset[dir][1] == 0 {
		return painting2DOf(dir) * 90
	}
	return 0
}

func framePitch(dir int32) int32 {
	switch protocol.FaceOffset[dir][1] {
	case 1:
		return -90
	case -1:
		return 90
	default:
		return 0
	}
}

type frameSound uint8

const (
	framePlace frameSound = iota
	frameAddItem
	frameRotateItem
	frameRemoveItem
	frameBreak
)

var frameSounds = [2][5]registry.Sound{
	{registry.SoundEntityItemFramePlace, registry.SoundEntityItemFrameAddItem, registry.SoundEntityItemFrameRotateItem, registry.SoundEntityItemFrameRemoveItem, registry.SoundEntityItemFrameBreak},
	{registry.SoundEntityGlowItemFramePlace, registry.SoundEntityGlowItemFrameAddItem, registry.SoundEntityGlowItemFrameRotateItem, registry.SoundEntityGlowItemFrameRemoveItem, registry.SoundEntityGlowItemFrameBreak},
}

func soundFrame(glow bool, kind frameSound) registry.Sound {
	group := 0
	if glow {
		group = 1
	}
	return frameSounds[group][kind]
}

func frameCentreX(f *frameEntity) float64 { return (f.minX + f.maxX) / 2 }
func frameCentreY(f *frameEntity) float64 { return (f.minY + f.maxY) / 2 }
func frameCentreZ(f *frameEntity) float64 { return (f.minZ + f.maxZ) / 2 }

func frameCentre(f *frameEntity) bodyPose {
	return bodyPose{x: frameCentreX(f), y: frameCentreY(f), z: frameCentreZ(f)}
}

func (s *Server) tickFrames() {
	watchers := s.trackingWatchers()
	s.pollFrames()
	frameTracker.frozenPass(s, watchers)
}

type frameAnalogOutputs struct {
	s *Server
	w *world.World
}

func (o frameAnalogOutputs) AnalogOutputAt(dir, x, y, z int32) (int, bool) {
	o.s.framesMu.Lock()
	defer o.s.framesMu.Unlock()
	var one *frameEntity
	for _, f := range o.s.frameCells[frameCell{w: o.w, x: x, y: y, z: z}] {
		if f.dir != dir || f.x != x || f.y != y || f.z != z {
			continue
		}
		if one != nil {
			return 0, false // two frames in the cell read as none
		}
		one = f
	}
	if one == nil {
		return 0, false
	}
	if one.item.Empty() {
		return 0, true
	}
	return int(one.rotation) + 1, true
}
