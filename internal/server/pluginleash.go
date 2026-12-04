package server

import (
	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/plugin"
)

// Call with the mob, boat and knot locks released.
func (c *client) leashAllowed(entityID, holderID uuid.UUID, unleash bool) bool {
	if !c.pluginListening(pluginruntime.PlayerLeashEntity) {
		return true
	}
	var holder plugin.Entity = c.pluginSelf()
	if holderID != c.player.UUID {
		holder = pluginEntity{id: holderID}
	}
	e := &plugin.PlayerLeashEntityEvent{Player: c.pluginSelf(), Entity: pluginEntity{id: entityID}, Holder: holder, Unleash: unleash}
	return c.pluginFire(e, false) && !e.Cancelled()
}

func (s *Server) listeningKnockback() bool {
	return s.plugins != nil && s.plugins.Has(pluginruntime.EntityKnockback)
}

// Call with all body locks released.
func (s *Server) knockbackEvent(victim plugin.Entity, pusher uuid.UUID, kx, ky, kz float64) (x, y, z float64, ok bool) {
	var by plugin.Entity
	if pusher != uuid.Nil {
		by = pluginEntity{host: s.pluginAdapter, id: pusher}
	}
	return s.knockbackEventBy(victim, by, kx, ky, kz)
}

func (s *Server) knockbackEventBy(victim, pusher plugin.Entity, kx, ky, kz float64) (x, y, z float64, ok bool) {
	if !s.listeningKnockback() {
		return kx, ky, kz, true
	}
	e := &plugin.EntityKnockbackEvent{Entity: victim, Knockback: plugin.Vec3{X: kx, Y: ky, Z: kz}, Pusher: pusher}
	s.firePluginEvent(e)
	return e.Knockback.X, e.Knockback.Y, e.Knockback.Z, !e.Cancelled()
}

type mobKnockback struct {
	ent                 *mobEntity
	pusher              plugin.Entity
	oldVX, oldVY, oldVZ float64
	dx, dy, dz          float64
}

// The caller holds mobsMu.
func (s *Server) holdMobKnockback(ent *mobEntity, pusher uuid.UUID, oldVX, oldVY, oldVZ float64, oldImpulse bool) *mobKnockback {
	var by plugin.Entity
	if pusher != uuid.Nil {
		by = pluginEntity{host: s.pluginAdapter, id: pusher}
	}
	return s.holdMobKnockbackBy(ent, by, oldVX, oldVY, oldVZ, oldImpulse)
}

func (s *Server) holdMobKnockbackBy(ent *mobEntity, pusher plugin.Entity, oldVX, oldVY, oldVZ float64, oldImpulse bool) *mobKnockback {
	if !s.listeningKnockback() || ent == nil {
		return nil
	}
	m := ent.mob
	dx, dy, dz := m.VX-oldVX, m.VY-oldVY, m.VZ-oldVZ
	if dx == 0 && dy == 0 && dz == 0 {
		return nil
	}
	m.VX, m.VY, m.VZ = oldVX, oldVY, oldVZ
	m.Impulse = oldImpulse
	return &mobKnockback{ent: ent, pusher: pusher, oldVX: oldVX, oldVY: oldVY, oldVZ: oldVZ, dx: dx, dy: dy, dz: dz}
}

// Call with all body locks released.
func (s *Server) applyMobKnockback(kb *mobKnockback) (vx, vy, vz float64) {
	kx, ky, kz, ok := s.knockbackEventBy(pluginEntity{id: kb.ent.uuid}, kb.pusher, kb.dx, kb.dy, kb.dz)
	if !ok {
		return kb.oldVX, kb.oldVY, kb.oldVZ
	}
	s.mobsMu.Lock()
	m := kb.ent.mob
	m.VX += kx
	m.VY += ky
	m.VZ += kz
	m.Impulse = true
	vx, vy, vz = m.VX, m.VY, m.VZ
	s.mobsMu.Unlock()
	return vx, vy, vz
}
