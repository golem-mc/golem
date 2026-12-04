package server

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type blockEntityEvents struct {
	s   *Server
	dim *dimension
}

func (s *Server) blockEntityEvents(w *world.World) *blockEntityEvents {
	if s.plugins == nil {
		return nil
	}
	if !s.plugins.Has(pluginruntime.BlockCook) && !s.plugins.Has(pluginruntime.FurnaceBurn) && !s.plugins.Has(pluginruntime.Brew) {
		return nil
	}
	return &blockEntityEvents{s: s, dim: s.dimensionOfWorld(w)}
}

func (h *blockEntityEvents) block(be *world.BlockEntity) plugin.Block {
	w := pluginWorld{srv: h.s, dim: h.dim, host: h.s.pluginAdapter}
	return plugin.Block{World: w, Pos: plugin.BlockPos{X: int(be.X), Y: int(be.Y), Z: int(be.Z)}}
}

// The caller holds the block entity lock.
func (h *blockEntityEvents) fire(be *world.BlockEntity, e plugin.Event) bool {
	be.Unlocked(func() {
		h.s.firePluginEvent(e)
	})
	return !be.Removed()
}

func sameStack(a, b protocol.ItemStack) bool { return a.ItemID == b.ItemID && a.Count == b.Count }

func (h *blockEntityEvents) burn(be *world.BlockEntity, fuel protocol.ItemStack, burn int32) int32 {
	if !h.s.plugins.Has(pluginruntime.FurnaceBurn) {
		return burn
	}
	e := &plugin.FurnaceBurnEvent{Block: h.block(be), Fuel: pluginStack(fuel), BurnTime: int(burn)}
	if !h.fire(be, e) || e.Cancelled() || !sameStack(be.Slots[1], fuel) {
		return 0
	}
	return int32(max(e.BurnTime, 0))
}

func (h *blockEntityEvents) cook(be *world.BlockEntity, source, result protocol.ItemStack) (protocol.ItemStack, bool) {
	if !h.s.plugins.Has(pluginruntime.BlockCook) {
		return result, true
	}
	e := &plugin.BlockCookEvent{Block: h.block(be), Source: pluginStack(source), Result: pluginStack(result)}
	if !h.fire(be, e) || e.Cancelled() || !sameStack(be.Slots[0], source) {
		return result, false
	}
	out, _ := pluginProtocolStack(e.Result)
	return out, true
}

func (h *blockEntityEvents) brew(be *world.BlockEntity, ingredient protocol.ItemStack, mixed [3]protocol.ItemStack) ([3]protocol.ItemStack, bool) {
	if !h.s.plugins.Has(pluginruntime.Brew) {
		return mixed, true
	}
	e := &plugin.BrewEvent{Block: h.block(be)}
	for i, m := range mixed {
		e.Results[i] = pluginStack(m)
	}
	if !h.fire(be, e) || e.Cancelled() || !sameStack(be.Slots[3], ingredient) {
		return mixed, false
	}
	for i := range mixed {
		mixed[i], _ = pluginProtocolStack(e.Results[i])
	}
	return mixed, true
}

// Call with all server locks released.
func (s *Server) firePluginEvent(e plugin.Event) {
	if s.plugins.OnTick() {
		s.plugins.Fire(e)
		return
	}
	s.plugins.Call(func() { s.plugins.Fire(e) })
}

func (s *Server) blockExplodeEvent(b blast, in *blastInputs) blast {
	if s.plugins == nil || !s.plugins.Has(pluginruntime.BlockExplode) {
		return b
	}
	at := s.blastBlockAt(b)
	yield := blastYield(b)
	e := &plugin.BlockExplodeEvent{Block: at(b.source.x, b.source.y, b.source.z), State: plugin.BlockState(b.source.state), Yield: yield}
	e.Blocks = blastBlocksOf(in, at)
	s.firePluginEvent(e)
	return keepBlastBlocks(b, in, e.Cancelled(), e.Blocks, e.Yield, yield)
}

func blastEntityType(b blast) registry.EntityType {
	if t, ok := registry.EntityTypeByName(b.directType); ok {
		return t
	}
	return -1
}

func (s *Server) blastLocation(b blast) plugin.Location {
	return plugin.Location{World: pluginWorld{srv: s, dim: s.dimensionOfWorld(b.w), host: s.pluginAdapter}, Pos: plugin.Vec3{X: b.x, Y: b.y, Z: b.z}}
}

