package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type bodyLanding struct {
	w         *world.World
	x, y, z   float64
	halfWidth float64

	dampens bool
	stand   bool
	silent  bool
	fall    float64
}

const standSafeFall = 3

func (s *Server) runBodyLandings(landings []bodyLanding) {
	for _, l := range landings {
		sx, sy, sz := rules.StandingBlockFall(l.w, l.x, l.y, l.z, l.halfWidth, l.fall)
		affected := l.w.BlockAt(sx, sy, sz)
		if l.stand {
			s.mobTrampledTurtleEgg(mobTrample{w: l.w, x: l.x, y: l.y, z: l.z, fall: l.fall, plain: true})
			if count := rules.LandingParticleCount(l.fall, standSafeFall); count > 0 {
				ox, _, oz, state := rules.OnPosCellFall(l.w, l.x, l.y, l.z, l.halfWidth, l.fall)
				if registry.BlockOf(state) != registry.BlockAir {
					x, z := rules.LandingParticleXZ(l.x, l.z, ox, oz)
					s.sendBlockParticles(l.w, protocol.ParticleBlock, state, x, l.y, z, 0, 0, 0, 0.15, count)
				}
			}
		}
		if l.stand && !l.silent {
			eff := rules.FallOn(affected)
			if eff.Powder {
				if _, ok := rules.PowderFallSound(l.fall, rules.FallGeneric); ok {
					s.broadcastSoundID(l.w, registry.SoundEntityArmorStandFall, protocol.SoundCategoryNeutral, l.x, l.y, l.z, 1, 1)
				}
			} else if rules.FallDamage(l.fall*eff.Scale+eff.Offset, standSafeFall, eff.Modifier) > 0 {
				s.broadcastSoundID(l.w, registry.SoundEntityArmorStandFall, protocol.SoundCategoryNeutral, l.x, l.y, l.z, 1, 1)
				if fall, volume, pitch, ok := blockFallSound(l.w, l.x, l.y, l.z); ok {
					s.broadcastSoundID(l.w, fall, protocol.SoundCategoryNeutral, l.x, l.y, l.z, volume, pitch)
				}
			}
		}
		s.gameEvent(l.w, rules.GameEventHitGround, l.x, l.y, l.z,
			rules.GameEventContext{Dampens: l.dampens, Affected: affected})
	}
}
