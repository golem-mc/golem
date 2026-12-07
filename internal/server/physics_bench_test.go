package server

import (
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func BenchmarkRandomTickGather(b *testing.B) { benchRandomTickGather(b, false) }

func BenchmarkRandomTickGatherTicketed(b *testing.B) { benchRandomTickGather(b, true) }

func benchRandomTickGather(b *testing.B, ticketed bool) {
	s, w := newBlockBenchServer(b, 32)
	if ticketed {
		w.AddTicket(world.ChunkPos{X: 20, Z: 20}, 2)
	}
	w.FlushLighting()
	dim := s.dimensionOfWorld(w)
	for i := range 20 {
		p := &player.Player{UUID: uuid.New(), EntityID: s.nextEntity()}
		p.SetPosition(player.Position{X: float64(i%5) * 100, Y: float64(world.GroundLevel), Z: float64(i/5) * 100})
		c := &client{srv: s, player: p}
		c.dim.Store(dim)
		s.mu.Lock()
		s.assignPlayerSlot(c)
		s.clients[p.UUID] = c
		s.mu.Unlock()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		s.tickRandomTicks(dim, int64(i))
	}
}

func BenchmarkPlateChecksBesideHerd(b *testing.B) {
	s, _ := newTrackerBenchServer(b)
	dim := s.allDims()[0]
	for i := range 2000 {
		s.spawnMobInDim(dim, entity.TypeZombie, float64(i%45)*2-45, float64(world.GroundLevel), float64(i/45)*2-45, int64(i), nil)
	}
	t := redstoneToucher{s: s, dim: dim}
	checks := func() {
		for i := range int32(50) {
			t.Touching(i, world.GroundLevel, 0)
		}
	}
	b.Run("windowed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			dim.touch.begin()
			checks()
			dim.touch.end()
		}
	})
	b.Run("unwindowed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			checks()
		}
	})
}

func BenchmarkRollBreakDropShulkerBox(b *testing.B) {
	s, w := newCommandBenchServer(b, 0)
	var items []nbt.Tag
	for slot := range 27 {
		items = append(items, nbt.Compound{
			"Slot":  nbt.Byte(slot),
			"id":    nbt.String("minecraft:diamond"),
			"count": nbt.Int(1),
		})
	}
	tag := nbt.Compound{
		"id":    nbt.String("minecraft:shulker_box"),
		"Items": nbt.List{Elem: nbt.TypeCompound, Items: items},
	}
	e := world.Effect{BreakDrop: registry.BlockShulkerBox.DefaultState(), BreakTag: tag, X: 3, Y: 64, Z: 0}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.rollBreakDrop(w, e)
	}
}

func BenchmarkPistonBreakDecoratedPot(b *testing.B) {
	s, w := newBlockBenchServer(b, 0)
	p := s.physicsFor(w)
	const y = world.GroundLevel
	w.SetBlock(2, y, 4, registry.MustState("minecraft:piston", map[string]string{"facing": "east"}))
	power := registry.BlockRedstoneBlock.DefaultState()
	var tick int64
	setPower := func(state, old uint16) {
		w.SetBlock(1, y, 4, state)
		p.NotifyChanged(1, y, 4, old)
		for range 4 {
			tick++
			changes, _, _, effects := p.Tick(tick)
			for _, e := range effects {
				s.tellEffect(w, e)
			}
			p.RecycleTickResults(changes, effects)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		w.SetBlock(3, y, 4, registry.BlockDecoratedPot.DefaultState())
		pot := w.EnsureBlockEntity(3, y, 4, world.KindDecoratedPot)
		pot.Slots[0] = protocol.ItemStack{ItemID: int32(registry.ItemDiamond), Count: 1}
		setPower(power, 0)
		setPower(0, power)
		if len(s.items) == 0 {
			b.Fatal("the piston dropped no items")
		}
		for _, it := range s.items {
			s.DiscardItem(it.item.ID)
		}
		s.tickItems()
	}
}

func BenchmarkSittingCatInHerd(b *testing.B) {
	for _, cows := range []int{0, 2000} {
		b.Run(strconv.Itoa(cows), func(b *testing.B) {
			s, w := newTrackerBenchServer(b)
			dim := s.dimensionOfWorld(w)
			for i := range cows {
				x, z := float64(i%50)*2-49.5, float64(i/50)*2-39.5
				s.spawnMobInDim(dim, entity.TypeCow, x, world.GroundLevel, z, int64(i+1), nil)
			}
			src := sittingCatSource{s: s, dim: dim}
			box := world.Box{MinX: 40, MinY: 65, MinZ: 40, MaxX: 41, MaxY: 66, MaxZ: 41}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if src.SittingCatIn(box) {
					b.Fatal("found a cat")
				}
			}
		})
	}
}
