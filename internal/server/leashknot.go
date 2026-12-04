package server

import (
	"math"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const (
	knotWidth     = 0.375
	knotHeight    = 0.5
	knotStandingY = 0.375
	knotTracking  = 10
	knotPollTicks = 100
)

const (
	knotSoundTied   = registry.SoundItemLeadTied
	knotSoundUntied = registry.SoundItemLeadUntied
	knotSoundBreak  = registry.SoundItemLeadBreak
)

func knotSliverOf(k *knotEntity) entitySliver {
	minX, minY, minZ, maxX, maxY, maxZ := knotBox(k)
	return entitySliver{id: k.id, minX: minX, minY: minY, minZ: minZ, maxX: maxX, maxY: maxY, maxZ: maxZ}
}

type knotEntity struct {
	entityCounters
	entity.Filing
	id      int32
	uuid    uuid.UUID
	w       *world.World
	x, y, z int32

	checkInterval int

	invulnerable bool

	bodyTrack[struct{}]

	tags nbt.StringSet

	custom customName
	look   entityLook
}

var knotTracker = trackedKind[*knotEntity, struct{}]{
	admitsType:  func(typ string) bool { return typ == knotEntityID },
	rangeChunks: knotTracking,
	lock:        func(s *Server) *sync.Mutex { return &s.knotsMu },
	list:        func(s *Server) *[]*knotEntity { return &s.knots },
	chunks:      func(s *Server) *entity.ChunkIndex[*knotEntity] { return &s.knotChunks },
	filing:      func(it *knotEntity) *entity.Filing { return &it.Filing },
	uuid:        func(it *knotEntity) uuid.UUID { return it.uuid },
	anchor:      func(it *knotEntity) (float64, float64) { return knotX(it), knotZ(it) },
	track:       func(k *knotEntity) *bodyTrack[struct{}] { return &k.bodyTrack },
	world:       func(k *knotEntity) *world.World { return k.w },
	id:          func(k *knotEntity) int32 { return k.id },
	dead:        func(*knotEntity) bool { return false },
	pose: func(k *knotEntity) bodyPose {
		return bodyPose{x: float64(k.x), y: float64(k.y), z: float64(k.z)}
	},
	tellPose: func(k *knotEntity) bodyPose { return bodyPose{x: knotX(k), y: knotY(k), z: knotZ(k)} },
	pairing:  knotPairing,
}

func knotHolderSnapshot(k *knotEntity) entity.LeashHolder {
	return entity.LeashHolder{
		EntityID: k.id,
		X:        float64(k.x) + 0.5,
		Y:        float64(k.y) + knotStandingY,
		Z:        float64(k.z) + 0.5,
		Width:    knotWidth, Height: knotHeight,
		Present: true, Knot: true,
	}
}

func playerLeashHolder(c *client) entity.LeashHolder {
	pos := c.player.Position()
	dims := c.dims(c.player.Appearance().Pose)
	vitals := c.player.Vitals()
	return c.leashHolderAt(pos, dims, c.player.KnownMovement(), !vitals.Dead && vitals.GameMode != protocol.GameModeSpectator)
}

func (c *client) leashHolderAt(pos player.Position, dims rules.PlayerDimensions, movement player.Velocity, present bool) entity.LeashHolder {
	return entity.LeashHolder{
		EntityID: c.player.EntityID,
		X:        pos.X, Y: pos.Y, Z: pos.Z,
		Width:    dims.Width,
		Height:   dims.Height,
		Yaw:      pos.Yaw,
		Movement: movement,
		Present:  present,
	}
}

func (c *client) playerHolderSnapshot() *entity.LeashHolder {
	h := playerLeashHolder(c)
	h.Present = true
	return &h
}

func (s *Server) knotAtCellLocked(w *world.World, x, y, z int32) *knotEntity {
	for _, k := range s.knots {
		if k.w == w && k.x == x && k.y == y && k.z == z {
			return k
		}
	}
	return nil
}

func (s *Server) knotByEntityID(w *world.World, id int32) *knotEntity {
	s.knotsMu.Lock()
	defer s.knotsMu.Unlock()
	for _, k := range s.knots {
		if k.id == id && k.w == w {
			return k
		}
	}
	return nil
}

type knotTell struct {
	w            *world.World
	id           int32
	x, y, z      float64
	invulnerable bool
	silent       bool
}

func knotTellOf(k *knotEntity) knotTell {
	return knotTell{w: k.w, id: k.id, x: knotX(k), y: knotY(k), z: knotZ(k), invulnerable: k.invulnerable, silent: k.look.silent}
}

func (t knotTell) box() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	half := float64(knotWidth) / 2
	return t.x - half, t.y, t.z - half, t.x + half, t.y + knotHeight, t.z + half
}

