package server

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func (s *Server) dragonEffect(shot ghastShot) {
	switch shot.kind {
	case entity.MobDragonShot:
		if !shot.silent {
			s.broadcastLevelEvent(shot.w, 1017, shot.bx, shot.by, shot.bz, 0)
		}
		s.spawnFireball(entity.ThrownDragonFireball, shot.w, shot.x, shot.y, shot.z, shot.dx, shot.dy, shot.dz, shot.shooter, shot.uuid, 0, shot.seed)
	case entity.MobDragonFlame:
		s.spawnDragonCloud(shot.w, shot.x, shot.y, shot.z, shot.uuid, true)
	case entity.MobDragonFlameEnded:
		s.arrowsMu.Lock()
		var clouds []*cloudEntity
		for _, it := range s.clouds {
			if it.w == shot.w && it.ownerUUID == shot.uuid && it.flame {
				clouds = append(clouds, it)
			}
		}
		s.arrowsMu.Unlock()
		for _, it := range clouds {
			cloudTracker.kill(s, it)
		}
	}
}

func (s *Server) spawnDragonCloud(w *world.World, x, y, z float64, owner uuid.UUID, flame bool) {
	s.mobsMu.Lock()
	ownerMob := s.dimensionOfWorld(w).mobs.byUUID[owner]
	ownerDragon := ownerMob != nil && ownerMob.Type == entity.TypeEnderDragon
	s.mobsMu.Unlock()
	amp, duration, radius, growth := 0, 200, float32(5), float32(0)
	if !flame {
		amp, duration, radius, growth = 1, 600, 3, 4.0/600
	}
	in := effect.New(registry.MobEffectInstantDamage, 1, int32(amp), false, true, true)
	in = rules.LingeringInstance(in, 0.25)
	cloud := entity.NewCloud(s.nextEntity(), x, y, z, []effect.Instance{in})
	cloud.WaitTime, cloud.Duration, cloud.RadiusOnUse = 20, duration, 0
	cloud.Restore(0, radius, growth)
	cloudTracker.register(s, &cloudEntity{cloud: cloud, w: w, uuid: uuid.New(), ownerUUID: owner, ownerDragon: ownerDragon, flame: flame, fresh: true,
		durationScale: 0.25, contents: protocol.PotionContents{Potion: protocol.NoPotion, CustomEffects: []protocol.PotionEffectSpec{{ID: in.ID, Duration: 1, Amplifier: int32(amp), ShowParticles: true, ShowIcon: true}}},
		customParticle: nbt.Compound{"type": nbt.String("minecraft:dragon_breath"), "power": nbt.Float(1)}})
}

func (it *cloudEntity) dragonParticle() bool {
	particle, ok := nbt.CompoundView(it.customParticle)
	return ok && particle["type"] == nbt.String("minecraft:dragon_breath")
}

type dragonSweep struct {
	w      *world.World
	id     int32
	team   string
	box    [6]float64
	x, z   float64
	damage float64
	wing   bool
}

func (s *Server) dragonSwept(sw dragonSweep) {
	inside := func(x0, y0, z0, x1, y1, z1 float64) bool {
		return x1 > sw.box[0] && x0 < sw.box[3] && y1 > sw.box[1] && y0 < sw.box[4] && z1 > sw.box[2] && z0 < sw.box[5]
	}
	if sw.wing {
		s.armorStandsMu.Lock()
		for _, ent := range s.armorStands {
			st := ent.stand
			if ent.w != sw.w || st.Dead {
				continue
			}
			if x0, y0, z0, x1, y1, z1 := st.BlastBox(); inside(x0, y0, z0, x1, y1, z1) {
				dx, dz := st.X-sw.x, st.Z-sw.z
				dd := math.Max(dx*dx+dz*dz, 0.1)
				st.Push(dx/dd*4, 0.2, dz/dd*4)
			}
		}
		s.armorStandsMu.Unlock()
	}
	for _, ent := range s.mannequinsWhere(sw.w, func(m *entity.Mannequin) bool {
		x0, y0, z0, x1, y1, z1 := m.BlastBox()
		return inside(x0, y0, z0, x1, y1, z1)
	}) {
		team, _ := s.scoreboard.PlayerTeam(ent.uuid.String())
		allowed := true
		if t, ok := s.scoreboard.Team(team); ok && team == sw.team {
			allowed = t.FriendlyFire
		}
		if sw.wing {
			s.mannequinsMu.Lock()
			m := ent.mannequin
			dx, dz := m.X-sw.x, m.Z-sw.z
			dd := math.Max(dx*dx+dz*dz, 0.1)
			m.Push(dx/dd*4, 0.2, dz/dd*4)
			s.mannequinsMu.Unlock()
		}
		if allowed && sw.damage > 0 {
			s.hurtMannequin(ent, sw.damage, rules.DamageTypeMobAttack, sw.id, sw.id, nil, false)
		}
	}
}
