package server

import (
	"log/slog"
	"maps"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const enderPearlEndermiteChance = 0.05

const enderPearlLandingHurt = 5.0

const (
	pearlTicketRadius  = 2
	pearlTicketTimeout = 40
)

func (s *Server) followPearlHold(it *thrownEntity) {
	if s.clientByUUID(it.ownerUUID) == nil {
		return
	}
	pos := world.ChunkPos{X: world.ChunkOf(it.throwable.X), Z: world.ChunkOf(it.throwable.Z)}
	now, _ := it.w.Time()
	if it.holding && it.holdWorld == it.w && it.holdPos == pos && now < it.holdRenew {
		return
	}
	it.holdWorld, it.holdPos, it.holding, it.holdRenew = it.w, pos, true, now+pearlTicketTimeout-1
	it.w.AddTimedTicket(pos, pearlTicketRadius, now+pearlTicketTimeout)
}

type pearlLanding struct {
	w       *world.World
	id      int32
	it      *thrownEntity
	x, y, z float64
	owner   *client
	seenBy  []*client

	endermite bool
}

// Pearl teleports zero the owner's motion. Vanilla preserves it.
func (s *Server) landPearl(land pearlLanding) {
	owner := land.owner
	if owner != nil && !pearlMayCarryOwner(owner, land.w) {
		owner = nil
	}
	if owner != nil {
		pos := owner.player.Position()
		s.spawnPearlEndermite(land, owner, pos)
		pos.X, pos.Y, pos.Z = land.x, land.y, land.z
		if owner.theWorld() == land.w {
			pearlCoolOwner(land, owner)
			owner.leaveVehicleForTeleport()
			owner.teleport(command.Move{Pos: pos})
			owner.tp.mu.Lock()
			owner.sendMovement(owner.player.Position())
			owner.tp.mu.Unlock()
			s.pearlLandingTelling(land, owner)
		} else {
			go s.carryPearlOwner(land, owner, pos)
		}
	}
	for _, c := range land.seenBy {
		c.send(protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{land.id}))
	}
}

func (s *Server) spawnPearlEndermite(land pearlLanding, owner *client, pos player.Position) {
	if !land.endermite || !spawningMonsters(land.w) ||
		land.w.Difficulty() == rules.DifficultyPeaceful {
		return
	}
	s.spawnMobArriving(s.dimensionOfWorld(land.w), entity.TypeEndermite, pos.X, pos.Y, pos.Z, 0, nil,
		false, "", false, func(e *mobEntity) { e.mob.Yaw, e.mob.Pitch = pos.Yaw, pos.Pitch })
}

func (s *Server) carryPearlOwner(land pearlLanding, owner *client, pos player.Position) {
	if hook := s.carryPearlHook; hook != nil {
		hook()
	}
	dim := s.dimensionOfWorld(land.w)
	if !pearlMayCarryOwner(owner, land.w) || dim == owner.dimension() {
		return
	}
	if !owner.traveling.CompareAndSwap(false, true) {
		return
	}
	defer owner.traveling.Store(false)
	pearlCoolOwner(land, owner)
	if err := owner.enterDimensionHeld(dim, command.Move{Pos: pos}, respawnNone, false); err != nil {
		slog.Warn("an ender pearl could not carry its owner across",
			"owner", owner.player.Name, "error", err)
		return
	}
	s.pearlLandingTelling(land, owner)
}

func (s *Server) pearlLandingTelling(land pearlLanding, owner *client) {
	if owner.theWorld() != land.w {
		return
	}
	owner.player.UpdateVitals(func(v *player.Vitals) {
		v.FallDistance = 0
		rules.ResetImpulse(v)
	})
	owner.hurt(enderPearlLandingHurt, rules.DamageTypeEnderPearl, nil)
	s.broadcastSoundID(land.w, registry.SoundEntityPlayerTeleport, protocol.SoundCategoryPlayer,
		land.x, land.y, land.z, 1, 1)
}

func pearlCoolOwner(land pearlLanding, owner *client) {
	if land.it.portal.Cooldown > 0 {
		owner.portalCooldown.Store(playerPortalCooldownTicks)
	}
}

func pearlMayCarryOwner(owner *client, w *world.World) bool {
	v := owner.player.Vitals()
	if owner.theWorld() == w {
		return !v.Dead && !owner.player.Sleep().Lying
	}
	return !v.Dead
}