func (s *Server) knotTellByEntityID(w *world.World, id int32) (knotTell, bool) {
	s.knotsMu.Lock()
	defer s.knotsMu.Unlock()
	for _, k := range s.knots {
		if k.id == id && k.w == w {
			return knotTellOf(k), true
		}
	}
	return knotTell{}, false
}

func (s *Server) tieKnot(w *world.World, x, y, z int32) (k *knotEntity, tell knotTell, created bool) {
	s.mu.RLock()
	watchers := s.trackingWatchersLocked()
	s.mu.RUnlock()

	s.knotsMu.Lock()
	k = s.knotAtCellLocked(w, x, y, z)
	if k == nil {
		k = &knotEntity{
			id: s.nextEntity(), uuid: uuid.New(),
			w: w, x: x, y: y, z: z,
		}
		s.knots = append(s.knots, k)
		knotTracker.file(s, k)
		created = true
	}
	shown := knotPairing(k)
	tell = knotTellOf(k)
	watching := knotTracker.showLocked(k, watchers)
	s.knotsMu.Unlock()

	sendPacketsToAll(w, watching, shown)
	return k, tell, created
}

func knotPairing(k *knotEntity) []outbound {
	var b protocol.Buffer
	b.PutVarInt(k.id)
	b.PutUUID(k.uuid)
	b.PutVarInt(protocol.EntityTypeLeashKnot)
	b.PutF64(float64(k.x))
	b.PutF64(float64(k.y))
	b.PutF64(float64(k.z))
	b.PutLpVec3(0, 0, 0) // velocity
	b.PutAngle(0)        // pitch
	b.PutAngle(0)        // yaw
	b.PutAngle(0)        // head yaw
	b.PutVarInt(0)
	return spawnAndMetadata(b.Bytes(), knotMetadataPayload(k))
}

func knotMetadataPayload(k *knotEntity) []byte {
	var b protocol.Buffer
	b.PutVarInt(k.id)
	head := b.Len()
	if flags := k.look.glowFlags(); flags != 0 {
		b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
		b.PutU8(flags)
	}
	k.custom.putMetadata(&b, customName{})
	k.look.putSilent(&b, false)
	k.look.putNoGravity(&b, false)
	if b.Len() == head {
		return nil
	}
	b.EndMetadata()
	return b.Bytes()
}

func leashLinkPayload(attached, holding int32) []byte {
	var b protocol.Buffer
	b.PutI32(attached)
	b.PutI32(holding)
	return b.Bytes()
}

func knotSurvives(w *world.World, x, y, z int32) bool {
	return rules.IsFenceBlock(registry.BlockOf(w.BlockAt(x, y, z)))
}

func knotX(k *knotEntity) float64 { return float64(k.x) + 0.5 }
func knotY(k *knotEntity) float64 { return float64(k.y) + knotStandingY }
func knotZ(k *knotEntity) float64 { return float64(k.z) + 0.5 }

func knotBox(k *knotEntity) (minX, minY, minZ, maxX, maxY, maxZ float64) {
	half := float64(knotWidth) / 2
	return knotX(k) - half, knotY(k), knotZ(k) - half,
		knotX(k) + half, knotY(k) + knotHeight, knotZ(k) + half
}

func (s *Server) destroyKnot(k *knotEntity) {
	s.knotsMu.Lock()
	knotTracker.unfile(k)
	s.knots = slices.DeleteFunc(s.knots, func(o *knotEntity) bool { return o == k })
	s.knotsMu.Unlock()
	s.entityDestroyed(k.uuid)
}

func (s *Server) killKnot(k *knotEntity) {
	s.destroyKnot(k)
	s.broadcastWorld(k.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{k.id}))
}

func (s *Server) teleportKnot(k *knotEntity, to player.Position, by string) {
	knotTracker.teleport(s, k, func() {
		k.x, k.y, k.z = int32(math.Floor(to.X)), int32(math.Floor(to.Y)), int32(math.Floor(to.Z))
		k.Refile(entity.ChunkAt(knotX(k), knotZ(k)))
	})
}

// Hold the knot lock while copying a registered knot.
func (s *Server) knotTwinAt(k *knotEntity, to *dimension, pos player.Position) *knotEntity {
	return &knotEntity{
		id: s.nextEntity(), uuid: k.uuid, w: to.w,
		x: rules.BlockOf(pos.X), y: rules.BlockOf(pos.Y), z: rules.BlockOf(pos.Z),
		invulnerable:   k.invulnerable,
		entityCounters: k.entityCounters,
		tags:           nbt.NewStringSet(k.tags.Values()),
		custom:         k.custom,
		look:           k.look,
	}
}

func (s *Server) registerKnot(k *knotEntity) {
	s.mu.RLock()
	watchers := s.trackingWatchersLocked()
	s.mu.RUnlock()

	s.knotsMu.Lock()
	s.knots = append(s.knots, k)
	knotTracker.file(s, k)
	watching := knotTracker.showLocked(k, watchers)
	shown := knotPairing(k)
	s.knotsMu.Unlock()

	sendPacketsToAll(k.w, watching, shown)
}

