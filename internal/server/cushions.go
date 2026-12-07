package server

import (
	"maps"
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const cushionPollTicks = 100

const (
	cushionSoundPlace = registry.SoundEntityCushionPlace
	cushionSoundBreak = registry.SoundEntityCushionBreak
	cushionSoundSit   = registry.SoundEntityCushionSit
	cushionSoundGetUp = registry.SoundEntityCushionGetUp
)

func cushionColorOfItem(item registry.Item) (int32, bool) {
	if item < registry.ItemWhiteCushion || item > registry.ItemBlackCushion {
		return 0, false
	}
	return int32(item - registry.ItemWhiteCushion), true
}

func isCushionItem(s protocol.ItemStack) bool {
	_, ok := cushionColorOfItem(registry.Item(s.ItemID))
	return ok
}

func (c *client) placeCushion(hand, x, y, z int32, ctx rules.PlacementContext) (handled bool, err error) {
	c.useSwing = swingNone
	stack := c.heldItem(hand)
	color, ok := cushionColorOfItem(registry.Item(stack.ItemID))
	if !ok {
		return false, nil
	}
	s, w := c.srv, c.theWorld()
	pos := c.player.Position()
	face := ctx.Face
	clickY := float64(y) + float64(ctx.CursorY)
	if f, hitY, ok := rules.CushionClickOnCollision(w.BlockAt(x, y, z), x, y, z,
		pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z,
		float64(x)+float64(ctx.CursorX), clickY, float64(z)+float64(ctx.CursorZ)); ok {
		face, clickY = f, hitY
	}
	if face != protocol.FaceTop {
		return true, nil
	}
	ex, ez := float64(x)+0.5, float64(z)+0.5
	minX, minY, minZ, maxX, maxY, maxZ := entity.FixtureBox(entity.FixtureCushion, nil, ex, clickY, ez)
	if !rules.CushionCanBePlacedAt(w, minX, minY, minZ, maxX, maxY, maxZ) ||
		s.cushionOverlaps(w, minX, minY, minZ, maxX, maxY, maxZ) {
		return true, nil
	}
	if stack.Removes(protocol.DataComponentCushionColor) {
		color = 0 // vanilla: Cushion.DEFAULT_COLOR
	} else if id, _, ok := registry.StackVariant(stack, protocol.DataComponentCushionColor); ok {
		color = id
	}
	tag := nbt.Compound{"color": nbt.String(registry.DyeNames[color])}
	cushionItemData(tag, stack)
	ent := fixtureOfTag(s, w, summonTag(tag, entity.FixtureCushion, ex, clickY, ez))
	if ent == nil {
		return true, nil
	}
	ent.yaw, ent.pitch = rules.CushionYaw(pos.Yaw), 0
	c.useSwing = swingPredicted
	fixtureTracker.register(s, ent)
	if rules.CushionInFire(w, minX, minY, minZ, maxX, maxY, maxZ) && !s.cushionInvulnerable(ent) {
		s.breakCushion(ent, cushionDrops)
	}
	s.broadcastSoundID(w, cushionSoundPlace, protocol.SoundCategoryBlock, ex, clickY, ez, 0.75, 0.8)
	c.gameEventAt(rules.GameEventEntityPlace, ex, clickY, ez, 0)
	c.awardUsedHeld(hand)
	if c.player.GameMode() != protocol.GameModeCreative {
		return true, c.consumeHeld(hand)
	}
	return true, nil
}

func cushionItemData(tag nbt.Compound, stack protocol.ItemStack) {
	if stack.CustomName != nil {
		tag["CustomName"] = protocol.TextTag(*stack.CustomName)
	}
	if custom := stack.CustomData(); custom != nil {
		tag["data"] = custom
	}
	for _, raw := range stack.Raw {
		if raw.Type != protocol.DataComponentEntityData {
			continue
		}
		r := protocol.NewReader(raw.Data)
		if typ := r.ReadVarInt(); r.Err() != nil || typ != int32(registry.EntityTypeCushion) {
			return
		}
		if decoded, _, err := nbt.DecodeNetwork(r.Rest()); err == nil {
			if compound, ok := decoded.(nbt.Compound); ok {
				maps.Copy(tag, compound)
			}
		}
		return
	}
}

func (s *Server) cushionOverlaps(w *world.World, minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	for _, ent := range s.fixtures {
		if ent.dead || ent.w != w || ent.kind != entity.FixtureCushion {
			continue
		}
		x0, y0, z0, x1, y1, z1 := entity.FixtureBox(ent.kind, ent.tag, ent.x, ent.y, ent.z)
		if x0 < maxX && x1 > minX && y0 < maxY && y1 > minY && z0 < maxZ && z1 > minZ {
			return true
		}
	}
	return false
}

func (c *client) attackCushion(target int32) bool {
	s := c.srv
	ent := s.fixtureByEntityID(c.theWorld(), target, entity.FixtureCushion)
	if ent == nil {
		return false
	}
	s.fixturesMu.Lock()
	minX, minY, minZ, maxX, maxY, maxZ := entity.FixtureBox(ent.kind, ent.tag, ent.x, ent.y, ent.z)
	cx, cz := int32(math.Floor(ent.x)), int32(math.Floor(ent.z))
	s.fixturesMu.Unlock()
	creative := c.player.GameMode() == protocol.GameModeCreative
	if !c.withinAttackRange(minX, minY, minZ, maxX, maxY, maxZ) {
		return true
	}
	if !rules.ModeMayBuild(c.player.GameMode()) || !c.mayInteractAt(cx, cz) {
		return true
	}
	if !creative && s.cushionInvulnerable(ent) {
		c.attackSound(soundAttackNoDamage)
		return true
	}
	s.breakCushion(ent, cushionBreakBy(creative))
	return true
}

func (s *Server) cushionInvulnerable(ent *fixtureEntity) bool {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	return nbt.BoolField(ent.tag, "Invulnerable")
}

type cushionBreak uint8

const (
	cushionDrops    cushionBreak = iota
	cushionDropless              // a creative breaker
	cushionStruck
)

const cushionStruckInvulnerableTicks = 20

func cushionBreakBy(creative bool) cushionBreak {
	if creative {
		return cushionDropless
	}
	return cushionDrops
}

func (s *Server) breakCushion(ent *fixtureEntity, cause cushionBreak) bool {
	s.fixturesMu.Lock()
	if ent.dead {
		s.fixturesMu.Unlock()
		return false
	}
	fixtureTracker.removeLocked(s, ent)
	w, x, y, z := ent.w, ent.x, ent.y, ent.z
	color := entity.CushionColor(ent.tag)
	name, named := protocol.StyledTextOf(ent.tag["CustomName"])
	riders := slices.Clone(ent.riders)
	s.fixturesMu.Unlock()

	ejectCushionRiders(riders)
	s.broadcastWorld(w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{ent.id}))
	s.gameEvent(w, rules.GameEventEntityDie, x, y, z, rules.GameEventContext{})
	s.broadcastSoundID(w, cushionSoundBreak, protocol.SoundCategoryNeutral, x, y, z, 1, 1)
	s.sendBlockParticles(w, protocol.ParticleBlock, (registry.BlockWhiteWool + registry.Block(color)).DefaultState(),
		x, y+entity.CushionHeight*2/3, z, entity.CushionWidth/4, entity.CushionHeight/4, entity.CushionWidth/4, 0.05, 10)
	if cause == cushionDropless || !w.BoolRule(world.RuleEntityDrops) {
		return true
	}
	stack := protocol.ItemStack{ItemID: int32(registry.ItemWhiteCushion) + color, Count: 1}
	if named {
		stack.CustomName = &name
	}
	drop := s.newItemAtFeet(w, stack, x, y, z)
	if cause == cushionStruck {
		drop.item.InvulnerableTime = cushionStruckInvulnerableTicks
	}
	s.registerFreshItem(drop)
	return true
}

