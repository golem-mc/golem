package server

import (
	"slices"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
)

func transformReason(from, into entity.MobType) plugin.TransformReason {
	switch {
	case into == entity.TypeDrowned || (from == entity.TypeHusk && into == entity.TypeZombie):
		return plugin.TransformDrowned
	case into == entity.TypeStray:
		return plugin.TransformFrozen
	case from == entity.TypeZombieVillager && into == entity.TypeVillager:
		return plugin.TransformCured
	case into == entity.TypeZombieVillager:
		return plugin.TransformInfection
	case into == entity.TypeZombifiedPiglin || into == entity.TypeZoglin:
		return plugin.TransformPiglinZombified
	case into == entity.TypeFrog:
		return plugin.TransformMetamorphosis
	}
	return plugin.TransformOther
}

func (s *Server) transformListened() bool {
	return s.plugins != nil && s.plugins.Has(pluginruntime.EntityTransform)
}

func transformEvent(ent *mobEntity, reason plugin.TransformReason) *plugin.EntityTransformEvent {
	return &plugin.EntityTransformEvent{Entity: pluginMobHandle(ent.uuid), Reason: reason}
}

// Call with all server locks released.
func (s *Server) mobMayChange(w *world.World, m *entity.Mob, x, y, z int32, to uint16) bool {
	if m == nil || s.plugins == nil || !s.plugins.Has(pluginruntime.EntityChangeBlock) {
		return true
	}
	ent := s.mobEntityOf(m)
	if ent == nil {
		return true
	}
	e := &plugin.EntityChangeBlockEvent{
		Entity:   pluginMobHandle(ent.uuid),
		Block:    plugin.Block{World: pluginWorld{srv: s, dim: s.dimensionOfWorld(w), host: s.pluginAdapter}, Pos: plugin.BlockPos{X: int(x), Y: int(y), Z: int(z)}},
		NewState: plugin.BlockState(to),
	}
	s.firePluginEvent(e)
	return !e.Cancelled()
}

func (s *Server) askTransform(m *entity.Mob, into entity.MobType) bool {
	if !s.transformListened() {
		return true
	}
	ent := s.mobEntityOf(m)
	if ent == nil {
		return true
	}
	e := transformEvent(ent, transformReason(m.Type, into))
	s.askUnlocked(func() { s.plugins.Fire(e) })
	return !e.Cancelled() && !m.Dead
}

func (s *Server) askTransformEnt(ent *mobEntity, into entity.MobType) bool {
	if !s.transformListened() {
		return true
	}
	e := transformEvent(ent, transformReason(ent.mob.Type, into))
	s.askUnlocked(func() { s.plugins.Fire(e) })
	return !e.Cancelled()
}

func (s *Server) transformAllowed(ent *mobEntity, into entity.MobType, reason plugin.TransformReason) bool {
	if !s.transformListened() {
		return true
	}
	e := transformEvent(ent, reason)
	s.firePluginEvent(e)
	return !e.Cancelled()
}

func (s *Server) combustTicks(who plugin.Entity, ticks int, byEntity plugin.Entity, byBlock *plugin.Block) int {
	if s.plugins == nil || !s.plugins.Has(pluginruntime.EntityCombust) {
		return ticks
	}
	e := &plugin.EntityCombustEvent{Entity: who, Duration: ticks, ByEntity: byEntity, ByBlock: byBlock}
	s.firePluginEvent(e)
	if e.Cancelled() {
		return 0
	}
	return max(e.Duration, 0)
}

func (s *Server) combustEvent(who plugin.Entity, w *world.World, ticks int, src entity.CombustSource) *plugin.EntityCombustEvent {
	e := &plugin.EntityCombustEvent{Entity: who, Duration: ticks}
	if src.HasBlock {
		b := plugin.Block{
			World: pluginWorld{srv: s, dim: s.dimensionOfWorld(w), host: s.pluginAdapter},
			Pos:   plugin.BlockPos{X: int(src.X), Y: int(src.Y), Z: int(src.Z)},
		}
		e.ByBlock = &b
	}
	if by, ok := src.By.(plugin.Entity); ok {
		e.ByEntity = by
	}
	return e
}

func (s *Server) askCombust(m *entity.Mob, ticks int, src entity.CombustSource) int {
	if s.plugins == nil || !s.plugins.Has(pluginruntime.EntityCombust) {
		return ticks
	}
	ent := s.mobEntityOf(m)
	if ent == nil {
		return ticks
	}
	e := s.combustEvent(pluginMobHandle(ent.uuid), ent.w, ticks, src)
	s.askUnlocked(func() { s.plugins.Fire(e) })
	if e.Cancelled() || m.Dead {
		return 0
	}
	return max(e.Duration, 0)
}

func (s *Server) askMannequinCombust(ent *mannequinEntity, ticks int, src entity.CombustSource) int {
	if s.plugins == nil || !s.plugins.Has(pluginruntime.EntityCombust) {
		return ticks
	}
	e := s.combustEvent(pluginEntity{id: ent.uuid}, ent.w, ticks, src)
	if !s.plugins.OnTick() {
		s.mannequinsMu.Unlock()
		defer s.mannequinsMu.Lock()
		s.plugins.Call(func() { s.plugins.Fire(e) })
	} else if !slices.Contains(s.tickLocks, &s.mannequinsMu) {
		s.mannequinsMu.Unlock()
		defer s.mannequinsMu.Lock()
		s.askBody(func() { s.plugins.Fire(e) })
	} else {
		s.askBody(func() { s.plugins.Fire(e) })
	}
	if e.Cancelled() || ent.mannequin.Dead {
		return 0
	}
	return max(e.Duration, 0)
}