func (s *Server) downKnot(tell knotTell) {
	s.knotsMu.Lock()
	s.knots = slices.DeleteFunc(s.knots, func(o *knotEntity) bool {
		if o.id == tell.id && o.w == tell.w {
			knotTracker.unfile(o)
			return true
		}
		return false
	})
	s.knotsMu.Unlock()
	s.broadcastWorld(tell.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{tell.id}))
	if !tell.silent {
		s.broadcastSoundID(tell.w,
			knotSoundUntied, protocol.SoundCategoryNeutral, tell.x, tell.y, tell.z, 1.0, 1.0)
	}

}

// Take the mob and boat locks separately.
func (s *Server) knotHoldsNothing(k *knotEntity) bool {
	s.mobsMu.Lock()
	for _, ent := range s.herdOf(k.w).book {
		if !ent.mob.Dead && ent.mob.LeashHolderID == k.id {
			s.mobsMu.Unlock()
			return false
		}
	}
	s.mobsMu.Unlock()
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	for _, it := range s.boats {
		if !it.boat.Dead && it.w == k.w && it.holder == k.id {
			return false
		}
	}
	return true
}

func (s *Server) discardEmptiedKnot(k *knotEntity) {
	if !s.knotHoldsNothing(k) {
		return
	}
	s.destroyKnot(k)
	s.broadcastWorld(k.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{k.id}))
}

func (s *Server) finishLeashDrop(drop mobLeashDrop, lay bool) {
	if drop.broke {
		s.broadcastSoundID(drop.w,
			knotSoundBreak, protocol.SoundCategoryNeutral,
			drop.hx, drop.hy, drop.hz, 1.0, 1.0)

	}
	if lay {
		s.dropLeadItem(drop.w, drop.x, drop.y, drop.z)
	}
	if !drop.untracked {
		s.broadcastWorld(drop.w, protocol.IDPlaySetEntityLink, leashLinkPayload(drop.mobID, 0))
	}
	if drop.holder != 0 {
		if knot := s.knotByEntityID(drop.w, drop.holder); knot != nil {
			s.discardEmptiedKnot(knot)
		}
	}
}

func (s *Server) finishMobLeashDrop(drop mobLeashDrop) {
	s.finishLeashDrop(drop, drop.broke || drop.laid || drop.w.BoolRule(world.RuleEntityDrops))
}

func tieMobsTo(mobs []*mobEntity, holder *entity.LeashHolder, ref leashRef) []*mobEntity {
	var moved []*mobEntity
	for _, ent := range mobs {
		if ent.mob.Dead || !entity.LeashableBy(ent.mob, holder) {
			continue
		}
		if ent.mob.LeashHolderID == holder.EntityID {
			continue
		}
		ent.tieLeash(holder.EntityID, ref)
		moved = append(moved, ent)
	}
	return moved
}

func (s *Server) mobsLeashedToLocked(w *world.World, holder int32, cx, cy, cz float64) []*mobEntity {
	var mobs []*mobEntity
	for _, ent := range s.herdOf(w).book {
		if ent.mob.LeashHolderID != holder || ent.mob.Dead {
			continue
		}
		halfW := 0.5 * ent.mob.BbWidth()
		halfH := 0.5 * ent.mob.BbHeight()
		if math.Abs(ent.mob.X-cx) > 16+halfW || math.Abs(ent.mob.Z-cz) > 16+halfW ||
			math.Abs(ent.mob.Y+halfH-cy) > 16+halfH {
			continue
		}
		mobs = append(mobs, ent)
	}
	return mobs
}

func (c *client) tieMobsAllowed(w *world.World, from int32, cx, cy, cz float64, to *entity.LeashHolder, ref leashRef, holderID uuid.UUID, skip *mobEntity) (moved []*mobEntity, found bool) {
	s := c.srv
	if !c.pluginListening(pluginruntime.PlayerLeashEntity) {
		s.mobsMu.Lock()
		led := s.mobsLeashedToLocked(w, from, cx, cy, cz)
		if skip != nil {
			led = slices.DeleteFunc(led, func(e *mobEntity) bool { return e == skip })
		}
		moved = tieMobsTo(led, to, ref)
		s.mobsMu.Unlock()
		return moved, len(moved) > 0
	}
	s.mobsMu.Lock()
	var cands []*mobEntity
	for _, ent := range s.mobsLeashedToLocked(w, from, cx, cy, cz) {
		if ent != skip && !ent.mob.Dead && ent.mob.LeashHolderID != to.EntityID && entity.LeashableBy(ent.mob, to) {
			cands = append(cands, ent)
		}
	}
	s.mobsMu.Unlock()
	if len(cands) == 0 {
		return nil, false
	}
	cands = slices.DeleteFunc(cands, func(ent *mobEntity) bool { return !c.leashAllowed(ent.uuid, holderID, false) })
	if len(cands) == 0 {
		return nil, true
	}
	s.mobsMu.Lock()
	for _, ent := range cands {
		if ent.mob.Dead || ent.mob.LeashHolderID != from || ent.mob.LeashHolderID == to.EntityID || !entity.LeashableBy(ent.mob, to) {
			continue
		}
		ent.tieLeash(to.EntityID, ref)
		moved = append(moved, ent)
	}
	s.mobsMu.Unlock()
	return moved, true
}

