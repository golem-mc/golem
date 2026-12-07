package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func damageCauseOf(origin command.DamageOrigin, damageType registry.DamageType) *damageCause {
	direct, causing := origin.Direct, origin.Cause
	if causing == nil {
		causing = direct
	}
	if origin.At == nil && causing == nil {
		return nil
	}
	cause := &damageCause{posOnly: causing == nil, eventPos: origin.At != nil}
	if causing != nil {
		cause.entityID = causing.EntityID()
		cause.sourceUUID = causing.UUID()
		if holder, ok := causing.(command.AttributeTarget); !ok || !holder.HasAttributes() {
			cause.nonLiving = true
		}
		cause.directID = direct.EntityID() + 1
		cause.directUUID = direct.UUID()
		cause.killer = &rules.Killer{Name: causing.DisplayName()}
		if p, ok := causing.(command.Target); ok {
			cause.player, cause.creative = true, p.GameModeNumber() == protocol.GameModeCreative
		}
		if held, ok := causing.ItemIn(command.ItemSlotMainHand); ok {
			cause.killer.Weapon = held
		}
	}
	if direct != nil {
		cause.weapon, _ = direct.ItemIn(command.ItemSlotMainHand)
		holder, living := direct.(command.AttributeTarget)
		kind, _ := registry.EntityTypeByName(direct.EntityType())
		cause.shove = living && holder.HasAttributes() && shovesOnBlock(kind) &&
			!damageType.InTag(registry.DamageTypeTagIDIsProjectile)
		if living && !damageType.InTag(registry.DamageTypeTagIDIsProjectile) {
			cause.disableSeconds = livingDisableSeconds(kind, cause.weapon)
		}
	}
	at := origin.At
	if at == nil && direct != nil {
		p := direct.Position()
		at = &p
	}
	if at != nil {
		cause.x, cause.y, cause.z = at.X, at.Y, at.Z
	}
	return cause
}

func (c *client) Damage(amount float32, damageType registry.DamageType, origin command.DamageOrigin) bool {
	scaled := float64(amount)
	causing := origin.Cause
	if causing == nil {
		causing = origin.Direct
	}
	livingNonPlayer := false
	if causing != nil {
		_, isPlayer := causing.(command.Target)
		holder, living := causing.(command.AttributeTarget)
		livingNonPlayer = !isPlayer && living && holder.HasAttributes()
	}
	if rules.DamageScales(damageType, livingNonPlayer) {
		scaled = rules.ScaledWithDifficulty(scaled, c.theWorld().Difficulty())
	}
	if scaled == 0 {
		return false
	}
	cause := damageCauseOf(origin, damageType)
	landed, softened := c.hurt(scaled, damageType, cause)
	if landed && !softened && !damageType.InTag(registry.DamageTypeTagIDNoKnockback) {
		from := c.player.Position()
		if cause != nil {
			from.X, from.Z = cause.x, cause.z
		}
		c.knockbackFromPoint(c.theWorld(), from.X, from.Y, from.Z, syncVelocityNow)
	}
	return landed
}

