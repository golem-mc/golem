package server

import (
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/plugin"
	"github.com/google/uuid"
)

// Listeners can resolve the projectile before its publication to watchers.
func launchBody[B any, S any](s *Server, k *trackedKind[B, S], it B, after func()) bool {
	if !s.launchObserved() {
		k.register(s, it)
		after()
		return true
	}
	k.hold(s, it)
	id := k.uuid(it)
	if !s.projectileLaunched(id) || !k.stillHeld(s, it) || !s.bodySpawnAllowed(id, plugin.SpawnDefault) || !k.publish(s, it) {
		k.discard(s, it)
		return false
	}
	after()
	return true
}

func (s *Server) launchObserved() bool {
	r := s.plugins
	return r != nil && (r.Has(pluginruntime.ProjectileLaunch) || r.Has(pluginruntime.EntitySpawn))
}

func (s *Server) launchArrow(it *arrowEntity) bool {
	arrowFirstTick(it)
	return launchBody(s, &arrowTracker, it, func() {})
}

func (s *Server) launchThrown(it *thrownEntity) bool {
	s.resolveBulletTarget(it)
	return launchBody(s, &thrownTracker, it, func() { s.thrownRegistered(it) })
}

func (s *Server) launchFirework(it *fireworkEntity) bool {
	return launchBody(s, &fireworkTracker, it, func() {})
}

func (s *Server) projectileLaunched(id uuid.UUID) bool {
	r := s.plugins
	if r == nil || !r.Has(pluginruntime.ProjectileLaunch) {
		return true
	}
	e := &plugin.ProjectileLaunchEvent{Projectile: pendingProjectile{id: id}}
	s.firePluginEvent(e)
	return !e.Cancelled()
}