func (c *client) tieBoatsAllowed(w *world.World, from int32, cx, cy, cz float64, to *entity.LeashHolder, ref leashRef, holderID uuid.UUID) (moved []int32, found bool) {
	s := c.srv
	if !c.pluginListening(pluginruntime.PlayerLeashEntity) {
		moved = s.tieBoatsHeldTo(w, from, cx, cy, cz, to, ref)
		return moved, len(moved) > 0
	}
	s.boatsMu.Lock()
	var cands []*boatEntity
	for _, it := range s.boats {
		if it.holder != to.EntityID && heldBoatWithin(it, w, from, cx, cy, cz, to) {
			cands = append(cands, it)
		}
	}
	s.boatsMu.Unlock()
	if len(cands) == 0 {
		return nil, false
	}
	cands = slices.DeleteFunc(cands, func(it *boatEntity) bool { return !c.leashAllowed(it.uuid, holderID, false) })
	if len(cands) == 0 {
		return nil, true
	}
	s.boatsMu.Lock()
	for _, it := range cands {
		if it.holder != to.EntityID && heldBoatWithin(it, w, from, cx, cy, cz, to) {
			it.tie(to.EntityID, ref)
			moved = append(moved, it.boat.ID)
		}
	}
	s.boatsMu.Unlock()
	return moved, true
}

func (s *Server) tieBoatsHeldTo(w *world.World, from int32, cx, cy, cz float64, to *entity.LeashHolder, ref leashRef) []int32 {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	var moved []int32
	for _, it := range s.boats {
		if it.holder != to.EntityID && heldBoatWithin(it, w, from, cx, cy, cz, to) {
			it.tie(to.EntityID, ref)
			moved = append(moved, it.boat.ID)
		}
	}
	return moved
}

func (s *Server) holdsBoatWithin(w *world.World, from int32, cx, cy, cz float64, to *entity.LeashHolder) bool {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	return slices.ContainsFunc(s.boats, func(it *boatEntity) bool {
		return heldBoatWithin(it, w, from, cx, cy, cz, to)
	})
}

func heldBoatWithin(it *boatEntity, w *world.World, from int32, cx, cy, cz float64, to *entity.LeashHolder) bool {
	b := it.boat
	return it.w == w && it.holder == from && !b.Dead && b.ID != to.EntityID &&
		math.Abs(b.X-cx) <= 16+entity.BoatHalfWidth && math.Abs(b.Z-cz) <= 16+entity.BoatHalfWidth &&
		math.Abs(b.Y+0.5*entity.BoatHeight-cy) <= 16+0.5*entity.BoatHeight &&
		entity.LeashReaches(b.X, b.Y, b.Z, entity.BoatHeight, entity.LeashSnapDistance, to)
}

func (c *client) useLeadOnFence(hand, x, y, z int32) (handled bool, err error) {
	w := c.theWorld()
	if !knotSurvives(w, x, y, z) {
		return false, nil
	}
	s := c.srv

	cx, cy, cz := float64(x)+0.5, float64(y)+0.5, float64(z)+0.5
	holder := entity.LeashHolder{
		X: float64(x) + 0.5, Y: float64(y) + knotStandingY, Z: float64(z) + 0.5,
		Width: knotWidth, Height: knotHeight, Present: true,
	}
	s.mobsMu.Lock()
	led := s.mobsLeashedToLocked(w, c.player.EntityID, cx, cy, cz)
	binding := make([]*mobEntity, 0, len(led))
	for _, ent := range led {
		if entity.LeashableBy(ent.mob, &holder) {
			binding = append(binding, ent)
		}
	}
	s.mobsMu.Unlock()
	if len(binding) == 0 && !s.holdsBoatWithin(w, c.player.EntityID, cx, cy, cz, &holder) {
		return false, nil
	}

	knot, tell, created := s.tieKnot(w, x, y, z)
	holder.EntityID = tell.id
	binding = slices.DeleteFunc(binding, func(ent *mobEntity) bool { return !c.leashAllowed(ent.uuid, knot.uuid, false) })
	s.mobsMu.Lock()
	moved := make([]*mobEntity, 0, len(binding))
	for _, ent := range binding {
		if ent.mob.Dead || ent.mob.LeashHolderID != c.player.EntityID || !entity.LeashableBy(ent.mob, &holder) {
			continue
		}
		ent.tieLeash(holder.EntityID, leashRef{knot: [3]int32{x, y, z}, atKnot: true})
		moved = append(moved, ent)
	}
	s.mobsMu.Unlock()
	boats, _ := c.tieBoatsAllowed(w, c.player.EntityID, cx, cy, cz, &holder, leashRef{knot: [3]int32{x, y, z}, atKnot: true}, knot.uuid)
	if len(moved) == 0 && len(boats) == 0 {
		if created {
			s.discardEmptiedKnot(knot)
		}
		return false, nil
	}
	for _, ent := range moved {
		s.broadcastWorld(w, protocol.IDPlaySetEntityLink,
			leashLinkPayload(ent.mob.ID, holder.EntityID))
	}
	for _, id := range boats {
		s.broadcastWorld(w, protocol.IDPlaySetEntityLink, leashLinkPayload(id, holder.EntityID))
	}
	if !tell.silent {
		s.broadcastSoundID(w,
			knotSoundTied, protocol.SoundCategoryNeutral, tell.x, tell.y, tell.z, 1.0, 1.0)
	}

	c.useSwing = swingServer
	return true, nil
}

