package server

import (
	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type mobBlockBreak struct {
	w       *world.World
	mob     *entity.Mob
	x, y, z int32
	by      entity.MobType
	remove  bool
}

func (s *Server) mobBrokeBlock(b mobBlockBreak) bool {
	old := b.w.BlockAt(b.x, b.y, b.z)
	if b.remove {
		s.setBlockAndTell(b.w, b.x, b.y, b.z, world.RemovalLeaves(old))
		return old != world.RemovalLeaves(old)
	}
	if !entity.MobMayBreak(b.by, old) || !s.mobMayChange(b.w, b.mob, b.x, b.y, b.z, world.RemovalLeaves(old)) {
		return false
	}
	if s.destroyBlockContentsBy(b.w, b.x, b.y, b.z, old, b.by.Name()) {
		s.setBlockAndTell(b.w, b.x, b.y, b.z, world.RemovalLeaves(old))
		s.gameEvent(b.w, rules.GameEventBlockDestroy, float64(b.x)+0.5, float64(b.y)+0.5, float64(b.z)+0.5,
			rules.GameEventContext{Affected: old})
		return true
	}
	return false
}

type mobAct struct {
	w       *world.World
	x, y, z float64
	mob     uuid.UUID
}

func (s *Server) mobActed(a mobAct) {
	s.gameEvent(a.w, rules.GameEventEntityAction, a.x, a.y, a.z, rules.GameEventContext{Mob: a.mob})
}

func (s *Server) ravagerShielded(strike mobStrike, victim *client) {
	if strike.mob.Type != entity.TypeRavager {
		return
	}
	s.mobsMu.Lock()
	stunned, handled := strike.mob.RavagerShielded()
	s.mobsMu.Unlock()
	if !handled {
		return
	}
	at := victim.player.Position()
	dx, dz := at.X-strike.x, at.Z-strike.z
	vx, vy, vz := entity.RavagerThrow(dx, dz)
	if stunned {
		s.broadcastVoiceID(strike.w, strike.mob.Type, strike.mob.Silent, strike.x, strike.y, strike.z,
			registry.SoundEntityRavagerStunned, 1, 1)
		s.broadcastWorld(strike.w, protocol.IDPlayEntityEvent,
			entityEventPayload(strike.mob.ID, protocol.EntityStatusRavagerStun))
		vx, vz = entity.RavagerShove(dx, dz)
		vy = 0
	}
	victim.addVelocity(strike.w, vx, vy, vz)
}

type ravagerRoar struct {
	w                                  *world.World
	id                                 int32
	x, z                               float64
	minX, minY, minZ, maxX, maxY, maxZ float64
}

func (s *Server) ravagerRoared(r ravagerRoar) {
	inside := func(x0, y0, z0, x1, y1, z1 float64) bool {
		return x1 > r.minX && x0 < r.maxX && z1 > r.minZ && z0 < r.maxZ && y1 > r.minY && y0 < r.maxY
	}
	if r.w.BoolRule(world.RuleMobGriefing) {
		s.armorStandsMu.Lock()
		for _, ent := range s.armorStands {
			st := ent.stand
			if ent.w != r.w || st.Dead {
				continue
			}
			if x0, y0, z0, x1, y1, z1 := st.BlastBox(); inside(x0, y0, z0, x1, y1, z1) {
				st.Push(entity.RavagerThrow(st.X-r.x, st.Z-r.z))
			}
		}
		s.armorStandsMu.Unlock()
	}
	var hit []*mannequinEntity
	s.mannequinsMu.Lock()
	for _, ent := range s.mannequins {
		m := ent.mannequin
		if ent.w == r.w && !m.Dying() {
			if x0, y0, z0, x1, y1, z1 := m.BlastBox(); inside(x0, y0, z0, x1, y1, z1) {
				hit = append(hit, ent)
			}
		}
	}
	s.mannequinsMu.Unlock()
	for _, ent := range hit {
		s.hurtMannequin(ent, entity.RavagerRoarDamage, rules.DamageTypeMobAttack, r.id, r.id, nil, false)
		s.mannequinsMu.Lock()
		m := ent.mannequin
		m.Push(entity.RavagerThrow(m.X-r.x, m.Z-r.z))
		s.mannequinsMu.Unlock()
	}
}