func (s *Server) blastBlockAt(b blast) func(x, y, z int32) plugin.Block {
	w := pluginWorld{srv: s, dim: s.dimensionOfWorld(b.w), host: s.pluginAdapter}
	return func(x, y, z int32) plugin.Block {
		return plugin.Block{World: w, Pos: plugin.BlockPos{X: int(x), Y: int(y), Z: int(z)}}
	}
}

func blastYield(b blast) float32 {
	if b.interaction == rules.ExplosionDecay && b.radius > 0 {
		return float32(1 / b.radius)
	}
	return 1
}

func blastBlocksOf(in *blastInputs, at func(x, y, z int32) plugin.Block) []plugin.Block {
	blocks := make([]plugin.Block, 0, len(in.destroyed))
	for _, c := range in.destroyed {
		blocks = append(blocks, at(c[0], c[1], c[2]))
	}
	return blocks
}

func keepBlastBlocks(b blast, in *blastInputs, cancelled bool, blocks []plugin.Block, yield, was float32) blast {
	if cancelled {
		in.destroyed = nil
		in.cancelled = true
		return b
	}
	kept := make(rules.BlastBlocks, 0, len(blocks))
	for _, blk := range blocks {
		kept = append(kept, [3]int32{int32(blk.Pos.X), int32(blk.Pos.Y), int32(blk.Pos.Z)})
	}
	in.destroyed = kept
	if yield != was {
		b.yield = &yield
	}
	return b
}

func (s *Server) explosionPrime(b blast) (blast, bool) {
	if b.directUUID == (uuid.UUID{}) || s.plugins == nil || !s.plugins.Has(pluginruntime.ExplosionPrime) {
		return b, true
	}
	e := &plugin.ExplosionPrimeEvent{Entity: pluginEntity{host: s.pluginAdapter, id: b.directUUID}, Type: blastEntityType(b), Location: s.blastLocation(b), Radius: float32(b.radius), Fire: b.fire}
	s.firePluginEvent(e)
	if e.Cancelled() {
		return b, false
	}
	if e.Radius != float32(b.radius) {
		b.radius = float64(e.Radius)
	}
	b.fire = e.Fire
	return b, true
}

func (s *Server) entityExplodeEvent(b blast, in *blastInputs) blast {
	if s.plugins == nil || !s.plugins.Has(pluginruntime.EntityExplode) {
		return b
	}
	at := s.blastBlockAt(b)
	yield := blastYield(b)
	e := &plugin.EntityExplodeEvent{Entity: pluginEntity{host: s.pluginAdapter, id: b.directUUID}, Type: blastEntityType(b), Location: s.blastLocation(b), Pos: plugin.Vec3{X: b.x, Y: b.y, Z: b.z}, Yield: yield}
	e.Blocks = blastBlocksOf(in, at)
	s.firePluginEvent(e)
	return keepBlastBlocks(b, in, e.Cancelled(), e.Blocks, e.Yield, yield)
}

func yieldLootRadius(yield float32) float64 {
	switch {
	case yield >= 1:
		return 0
	case yield <= 0:
		return math.MaxFloat64
	}
	return 1 / float64(yield)
}

func (s *Server) pluginTNTPrime(w *world.World, t world.TNTPrime, igniter uuid.UUID) bool {
	pw := pluginWorld{srv: s, dim: s.dimensionOfWorld(w), host: s.pluginAdapter}
	e := &plugin.TNTPrimeEvent{Block: plugin.Block{World: pw, Pos: plugin.BlockPos{X: int(t.X), Y: int(t.Y), Z: int(t.Z)}}}
	if igniter != uuid.Nil {
		if c := s.clientByUUID(igniter); c != nil {
			e.Entity = c.pluginSelf()
		}
	}
	s.firePluginEvent(e)
	if !e.Cancelled() {
		return false
	}
	if w.BlockAt(t.X, t.Y, t.Z) == airBlockState {
		// Restoring the block must avoid waking the still-powered TNT.
		s.writeBlock(w, t.X, t.Y, t.Z, registry.BlockTnt.DefaultState(), nil, writeLight|writeLightAfter)
	}
	return true
}

func (c *client) pluginCauldronChange(w *world.World, x, y, z int32, state uint16) (uint16, bool) {
	if !c.pluginListening(pluginruntime.CauldronLevelChange) {
		return state, true
	}
	e := &plugin.CauldronLevelChangeEvent{Block: c.pluginBlockAt(x, y, z), Entity: c.pluginSelf(), NewState: plugin.BlockState(state)}
	c.srv.firePluginEvent(e)
	if e.Cancelled() {
		return state, false
	}
	return uint16(e.NewState), true
}