func (c *client) useKnot(k *knotEntity, hand int32, sneaking bool) error {
	s := c.srv
	w := k.w
	s.knotsMu.Lock()
	tell := knotTellOf(k)
	ref := leashRef{knot: [3]int32{k.x, k.y, k.z}, atKnot: true}
	s.knotsMu.Unlock()
	holderKnot := entity.LeashHolder{
		EntityID: tell.id, X: tell.x, Y: tell.y, Z: tell.z,
		Width: knotWidth, Height: knotHeight, Present: true,
	}
	if c.heldItem(hand).ItemID == int32(registry.ItemShears) &&
		c.finishPlayerLeashShear(w, s.cutKnotLeashes(tell), tell.x, tell.y, tell.z, hand) {
		return nil
	}
	holderSelf := c.playerHolderSnapshot()

	var moved []*mobEntity
	holding := holderKnot.EntityID
	var emptyKnot *knotEntity
	selfY := holderSelf.Y + 0.5*holderSelf.Height
	moved, hadMobs := c.tieMobsAllowed(w, c.player.EntityID, holderSelf.X, selfY, holderSelf.Z, &holderKnot, ref, k.uuid, nil)
	boats, hadBoats := c.tieBoatsAllowed(w, c.player.EntityID, holderSelf.X, selfY, holderSelf.Z, &holderKnot, ref, k.uuid)
	if len(moved) == 0 && len(boats) == 0 && !hadMobs && !hadBoats && !sneaking {
		knotY := tell.y + 0.5*knotHeight
		moved, _ = c.tieMobsAllowed(w, tell.id, tell.x, knotY, tell.z, holderSelf, leashRef{holder: c.player.UUID}, c.player.UUID, nil)
		boats, _ = c.tieBoatsAllowed(w, tell.id, tell.x, knotY, tell.z, holderSelf, leashRef{holder: c.player.UUID}, c.player.UUID)
		holding = holderSelf.EntityID
		if len(moved) > 0 || len(boats) > 0 {
			emptyKnot = k
		}
	}

	if len(moved) == 0 && len(boats) == 0 {
		return nil
	}
	for _, ent := range moved {
		s.broadcastWorld(w, protocol.IDPlaySetEntityLink,
			leashLinkPayload(ent.mob.ID, holding))
	}
	for _, id := range boats {
		s.broadcastWorld(w, protocol.IDPlaySetEntityLink, leashLinkPayload(id, holding))
	}
	if !tell.silent {
		s.broadcastSoundID(w,
			knotSoundTied, protocol.SoundCategoryNeutral, tell.x, tell.y, tell.z, 1.0, 1.0)
	}

	if emptyKnot != nil {
		s.discardEmptiedKnot(k)
	}
	c.useSwing = swingPredicted
	return nil
}

func (c *client) tieLedOntoMob(ent *mobEntity, hand int32) bool {
	s := c.srv
	s.mobsMu.Lock()
	m := ent.mob
	if m.Dead {
		s.mobsMu.Unlock()
		return false
	}
	holder := entity.LeashHolder{
		EntityID: m.ID, X: m.X, Y: m.Y, Z: m.Z,
		Width: m.BbWidth(), Height: m.BbHeight(), Present: true,
	}
	cy := m.Y + 0.5*m.BbHeight()
	s.mobsMu.Unlock()
	return c.tieLedOnto(ent.w, holder, cy, ent.uuid, ent)
}