func (s *Server) cushionInHarm(ent *fixtureEntity) bool {
	s.fixturesMu.Lock()
	minX, minY, minZ, maxX, maxY, maxZ := entity.FixtureBox(ent.kind, ent.tag, ent.x, ent.y, ent.z)
	cx, cy, cz := int32(math.Floor(ent.x)), int32(math.Floor(ent.y)), int32(math.Floor(ent.z))
	w := ent.w
	s.fixturesMu.Unlock()
	return rules.CushionInFire(w, minX, minY, minZ, maxX, maxY, maxZ) ||
		registry.BlockOf(w.BlockAt(cx, cy, cz)) == registry.BlockLava
}

func (s *Server) tickCushions() {
	s.tickCushionRiders()
	s.lockTick(&s.fixturesMu)
	var due []*fixtureEntity
	for _, ent := range s.fixtures {
		if ent.dead || ent.kind != entity.FixtureCushion {
			continue
		}
		ent.age++
		if ent.age%(cushionPollTicks+1) == 0 {
			due = append(due, ent)
		}
	}
	s.unlockTick(&s.fixturesMu)
	for _, ent := range due {
		if s.cushionInHarm(ent) {
			if !s.cushionInvulnerable(ent) {
				s.breakCushion(ent, cushionDrops)
				continue
			}
		}
		minX, minY, minZ, maxX, maxY, maxZ := s.fixtureBox(ent)
		if !rules.CushionSurvives(ent.w, minX, minY, minZ, maxX, maxY, maxZ) {
			s.breakCushion(ent, cushionDrops)
		}
	}
}

