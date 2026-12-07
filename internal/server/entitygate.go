package server

import (
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
)

type entityGate struct {
	centres map[*world.World][]world.ChunkPos
	reach   int32
}

// Read player locations before taking any entity kind lock.
func (s *Server) newEntityGate() entityGate {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	return s.newEntityGateOf(clients)
}

func (s *Server) newEntityGateOf(clients []*client) entityGate {
	g := entityGate{reach: s.simulationDistance.Load()}
	for _, c := range clients {
		if c.player == nil || !c.simulates() {
			continue
		}
		if g.centres == nil {
			g.centres = make(map[*world.World][]world.ChunkPos, len(s.allDims()))
		}
		w := c.theWorld()
		g.centres[w] = append(g.centres[w], playerChunk(c.player.Position()))
	}
	return g
}

func playerChunk(pos player.Position) world.ChunkPos {
	return world.ChunkPos{X: world.ChunkOf(pos.X), Z: world.ChunkOf(pos.Z)}
}

func (g entityGate) ticks(w *world.World, x, z float64) bool {
	return entityTicksIn(w, g.centres[w], g.reach, world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)})
}

// ticksNear reports whether an entity ticks in the 3x3 chunks around (x, z). Callers
// pass the world's tickets-or-forced answer, computed once per tick.
func (g entityGate) ticksNear(w *world.World, held bool, x, z float64) bool {
	pos := world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}
	if chunkRandomTicks(g.centres[w], g.reach+1, pos) {
		return true
	}
	if !held {
		return false
	}
	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			if entityTicksIn(w, nil, 0, world.ChunkPos{X: pos.X + dx, Z: pos.Z + dz}) {
				return true
			}
		}
	}
	return false
}

func (g entityGate) ticksLoaded(w *world.World, x, z float64) bool {
	pos := world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}
	return w.ChunkLoaded(pos) && entityTicksIn(w, g.centres[w], g.reach, pos)
}

func entityTicksIn(w *world.World, centres []world.ChunkPos, reach int32, pos world.ChunkPos) bool {
	if chunkRandomTicks(centres, reach, pos) {
		return true
	}
	return w.ChunkForced(pos) || (w.AnyEntityTicketed() && w.ChunkTicketEntityTicking(pos))
}

func (g entityGate) blockFilter(dim *dimension) func(world.ChunkPos) bool {
	w, forced, centres := dim.w, dim.forcedMembers(), g.centres[dim.w]
	return func(pos world.ChunkPos) bool { return blockTicksIn(w, forced, centres, g.reach, pos) }
}

func blockTicksIn(w *world.World, forced map[world.ChunkPos]struct{}, centres []world.ChunkPos, reach int32, pos world.ChunkPos) bool {
	if chunkRandomTicks(centres, reach+1, pos) {
		return true
	}
	if len(forced) > 0 {
		for dx := int32(-1); dx <= 1; dx++ {
			for dz := int32(-1); dz <= 1; dz++ {
				n := world.ChunkPos{X: pos.X + dx, Z: pos.Z + dz}
				if _, ok := forced[n]; ok {
					return true
				}
			}
		}
	}
	return w.BlockTickTicketCoverage(pos)
}

func blockChunk(x, z int32) world.ChunkPos { return world.ChunkPos{X: x >> 4, Z: z >> 4} }

func (g entityGate) stepPortal(w *world.World, x, y, z float64, portal *rules.EntityPortal, cooldown int) (uint16, rules.PortalKind, bool) {
	if !g.ticks(w, x, z) {
		return 0, 0, false
	}
	state := w.BlockAt(rules.BlockOf(x), rules.BlockOf(y), rules.BlockOf(z))
	kind, due := portal.Step(state, rules.PortalTransitionTime, cooldown)
	return state, kind, due
}
