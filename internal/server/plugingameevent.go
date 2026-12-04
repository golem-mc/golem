package server

import (
	"strings"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
)

const gameEventRadius = 16

func (s *Server) pluginGameEvent(w *world.World, ev rules.GameEvent, x, y, z float64, ctx rules.GameEventContext) (radius int, ok bool) {
	ns, path, _ := strings.Cut(ev.Name(), ":")
	e := &plugin.GenericGameEvent{
		Event:  plugin.Key{Namespace: ns, Path: path},
		World:  pluginWorld{srv: s, dim: s.dimensionOfWorld(w), host: s.pluginAdapter},
		Pos:    plugin.Vec3{X: x, Y: y, Z: z},
		Radius: gameEventRadius,
	}
	if c := s.clientByUUID(ctx.Player); c != nil {
		e.Entity = pluginPlayer{host: s.pluginAdapter, c: c}
	} else if ctx.Mob != uuid.Nil {
		e.Entity = pluginEntity{host: s.pluginAdapter, id: ctx.Mob}
	}
	fire := func() { s.plugins.Fire(e) }
	if s.plugins.OnTick() {
		fire()
	} else if !s.plugins.Call(fire) {
		return gameEventRadius, true
	}
	return e.Radius, !e.Cancelled() && e.Radius > 0
}