func (c *client) tieLedOntoBoat(it *boatEntity) bool {
	s := c.srv
	s.boatsMu.Lock()
	b := it.boat
	if b.Dead {
		s.boatsMu.Unlock()
		return false
	}
	holder := entity.LeashHolder{
		EntityID: b.ID, X: b.X, Y: b.Y, Z: b.Z,
		Width: 2 * entity.BoatHalfWidth, Height: entity.BoatHeight, Present: true,
	}
	s.boatsMu.Unlock()
	return c.tieLedOnto(it.w, holder, holder.Y+0.5*entity.BoatHeight, it.uuid, nil)
}

func (c *client) tieLedOnto(w *world.World, holder entity.LeashHolder, cy float64, holderID uuid.UUID, skip *mobEntity) bool {
	s := c.srv
	cx, cz := holder.X, holder.Z
	ref := leashRef{holder: holderID}
	moved, _ := c.tieMobsAllowed(w, c.player.EntityID, cx, cy, cz, &holder, ref, holderID, skip)
	for _, e := range moved {
		s.mobsMu.Lock()
		rides := e.mob.RidesVehicle
		s.mobsMu.Unlock()
		if rides {
			s.dismountMob(e)
			s.mobsMu.Lock()
			stillRides := e.mob.RidesVehicle
			s.mobsMu.Unlock()
			if stillRides {
				s.mobLeftItsVehicle(e)
			}
		}
	}
	boats, _ := c.tieBoatsAllowed(w, c.player.EntityID, cx, cy, cz, &holder, ref, holderID)
	if len(moved) == 0 && len(boats) == 0 {
		return false
	}
	for _, e := range moved {
		s.broadcastWorld(w, protocol.IDPlaySetEntityLink, leashLinkPayload(e.mob.ID, holder.EntityID))
	}
	for _, id := range boats {
		s.broadcastWorld(w, protocol.IDPlaySetEntityLink, leashLinkPayload(id, holder.EntityID))
	}
	c.gameEventAtCell(rules.GameEventEntityAction,
		int32(math.Floor(holder.X)), int32(math.Floor(holder.Y)), int32(math.Floor(holder.Z)))
	s.broadcastSoundID(w, knotSoundTied, protocol.SoundCategoryNeutral, holder.X, holder.Y, holder.Z, 1.0, 1.0)
	c.useSwing = swingServer
	return true
}

func (c *client) bindLeadToMob(ent *mobEntity, held protocol.ItemStack, hand int32) (handled bool, err error) {
	s := c.srv
	item := registry.Item(held.ItemID)
	// Release the knot lock before taking the mob lock.
	playerIDs := s.playerEntityIDs()
	holder := c.playerHolderSnapshot()

	if c.pluginListening(pluginruntime.PlayerLeashEntity) {
		s.mobsMu.Lock()
		untie := !ent.mob.Dead && ent.mob.LeashHolderID == c.player.EntityID
		tie := !untie && !ent.mob.Dead && item == registry.ItemLead && entity.Leashable(ent.mob.Type) &&
			!playerIDs[ent.mob.LeashHolderID] && entity.LeashableBy(ent.mob, holder)
		s.mobsMu.Unlock()
		if (untie || tie) && !c.leashAllowed(ent.uuid, c.player.UUID, untie) {
			return true, nil // the lead stays in hand
		}
	}

	s.mobsMu.Lock()
	if !ent.mob.Dead && ent.mob.LeashHolderID == c.player.EntityID {
		w := ent.w
		x, y, z := ent.mob.X, ent.mob.Y, ent.mob.Z
		id := ent.mob.ID
		ent.mob.RemoveLeash()
		after := s.bodyInteraction(ent)
		s.mobsMu.Unlock()
		if c.player.GameMode() != protocol.GameModeCreative {
			s.dropLeadItem(w, x, y, z)
		}
		s.broadcastWorld(w, protocol.IDPlaySetEntityLink, leashLinkPayload(id, 0))
		s.broadcastSoundID(w,
			knotSoundUntied, protocol.SoundCategoryNeutral, x, y, z, 1.0, 1.0)
		c.interactedWithEntityAdvancements(after, protocol.ItemStack{})
		return true, nil
	}
	if ent.mob.Dead || item != registry.ItemLead || !entity.Leashable(ent.mob.Type) ||
		playerIDs[ent.mob.LeashHolderID] || !entity.LeashableBy(ent.mob, holder) {
		s.mobsMu.Unlock()
		return false, nil
	}
	w := ent.w
	x, y, z := ent.mob.X, ent.mob.Y, ent.mob.Z
	id := ent.mob.ID
	leftKnot := ent.mob.LeashHolderID
	riding := ent.mob.RidesVehicle
	ent.tieLeash(holder.EntityID, leashRef{holder: c.player.UUID})
	after := s.bodyInteraction(ent)
	s.mobsMu.Unlock()
	if riding {
		s.dismountMob(ent)
		if ent.mob.RidesVehicle {
			s.mobLeftItsVehicle(ent)
		}
	}

	if leftKnot != 0 {
		s.dropLeadItem(w, x, y, z)
		s.broadcastWorld(w, protocol.IDPlaySetEntityLink, leashLinkPayload(id, 0))
	}
	s.broadcastWorld(w, protocol.IDPlaySetEntityLink, leashLinkPayload(id, holder.EntityID))
	s.broadcastSoundID(w,
		knotSoundTied, protocol.SoundCategoryNeutral, x, y, z, 1.0, 1.0)

	c.useSwing = swingServer
	if c.player.GameMode() != protocol.GameModeCreative {
		if err := c.consumeHeld(hand); err != nil {
			return true, err
		}
	}
	if leftKnot != 0 {
		if knot := s.knotByEntityID(w, leftKnot); knot != nil {
			s.discardEmptiedKnot(knot)
		}
	}
	c.interactedWithEntityAdvancements(after, held)
	return true, nil
}

