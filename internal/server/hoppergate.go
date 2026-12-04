package server

import (
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

type moveGate struct {
	probing, seen, decided, cancelled bool
	stack, repl                       protocol.ItemStack
	target                            containerTarget
}

func (g *moveGate) Check(one protocol.ItemStack) (protocol.ItemStack, bool) {
	switch {
	case g.probing:
		if !g.decided {
			g.seen, g.stack = true, one
		}
		return one, false
	case g.decided && g.cancelled:
		return one, false
	case g.decided:
		return g.repl, true
	}
	return one, true
}

// Call listeners before taking inventory locks their handles also acquire.
type hopperGate struct {
	push, pull moveGate
	probing    bool
	pickup     map[*itemEntity]bool // decided item entities, true when cancelled
	pending    *itemEntity          // first undecided entity of a probe
}

var hopperGates = sync.Pool{New: func() any { return new(hopperGate) }}

func (g *hopperGate) release() {
	*g = hopperGate{}
	hopperGates.Put(g)
}

func (g *hopperGate) vetoed() bool {
	return g.push.cancelled || g.pull.cancelled
}

func (s *Server) hopperListening() bool {
	return s.plugins != nil && (s.plugins.Has(pluginruntime.InventoryMoveItem) || s.plugins.Has(pluginruntime.InventoryPickupItem))
}

// The caller must release the pickup gate after attempting the commit.
func (s *Server) askHopper(w *world.World, be *world.BlockEntity) *hopperGate {
	g := hopperGates.Get().(*hopperGate)
	for {
		g.probing, g.pending = true, nil
		g.push.probing, g.pull.probing = true, true
		g.push.seen, g.pull.seen = false, false
		be.UseLive(func(b *world.BlockEntity) {
			if b.Cooldown > 1 {
				return
			}
			state, stamp := hopperSelf(w, b)
			if !registry.StateEnabled(state) {
				return
			}
			s.hopperStep(w, b, state, stamp, g, &hopperTurn{})
		})
		g.probing, g.push.probing, g.pull.probing = false, false, false
		if !g.push.seen && !g.pull.seen && g.pending == nil {
			return g
		}
		again := s.fireHopperEvents(w, be, g)
		if !again {
			return g
		}
	}
}

func (s *Server) fireHopperEvents(w *world.World, be *world.BlockEntity, g *hopperGate) (again bool) {
	fire := func() {
		pw := pluginWorld{srv: s, dim: s.dimensionOfWorld(w), host: s.pluginAdapter}
		self := containerInventory(pw, be)
		decide := func(m *moveGate, pull bool) {
			if !m.seen {
				return
			}
			m.decided = true
			other := (*world.BlockEntity)(nil)
			if m.target != nil {
				other = m.target.entity()
			}
			if self == nil || other == nil || !s.plugins.Has(pluginruntime.InventoryMoveItem) {
				return
			}
			far := containerInventory(pw, other)
			e := &plugin.InventoryMoveItemEvent{Source: self, Destination: far, Initiator: self, Item: pluginStack(m.stack)}
			if pull {
				e.Source, e.Destination = far, self
			}
			s.plugins.Fire(e)
			m.cancelled = e.Cancelled()
			if repl, ok := pluginProtocolStack(e.Item); ok && !repl.Empty() {
				repl.Count = 1
				m.repl = repl
			} else {
				m.repl = m.stack
			}
		}
		decide(&g.push, false)
		decide(&g.pull, true)
		if it := g.pending; it != nil {
			cancelled := false
			if self != nil && s.plugins.Has(pluginruntime.InventoryPickupItem) {
				e := &plugin.InventoryPickupItemEvent{Inventory: self, Item: pluginItemEntity{pluginEntity{host: s.pluginAdapter, id: it.uuid}}}
				s.plugins.Fire(e)
				cancelled = e.Cancelled()
			}
			if g.pickup == nil {
				g.pickup = make(map[*itemEntity]bool)
			}
			g.pickup[it] = cancelled
			again = cancelled
		}
	}
	if s.plugins.OnTick() {
		fire()
	} else {
		s.plugins.Call(fire)
	}
	return again
}

func containerInventory(pw pluginWorld, be *world.BlockEntity) plugin.Inventory {
	if c, ok := pluginBlockEntityHandle(pw, be).(plugin.Container); ok {
		return c.Inventory()
	}
	return nil
}
