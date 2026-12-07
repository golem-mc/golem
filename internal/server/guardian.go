package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type elderCurse struct {
	w       *world.World
	x, y, z float64
	silent  bool
}

func (s *Server) guardianBeam(strike mobStrike, victim *client) {
	scaled := rules.ScaledWithDifficulty(strike.beam, strike.w.Difficulty())
	landed, softened := victim.hurt(scaled, rules.DamageTypeIndirectMagic, &damageCause{
		entityID: strike.mob.ID,
		x:        strike.x, y: strike.y, z: strike.z,
		killer: strike.killer, weapon: strike.mob.MainHand,
	})
	if landed && !softened {
		victim.knockbackFromPoint(strike.w, strike.x, strike.y, strike.z, syncVelocityAfterTravel)
	}
}

func (s *Server) guardianBeamOnMob(strike mobStrike) {
	s.mobsMu.Lock()
	var victim *entity.Mob
	for _, m := range s.herdOf(strike.w).herd {
		if m.ID == strike.victimID {
			victim = m
			break
		}
	}
	s.mobsMu.Unlock()
	if victim != nil {
		s.hurtMobBy(strike.w, victim, strike.mob, strike.beam, rules.DamageTypeIndirectMagic)
	}
}

func (s *Server) guardianThornsOnMob(w *world.World, attacker, guardian *entity.Mob) {
	s.hurtMobBy(w, attacker, guardian, entity.GuardianThornsDamage(), rules.DamageTypeThorns)
}

func (s *Server) hurtMobBy(w *world.World, m, source *entity.Mob, amount float64, damageType registry.DamageType) {
	s.hurtMobByThen(w, m, source, amount, damageType, nil)
}

func (s *Server) hurtMobByThen(w *world.World, m, source *entity.Mob, amount float64, damageType registry.DamageType, after func()) {
	s.hurtMobVia(w, m, source, nil, amount, damageType, after)
}

type directBody struct {
	id       int32
	identity uuid.UUID
	x, z     float64
	removed  *removedBody // handle for listeners when the body is already gone
}

func (s *Server) hurtMobVia(w *world.World, m, source *entity.Mob, direct *directBody, amount float64, damageType registry.DamageType, after func()) {
	s.mobsMu.Lock()
	ent := s.herdOf(w).book[m]
	if ent == nil || m.Dead {
		s.mobsMu.Unlock()
		return
	}
	var landed bool
	if direct != nil {
		s.pendingExploder = direct.removed
		landed = m.HurtByMobWith(amount, damageType, source, 0, direct.identity, &[2]float64{direct.x, direct.z}).Accepted
		s.pendingExploder = nil // under mobsMu, which guards it
	} else {
		landed = m.HurtByMobWith(amount, damageType, source, 0, uuid.Nil, nil).Accepted
	}
	var health []byte
	var sends []mobSend
	if landed {
		if after != nil {
			after()
		}
		health = ent.syncHealth()
		cause := causeEntityID(&damageCause{entityID: source.ID})
		directID := cause
		if direct != nil {
			directID = direct.id + 1
		}
		sends = mobHurtToldBy(w, m, damageType, cause, directID, nil)
		sends = append(sends, mobSend{w: w, id: protocol.IDPlaySetEntityMotion,
			data: entityVelocityPayload(m.ID, m.VX, m.VY, m.VZ)})
	}
	defer s.takeMobProtection().tell()
	s.mobsMu.Unlock()
	if !landed {
		return
	}
	s.broadcastWorld(w, protocol.IDPlayEntityMetadata, health)
	s.sendMobSends(sends)
}

type guardianPrick struct {
	id      int32
	x, y, z float64
	killer  *rules.Killer
}

func (s *Server) guardianThorns(c *client, id int32, x, y, z float64, killer *rules.Killer) {
	scaled := rules.ScaledWithDifficulty(entity.GuardianThornsDamage(), c.theWorld().Difficulty())
	landed, softened := c.hurt(scaled, rules.DamageTypeThorns, &damageCause{
		entityID: id, x: x, y: y, z: z, killer: killer, shove: true,
	})
	if landed && !softened {
		c.knockbackFromPoint(c.theWorld(), x, y, z, syncVelocityNow)
		at := c.player.Position()
		s.broadcastNear(c.theWorld(), at.X, at.Y, at.Z, soundRange(1), protocol.IDPlaySoundEffect,
			soundEffectIDAt(thornsHitSound, protocol.SoundCategoryPlayer, at.X, at.Y, at.Z, 1, 1))
	}
}

func (s *Server) elderGuardianCurse(curse elderCurse, clients []*client) {
	const fatigue = registry.MobEffectMiningFatigue
	for _, c := range clients {
		if c.theWorld() != curse.w {
			continue
		}
		var have *effect.Instance
		for _, in := range c.player.Effects() {
			if in.ID == fatigue {
				have = &in
				break
			}
		}
		at := c.player.Position()
		if !rules.ElderCurseApplies(c.player.GameMode(), entity.Dist2(curse.x, curse.y, curse.z, at.X, at.Y, at.Z),
			entity.ElderCurseRadius, have, entity.ElderCurseAmp, entity.ElderCurseDisplay) {
			continue
		}
		c.AddEffect(blowEffect(registry.MobEffectMiningFatigue, entity.ElderCurseDuration, entity.ElderCurseAmp))
		value := float32(1)
		if curse.silent {
			value = 0
		}
		c.send(protocol.IDPlayGameEvent, gameEventPayload(protocol.GameEventGuardianElderEffect, value))
	}
}