// Call without holding the mob lock.
func (s *Server) playerEntityIDs() map[int32]bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make(map[int32]bool, len(s.clients))
	for _, c := range s.clients {
		ids[c.player.EntityID] = true
	}
	return ids
}

func (s *Server) dropLeadItem(w *world.World, x, y, z float64) {
	s.spawnItem(w, protocol.ItemStack{ItemID: int32(registry.ItemLead), Count: 1},
		x, y, z,
		s.popRng.Float64()*0.2-0.1, 0.2, s.popRng.Float64()*0.2-0.1,
		entity.BreakPickupDelay)
}

type arrowKnotHit struct {
	hitSound registry.Sound
	w        *world.World
	knotID   int32
	arrow    *arrowEntity
	mob      bool
	creative bool
}

func (s *Server) arrowHitKnot(hit arrowKnotHit) bool {
	tell, ok := s.knotTellByEntityID(hit.w, hit.knotID)
	if !ok {
		return true
	}
	if (tell.invulnerable && !hit.creative) || (hit.mob && !hit.w.BoolRule(world.RuleMobGriefing)) {
		return false
	}
	s.nonLivingDied(tell.w, tell.x, tell.y, tell.z, rules.GameEventContext{})
	s.downKnot(tell)
	return true
}

func (c *client) attackKnot(target int32) bool {
	s := c.srv
	tell, ok := s.knotTellByEntityID(c.theWorld(), target)
	if !ok {
		return false
	}
	creative := c.player.GameMode() == protocol.GameModeCreative
	minX, minY, minZ, maxX, maxY, maxZ := tell.box()
	if !c.withinAttackRange(minX, minY, minZ, maxX, maxY, maxZ) {
		return true
	}
	if !c.mayInteractAt(int32(math.Floor(tell.x)), int32(math.Floor(tell.z))) {
		return true
	}
	if tell.invulnerable && !creative {
		c.attackSound(soundAttackNoDamage)
		return true
	}
	s.nonLivingDied(tell.w, tell.x, tell.y, tell.z, rules.GameEventContext{})
	s.downKnot(tell)
	return true
}

type mobLeashDrop struct {
	w          *world.World
	mobID      int32
	holder     int32
	x, y, z    float64
	broke      bool
	hx, hy, hz float64

	laid bool

	untracked bool
}

func (s *Server) tickKnots() {
	watchers := s.trackingWatchers()
	near := nearbyTracking(watchers)
	defer near.release()

	var downed []knotTell
	var out trackSends
	s.lockTick(&s.knotsMu)
	alive := s.knots[:0]
	for _, k := range s.knots {
		k.checkInterval++
		if k.checkInterval > knotPollTicks {
			k.checkInterval = 0
			if !knotSurvives(k.w, k.x, k.y, k.z) {
				downed = append(downed, knotTellOf(k))
				knotTracker.unfile(k)
				continue
			}
		}
		alive = append(alive, k)
	}
	s.knots = alive
	for _, k := range alive {
		body := knotTracker.body(k)
		mt := body.teleportTick()
		for _, i := range body.watchers(near) {
			wh := watchers[i]
			if wh.c.theWorld() != k.w {
				continue // a player of another dimension never sees it
			}
			if was, seen := body.settle(wh.c, wh.x, wh.z, wh.chunkRadius, &out); seen && mt.teleported {
				body.moveTold(was, wh.c, mt, &out)
			}
		}
	}
	s.unlockTick(&s.knotsMu)

	out.send()
	for _, tell := range downed {
		s.downKnot(tell)
	}
}

func (t *mobDimTick) leashDropped(fx *mobEffects, ev entity.MobEvent) {
	w := t.w
	fx.leashDrops = append(fx.leashDrops, mobLeashDrop{
		w: w, mobID: ev.Mob.ID, holder: ev.HolderID,
		x: ev.MobX, y: ev.MobY, z: ev.MobZ,
		broke: ev.Broke, hx: ev.X, hy: ev.Y, hz: ev.Z,
		untracked: ev.Untracked,
	})
}