func (e *entitySnapshot) Damage(amount float32, damageType registry.DamageType, origin command.DamageOrigin) bool {
	cause := damageCauseOf(origin, damageType)
	var directID int32
	if cause != nil {
		directID = cause.directID
	}
	if ref, ok := e.ref.(*mannequinEntity); ok {
		creative := false
		if cause != nil {
			creative = cause.creative
		}
		from := e.Position()
		if cause != nil {
			from.X, from.Z = cause.x, cause.z
		}
		fx, landed := e.srv.hurtMannequinFx(ref, float64(amount), damageType, causeEntityID(cause), directID, damageEventPos(cause), creative,
			&mannequinKnockback{x: from.X, z: from.Z})
		if landed {
			blow := e.srv.blowOf(fx.w, damageType, cause, float64(amount), fx.taken, false)
			e.srv.commandHurtAdvancements(cause, e.srv.mannequinVictim(ref, fx, blow.Attacker, blow.Direct, blow.Indirect))
		}
		return landed
	}
	ref, ok := e.ref.(*mobEntity)
	if !ok {
		return e.damageNonliving(amount, damageType, origin, cause)
	}
	var hitFrom *entity.HitSource
	causing := origin.Cause
	if causing == nil {
		causing = origin.Direct
	}
	// Read player position before taking mobsMu to preserve lock order.
	if p, ok := causing.(*client); ok {
		pos := p.player.Position()
		hs := entity.PlayerHitSource(p.sized(entity.Player{
			X: pos.X, Y: pos.Y, Z: pos.Z,
			Yaw: float64(pos.Yaw), Pitch: float64(pos.Pitch),
		}))
		hitFrom = &hs
	}
	resolveHit := func() *entity.HitSource {
		if hitFrom != nil {
			return hitFrom
		}
		snap, ok := causing.(*entitySnapshot)
		if !ok {
			return nil
		}
		if mob, ok := snap.ref.(*mobEntity); ok {
			hs := mob.mob.HitSource()
			return &hs
		}
		pos := snap.pos
		eye := pos.Y + float64(float32(snap.box[4]-snap.box[1])*0.85)
		return &entity.HitSource{
			X: pos.X, Y: pos.Y, Z: pos.Z, Eye: eye,
			Yaw: float64(pos.Yaw), Pitch: float64(pos.Pitch),
		}
	}
	landed, taken := e.srv.hurtMobTypedTaken(ref.w, ref.mob, float64(amount), damageType, cause, directID, "", false, resolveHit)
	if landed {
		blow := e.srv.blowOf(ref.w, damageType, cause, float64(amount), taken, false)
		e.srv.commandHurtAdvancements(cause, advancement.Entity{Loot: e.srv.lazyMobLoot(ref.w, ref.mob.ID), Blow: &blow})
	}
	return landed
}

func (s *Server) commandHurtAdvancements(cause *damageCause, victim advancement.Entity) {
	if cause == nil || !cause.player {
		return
	}
	if k := s.entityClient(cause.entityID); k != nil {
		k.hurtEntityAdvancements(victim)
	}
}

func (c damageCause) mobHurtSource() entity.HurtSource {
	return entity.HurtSource{ID: c.entityID, UUID: c.sourceUUID, Living: c.entityID != 0 && !c.nonLiving,
		Player: c.player, Creative: c.creative}
}

// hitFrom, if set, runs under the mob lock.
func (s *Server) hurtMobTyped(w *world.World, m *entity.Mob, amount float64, damageType registry.DamageType, cause *damageCause,
	direct int32, directType string, spareInvulnerable bool, hitFrom func() *entity.HitSource) bool {
	landed, _ := s.hurtMobTypedTaken(w, m, amount, damageType, cause, direct, directType, spareInvulnerable, hitFrom)
	return landed
}

func (s *Server) hurtMobTypedTaken(w *world.World, m *entity.Mob, amount float64, damageType registry.DamageType, cause *damageCause,
	direct int32, directType string, spareInvulnerable bool, hitFrom func() *entity.HitSource) (bool, float64) {
	s.mobsMu.Lock()
	ent := s.herdOf(w).book[m]
	if ent == nil || m.Dead || spareInvulnerable && m.Invulnerable {
		s.mobsMu.Unlock()
		return false, 0
	}
	healthBefore := m.Health
	var hs *entity.HitSource
	if hitFrom != nil {
		hs = hitFrom()
	}
	src := damageCause{x: m.X, z: m.Z}
	if cause != nil {
		src = *cause
	}
	s.pendingExploder = src.exploder
	hurt := m.HurtByCommand(amount, damageType, src.mobHurtSource(), src.directUUID, src.x, src.z, hs)
	s.pendingExploder = nil // under mobsMu, which guards it
	var statuses sendList
	ent.collectHurtStatus(&statuses, hurt.Status)
	var health []byte
	var sends []mobSend
	if hurt.BodyHurt {
		if directType != "" {
			m.BlowDirect = directType
		}
		health = ent.syncHealth()
		if !hurt.Softened {
			sends = mobHurtToldBy(w, m, damageType, causeEntityID(cause), direct, damageEventPos(cause))
		}
	}
	taken := healthBefore - m.Health
	protection := s.takeMobProtection()
	s.mobsMu.Unlock()
	statuses.send()
	if hurt.BodyHurt {
		s.broadcastWorld(w, protocol.IDPlayEntityMetadata, health)
		s.sendMobSends(sends)
	}
	protection.tell()
	if !hurt.Accepted {
		return false, 0
	}
	return true, taken
}
