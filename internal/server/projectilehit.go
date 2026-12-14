package server

import (
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type projectileBlockHit struct {
	w     *world.World
	block entity.BlockHit
	fire  bool

	entityType int32
	ownerMob   bool
	ownerID    int32
	ownerName  string
	ownerUUID  uuid.UUID
	ownerMode  int32

	pickupStack protocol.ItemStack
}

func isProjectileHitBlock(state uint16) bool {
	return rules.ProjectileBlockKindOf(state) != rules.ProjectileBlockNone
}

func (s *Server) hitProjectileBlocks(hits []projectileBlockHit) {
	for _, hit := range hits {
		b := hit.block
		state := hit.w.BlockAt(b.X, b.Y, b.Z)
		kind := rules.ProjectileBlockKindOf(state)
		if kind.NeedsFire() && !hit.fire {
			continue
		}
		switch kind {
		case rules.ProjectileBlockTNT:
			if !hit.w.TNTExplodes() || !s.mayProjectileInteract(hit) {
				continue
			}
			if hit.ownerMode == protocol.GameModeAdventure && !rules.CanBreakInAdventureMode(hit.pickupStack, adventureTarget(hit.w, b.X, b.Y, b.Z, state)) {
				continue
			}
			if s.primeTNTFrom(hit.w, world.TNTPrime{X: b.X, Y: b.Y, Z: b.Z},
				hit.ownerID, hit.ownerName, hit.ownerUUID) {
				s.setBlockAndTell(hit.w, b.X, b.Y, b.Z, airBlockState)
			}
		case rules.ProjectileBlockCampfire, rules.ProjectileBlockCandle:
			if kind == rules.ProjectileBlockCampfire && !s.mayProjectileInteract(hit) {
				continue
			}
			if lit, ok := rules.FlintLight(state); ok {
				s.setBlockAndTell(hit.w, b.X, b.Y, b.Z, lit)
			}
		case rules.ProjectileBlockBell:
			if rules.BellHit(state, b.Face, float32(b.HitY-float64(b.Y))) {
				if s.ringBell(hit.w, b.X, b.Y, b.Z, uint8(b.Face), rules.GameEventContext{Player: hit.ownerUUID, ProjectileOwner: hit.ownerUUID}, nil) {
					if owner := s.entityClient(hit.ownerID); owner != nil {
						owner.awardStat(player.Custom(registry.CustomStatBellRing), 1)
					}
				}
			}
		case rules.ProjectileBlockBreaks:
			if !s.projectileMayBreak(hit) {
				continue
			}
			if cracked, ok := rules.CrackedPot(state); ok {
				hit.w.SetBlock(b.X, b.Y, b.Z, cracked)
				state = cracked
			}
			s.breakByProjectile(hit, state, registry.EntityTypes[hit.entityType])
		case rules.ProjectileBlockAmethyst:
			s.tellEffect(hit.w, world.Effect{
				SoundID: registry.SoundBlockAmethystBlockChime,
				X:       b.X, Y: b.Y, Z: b.Z,
				Volume: 1, Pitch: rules.AmethystChimePitch(rand.Float32()),
			})
		case rules.ProjectileBlockDripleaf:
			changes, effects := s.physicsFor(hit.w).DripleafProjectiled(b.X, b.Y, b.Z)
			for _, e := range effects {
				s.tellEffect(hit.w, e)
			}
			s.tellBlockChanges(hit.w, changes)
		case rules.ProjectileBlockSpeleothem:
			if hit.entityType == protocol.EntityTypeTrident &&
				b.Speed > rules.TridentBreaksSpeleothemSpeed && s.projectileMayBreak(hit) {
				s.breakByProjectile(hit, state, "")
			}
		}
	}
}

func (s *Server) projectileMayBreak(hit projectileBlockHit) bool {
	return s.mayProjectileInteract(hit) &&
		rules.ProjectileMayBreak(hit.entityType, hit.w.BoolRule(world.RuleProjectilesCanBreakBlocks))
}

func (s *Server) breakByProjectile(hit projectileBlockHit, state uint16, entityType string) {
	b := hit.block
	if s.destroyBlockContentsBy(hit.w, b.X, b.Y, b.Z, state, entityType) {
		s.setBlockAndTell(hit.w, b.X, b.Y, b.Z, world.RemovalLeaves(state))
		s.blockDestroyed(hit.w, b.X, b.Y, b.Z, state)
	}
}

func (s *Server) mayProjectileInteract(hit projectileBlockHit) bool {
	if hit.ownerMob {
		return hit.w.BoolRule(world.RuleMobGriefing)
	}
	if hit.ownerUUID == uuid.Nil {
		return true
	}
	return !s.spawnProtected(hit.w, hit.ownerUUID, hit.block.X, hit.block.Z)
}

type projectileSplash struct {
	w             *world.World
	x, y, z       float64
	volume, pitch float32
	silent        bool
	owner         uuid.UUID
}

func (s *Server) splashProjectile(sp projectileSplash) {
	if !sp.silent {
		s.broadcastSoundID(sp.w, registry.SoundEntityGenericSplash, protocol.SoundCategoryNeutral,
			sp.x, sp.y, sp.z, sp.volume, sp.pitch)
	}
	s.gameEvent(sp.w, rules.GameEventSplash, sp.x, sp.y, sp.z,
		rules.GameEventContext{Player: sp.owner, ProjectileOwner: sp.owner})
}

type burnSpot struct {
	w       *world.World
	x, y, z float64
}

func (s *Server) burnVehicle(b burnSpot) {
	s.broadcastSoundID(b.w, registry.SoundEntityGenericBurn, protocol.SoundCategoryNeutral, b.x, b.y, b.z, 0.4, s.burnPitch())
}

func (s *Server) fizzleVehicle(b burnSpot) {
	s.broadcastSoundPacketExcept(b.w, nil, s.extinguishSound(protocol.SoundCategoryNeutral, b.x, b.y, b.z))
}