const shearsSnipSound = registry.SoundItemShearsSnip

func (s *Server) cutHeldLeashesLocked(w *world.World, id int32, cx, cy, cz float64, drops []mobLeashDrop) []mobLeashDrop {
	for _, ent := range s.mobsLeashedToLocked(w, id, cx, cy, cz) {
		if holder := ent.mob.RemoveLeash(); holder != 0 {
			drops = append(drops, mobLeashDrop{w: w, mobID: ent.mob.ID, holder: holder,
				x: ent.mob.X, y: ent.mob.Y, z: ent.mob.Z})
		}
	}
	return drops
}

func (s *Server) finishLeashShear(w *world.World, drops []mobLeashDrop, x, y, z float64, ctx rules.GameEventContext, category int32) bool {
	if len(drops) == 0 {
		return false
	}
	lay := w.BoolRule(world.RuleEntityDrops)
	for _, d := range drops {
		s.finishLeashDrop(d, lay)
	}
	s.gameEvent(w, rules.GameEventShear, x, y, z, ctx)
	s.broadcastSoundID(w, shearsSnipSound, category, x, y, z, 1, 1)
	return true
}

func (c *client) dropAllLeashConnections() bool {
	w := c.theWorld()
	h := playerLeashHolder(c)
	s := c.srv
	s.mobsMu.Lock()
	drops := s.cutHeldLeashesLocked(w, c.player.EntityID, h.X, h.Y+0.5*h.Height, h.Z, nil)
	s.mobsMu.Unlock()
	// boatsMu is taken with no other server lock held, so mobsMu waits.
	s.boatsMu.Lock()
	for _, it := range s.boats {
		if it.w == w && !it.boat.Dead && it.holder == c.player.EntityID {
			drops = append(drops, mobLeashDrop{w: w, mobID: it.boat.ID, holder: it.untie(),
				x: it.boat.X, y: it.boat.Y, z: it.boat.Z})
		}
	}
	s.boatsMu.Unlock()
	if len(drops) == 0 {
		return false
	}
	lay := w.BoolRule(world.RuleEntityDrops)
	for _, d := range drops {
		s.finishLeashDrop(d, lay)
	}
	s.gameEvent(w, rules.GameEventShear, h.X, h.Y, h.Z, rules.GameEventContext{})
	return true
}

func (c *client) finishPlayerLeashShear(w *world.World, drops []mobLeashDrop, x, y, z float64, hand int32) bool {
	if !c.srv.finishLeashShear(w, drops, x, y, z, c.gameEventContext(0), protocol.SoundCategoryPlayer) {
		return false
	}
	c.wearHeld(hand, 1)
	c.useSwing = swingPredicted
	return true
}

func (s *Server) cutLeashesOfMob(ent *mobEntity) (drops []mobLeashDrop, x, y, z float64) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	m := ent.mob
	if m.Dead {
		return nil, 0, 0, 0
	}
	if holder := m.RemoveLeash(); holder != 0 {
		drops = append(drops, mobLeashDrop{w: ent.w, mobID: m.ID, holder: holder, x: m.X, y: m.Y, z: m.Z})
	}
	drops = s.cutHeldLeashesLocked(ent.w, m.ID, m.X, m.Y+0.5*m.BbHeight(), m.Z, drops)
	return drops, m.X, m.Y, m.Z
}

func (c *client) shearLeashesOfMob(ent *mobEntity, hand int32) bool {
	drops, x, y, z := c.srv.cutLeashesOfMob(ent)
	return c.finishPlayerLeashShear(ent.w, drops, x, y, z, hand)
}

func (s *Server) cutKnotLeashes(t knotTell) []mobLeashDrop {
	s.mobsMu.Lock()
	drops := s.cutHeldLeashesLocked(t.w, t.id, t.x, t.y+0.5*knotHeight, t.z, nil)
	s.mobsMu.Unlock()
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	for _, it := range s.boats {
		if !it.boat.Dead && it.w == t.w && it.holder == t.id {
			drops = append(drops, mobLeashDrop{w: t.w, mobID: it.boat.ID, holder: it.untie(),
				x: it.boat.X, y: it.boat.Y, z: it.boat.Z})
		}
	}
	return drops
}

func (s *Server) knotsIn(w *world.World, minX, minY, minZ, maxX, maxY, maxZ float64) []knotTell {
	s.knotsMu.Lock()
	defer s.knotsMu.Unlock()
	var in []knotTell
	for _, k := range s.knots {
		if k.w != w {
			continue
		}
		t := knotTellOf(k)
		x0, y0, z0, x1, y1, z1 := t.box()
		if x0 < maxX && x1 > minX && y0 < maxY && y1 > minY && z0 < maxZ && z1 > minZ {
			in = append(in, t)
		}
	}
	return in
}