func (s *Server) savedPearlTags(owner uuid.UUID) []nbt.Tag {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	var pearls []nbt.Tag
	for _, it := range s.thrown {
		if it.throwable.Dead || it.throwable.Kind != entity.ThrownEnderPearl ||
			it.ownerUUID != owner {
			continue
		}
		pearls = append(pearls, s.pearlSavedTag(it))
	}
	return pearls
}

func (s *Server) pearlSavedTag(it *thrownEntity) *nbt.OrderedCompound {
	tag := thrownTag(it)
	tag.Set("ender_pearl_dimension", nbt.String(s.dimensionOfWorld(it.w).name))
	return tag
}

const pearlEntityID = "minecraft:ender_pearl"

func (s *Server) takePearlsForLeave(c *client) []nbt.Tag {
	s.arrowsMu.Lock()
	taken := s.thrown[:0]
	var leaving []*thrownEntity
	var saved []nbt.Tag
	for _, it := range s.thrown {
		if !it.throwable.Dead && it.throwable.Kind == entity.ThrownEnderPearl &&
			it.ownerUUID == c.player.UUID {
			leaving = append(leaving, it)
			saved = append(saved, s.pearlSavedTag(it))
			thrownTracker.unfile(it)
			continue
		}
		taken = append(taken, it)
	}
	s.thrown = taken
	s.arrowsMu.Unlock()

	takenFrom := make(map[*client][]int32)
	for _, it := range leaving {
		for id := range it.tracked.all() {
			if watcher := s.clientByUUID(id); watcher != nil {
				takenFrom[watcher] = append(takenFrom[watcher], it.throwable.ID)
			}
		}
	}
	for watcher, ids := range takenFrom {
		watcher.send(protocol.IDPlayRemoveEntities, removeEntitiesPayload(ids))
	}
	return saved
}

func (s *Server) raisePlayerPearls(c *client, savedPearls []nbt.Compound) {
	for _, compound := range savedPearls {
		name, _ := nbt.Get[nbt.String](compound, "id")
		if name != pearlEntityID {
			slog.Warn("a saved ender pearl is no ender pearl, skipping",
				"id", string(name))
			continue
		}
		dimName, ok := nbt.Get[nbt.String](compound, "ender_pearl_dimension")
		if !ok {
			slog.Warn("a saved ender pearl names no dimension, skipping")
			continue
		}
		dim := s.dimensionByName(string(dimName))
		if dim.name != string(dimName) {
			slog.Warn("a saved ender pearl's dimension is not the server's, skipping",
				"dimension", string(dimName))
			continue
		}
		it := s.pearlOfSavedTag(c, dim.w, compound)
		if it == nil {
			continue
		}
		if s.summonDuplicate(it.uuid) {
			slog.Warn("not loading a saved ender pearl whose UUID is already in the world", "uuid", it.uuid)
			continue
		}
		s.registerThrown(it)
	}
}

func (s *Server) pearlOfSavedTag(c *client, w *world.World, compound nbt.Compound) *thrownEntity {
	x, y, z, ok := entityPositionOfTag(compound)
	if !ok {
		slog.Warn("a saved ender pearl has no place in it, skipping")
		return nil
	}
	identity, ok := entityUUIDOfTag(compound)
	if !ok {
		slog.Warn("a saved ender pearl has no identity in it, skipping")
		return nil
	}
	pearlItem, hasPearl := registry.ItemID(pearlEntityID)
	if !hasPearl {
		return nil
	}
	vx, vy, vz := entityMotionOfTag(compound)
	eid := s.nextEntity()
	t := entity.NewThrown(eid, entity.ThrownEnderPearl, x, y, z, vx, vy, vz,
		c.player.EntityID, s.entitySeed(eid))
	t.RestoreLeftOwner(nbt.BoolField(compound, "LeftOwner"))
	it := &thrownEntity{
		throwable: t,
		w:         w,
		uuid:      identity,
		stack:     protocol.ItemStack{ItemID: pearlItem, Count: 1},
		firstPass: true,
		ownerUUID: c.player.UUID,
	}
	applyThrownRest(it, compound)
	return it
}

func storedPearlTags(root nbt.Compound) []nbt.Compound {
	list, ok := nbt.Get[nbt.List](root, "ender_pearls")
	if !ok {
		return nil
	}
	var pearls []nbt.Compound
	for _, item := range list.Items {
		if compound, ok := item.(nbt.Compound); ok {
			saved := maps.Clone(compound)
			pearls = append(pearls, saved)
		}
	}
	return pearls
}