func (s *Server) cushionsWhere(w *world.World, hit func(minX, minY, minZ, maxX, maxY, maxZ, x, y, z float64) bool) []*fixtureEntity {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	var out []*fixtureEntity
	for _, ent := range s.fixtures {
		if ent.dead || ent.w != w || ent.kind != entity.FixtureCushion {
			continue
		}
		minX, minY, minZ, maxX, maxY, maxZ := entity.FixtureBox(ent.kind, ent.tag, ent.x, ent.y, ent.z)
		if hit(minX, minY, minZ, maxX, maxY, maxZ, ent.x, ent.y, ent.z) {
			out = append(out, ent)
		}
	}
	return out
}

func (s *Server) cushionSnapshots(reach *thrownReach) map[*world.World][]entity.ArrowTarget {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	var byWorld map[*world.World][]entity.ArrowTarget
	for ent := range reachedBodies(reach, s.fixtures, &s.fixtureChunks, func(e *fixtureEntity) *world.World { return e.w }) {
		if ent.dead || ent.kind != entity.FixtureCushion {
			continue
		}
		if byWorld == nil {
			byWorld = make(map[*world.World][]entity.ArrowTarget)
		}
		minX, minY, minZ, maxX, maxY, maxZ := entity.FixtureBox(ent.kind, ent.tag, ent.x, ent.y, ent.z)
		byWorld[ent.w] = append(byWorld[ent.w], entity.ArrowTarget{
			EntityID: ent.id, Type: protocol.EntityTypeCushion,
			MinX: minX, MinY: minY, MinZ: minZ, MaxX: maxX, MaxY: maxY, MaxZ: maxZ,
		})
	}
	for _, ts := range byWorld {
		sortReached(reach, ts)
	}
	return byWorld
}

type cushionProjectileHit struct {
	hitSound registry.Sound
	w        *world.World
	id       int32
	shooter  *client
	mob      bool
	arrow    *arrowEntity
}

func (s *Server) projectileHitCushion(hit cushionProjectileHit) bool {
	ent := s.fixtureByEntityID(hit.w, hit.id, entity.FixtureCushion)
	if ent == nil {
		return true
	}
	if hit.mob && !hit.w.BoolRule(world.RuleMobGriefing) {
		return false
	}
	if c := hit.shooter; c != nil {
		s.fixturesMu.Lock()
		cx, cz := int32(math.Floor(ent.x)), int32(math.Floor(ent.z))
		s.fixturesMu.Unlock()
		if !rules.ModeMayBuild(c.player.GameMode()) || !c.mayInteractAt(cx, cz) {
			return false
		}
	}
	creative := creativeClient(hit.shooter)
	if !creative && s.cushionInvulnerable(ent) {
		return false
	}
	s.breakCushion(ent, cushionBreakBy(creative))
	return true
}

func (c *client) useOnCushion(ent *fixtureEntity, sneaking bool) error {
	s := c.srv
	pos := c.player.Position()
	minX, minY, minZ, maxX, maxY, maxZ := s.fixtureBox(ent)
	if !rules.WithinEntityInteractionRange(c.entityRange(),
		pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z,
		minX, minY, minZ, maxX, maxY, maxZ) {
		return nil
	}
	s.fixturesMu.Lock()
	occupied := len(ent.riders) > 0
	s.fixturesMu.Unlock()
	if sneaking || occupied || !s.mountCushion(c, ent, false) {
		return nil
	}
	s.fixturesMu.Lock()
	w, x, y, z := ent.w, ent.x, ent.y, ent.z
	s.fixturesMu.Unlock()
	c.useSwing = swingServer
	s.broadcastSoundID(w, cushionSoundSit, protocol.SoundCategoryNeutral, x, y, z, 1, 1)
	return nil
}

func (s *Server) mountCushion(rider *client, ent *fixtureEntity, force bool) bool {
	if rider.cushion.Load() == ent || rider.player.Vitals().Dead || !force && !rider.mountAllowed(ent.uuid, false) {
		return false
	}
	s.fixturesMu.Lock()
	ok := !ent.dead && (force || len(ent.riders) == 0)
	s.fixturesMu.Unlock()
	if !ok {
		return false
	}
	if rider.isPassenger() {
		rider.dismountBoat(false)
		rider.dismountMinecart(false)
		rider.dismountCushion(false)
	}
	s.fixturesMu.Lock()
	if ent.dead || rider.isPassenger() || (!force && len(ent.riders) > 0) {
		s.fixturesMu.Unlock()
		return false
	}
	ent.riders = append(ent.riders, rider)
	rider.cushion.Store(ent)
	w, id, ids := ent.w, ent.id, cushionRiderIDs(ent)
	bx, by, bz := ent.x, ent.y, ent.z
	x, y, z := bx, entity.CushionSeatY(by), bz
	s.fixturesMu.Unlock()

	s.gameEvent(w, rules.GameEventEntityMount, bx, by, bz, rider.gameEventContext(0))
	s.broadcastWorld(w, protocol.IDPlaySetPassengers, setPassengersPayload(id, ids))
	pos := rider.player.Position()
	pos.X, pos.Y, pos.Z = x, y, z
	rider.move(pos, false)
	startedRidingAdvancements([]*client{rider})
	return true
}

func cushionRiderIDs(ent *fixtureEntity) []int32 {
	return appendCushionRiderIDs(make([]int32, 0, len(ent.riders)), ent)
}

func appendCushionRiderIDs(ids []int32, ent *fixtureEntity) []int32 {
	for _, r := range ent.riders {
		ids = append(ids, r.player.EntityID)
	}
	return ids
}

func (c *client) ridingCushion() bool { return c.cushion.Load() != nil }

func (c *client) dismountCushion(step bool) {
	ent := c.cushion.Load()
	if ent == nil {
		return
	}
	s := c.srv
	s.fixturesMu.Lock()
	i := slices.Index(ent.riders, c)
	if i < 0 {
		s.fixturesMu.Unlock()
		return
	}
	ent.riders = slices.Delete(ent.riders, i, i+1)
	c.cushion.Store(nil)
	w, id, ids, removed := ent.w, ent.id, cushionRiderIDs(ent), ent.dead
	x, y, z := ent.x, ent.y, ent.z
	s.fixturesMu.Unlock()

	s.gameEvent(w, rules.GameEventEntityDismount, x, y, z, c.gameEventContext(0))
	s.broadcastWorld(w, protocol.IDPlaySetPassengers, setPassengersPayload(id, ids))
	if step && !c.player.Vitals().Dead {
		pos := c.player.Position()
		spot := player.Position{X: x, Y: y + entity.CushionHeight, Z: z, Yaw: pos.Yaw, Pitch: pos.Pitch}
		if removed {
			d := c.dims(c.player.Appearance().Pose)
			spot.X, spot.Y, spot.Z = entity.OffRemovedVehicle(c.theWorld(), pos.X, pos.Y, pos.Z, y, d.Width, d.Height)
		}
		c.move(spot, false)
		c.dismountTo(spot)
		c.updateAppearance(func(*player.Appearance) {})
	}
	if !removed {
		s.broadcastSoundID(w, cushionSoundGetUp, protocol.SoundCategoryNeutral, x, y, z, 1, 1)
	}
}

func ejectCushionRiders(riders []*client) {
	for _, r := range riders {
		r.dismountCushion(true)
	}
}

func (s *Server) tickCushionRiders() {
	s.mu.RLock()
	var gone []*client
	for _, c := range s.clients {
		ent := c.cushion.Load()
		if ent == nil {
			continue
		}
		s.lockTick(&s.fixturesMu)
		if ent.dead || ent.w != c.theWorld() {
			gone = append(gone, c)
		}
		s.unlockTick(&s.fixturesMu)
	}
	s.mu.RUnlock()
	for _, c := range gone {
		c.dismountCushion(true)
	}
}

func isCushionTag(id nbt.String) bool { return string(id) == entity.FixtureCushion }

// Clear the stored copy before showing the rider again.
func (c *client) savedCushion(ent *fixtureEntity, take bool) nbt.Compound {
	s := c.srv
	s.fixturesMu.Lock()
	if ent.dead || len(ent.riders) != 1 {
		s.fixturesMu.Unlock()
		return nil
	}
	tag := fixtureTag(ent)
	s.fixturesMu.Unlock()
	if take {
		c.dismountCushion(false)
		fixtureTracker.kill(s, ent)
	}
	return nbt.Compound{"Attach": nbt.UUIDToIntArray(ent.uuid), "Entity": tag}
}

func (s *Server) remountSavedCushion(c *client, w *world.World, tag nbt.Compound, identity uuid.UUID) {
	s.fixturesMu.Lock()
	var standing *fixtureEntity
	for _, ent := range s.fixtures {
		if !ent.dead && ent.w == w && ent.uuid == identity {
			standing = ent
			break
		}
	}
	s.fixturesMu.Unlock()
	if standing == nil {
		if standing = fixtureOfTag(s, w, tag); standing == nil {
			return
		}
		fixtureTracker.register(s, standing)
		s.joinTagTeam(tagTeam{identity: identity, tag: tag})
	}
	s.mountCushion(c, standing, false)
}
