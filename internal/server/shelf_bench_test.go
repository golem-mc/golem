package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// BenchmarkShelfPowerEdges measures the wake and effects from each redstone
// transition with no vibration listeners nearby.
func BenchmarkShelfPowerEdges(b *testing.B) {
	s, w := newCommandBenchServer(b, 0)
	const y = world.GroundLevel
	w.SetBlock(4, y, 4, registry.BlockOakShelf.DefaultState())
	off, on := registry.BlockAir.DefaultState(), registry.BlockRedstoneBlock.DefaultState()
	old, next := off, on

	b.ReportAllocs()
	for b.Loop() {
		w.SetBlock(5, y, 4, next)
		s.blockPlacedWake(w, 5, y, 4, old)
		old, next = next, old
	}
}

// BenchmarkShelfTagComparatorWake measures a strict shelf tag load and its
// comparator updating through stone two ticks later.
func BenchmarkShelfTagComparatorWake(b *testing.B) {
	s, w := newCommandBenchServer(b, 0)
	ws := worldScope{srv: s, in: func() *dimension { return s.allDims()[0] }}
	p := s.physicsFor(w)
	const y = world.GroundLevel
	shelf := registry.MustState("minecraft:oak_shelf", map[string]string{"facing": "west"})
	comparator := registry.MustState("minecraft:comparator", map[string]string{"facing": "west"})
	ws.SetBlockTagged(4, y, 4, shelf, nil, nil, true, false)
	ws.SetBlockTagged(5, y, 4, registry.BlockStone.DefaultState(), nil, nil, true, false)
	ws.SetBlockTagged(6, y, 4, comparator, nil, nil, true, false)
	empty := nbt.Compound{}
	filled := nbt.Compound{"Items": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
		nbt.Compound{"Slot": nbt.Byte(0), "id": nbt.String("minecraft:diamond"), "count": nbt.Int(1)},
	}}}
	var age int64
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		powered := i%2 == 0
		tag := empty
		if powered {
			tag = filled
		}
		if !ws.SetBlockTagged(4, y, 4, shelf, nil, tag, true, false) {
			b.Fatal("shelf tag did not change")
		}
		for range 2 {
			w.TickTime()
			age++
			changes, _, _, effects := p.Tick(age)
			p.RecycleTickResults(changes, effects)
		}
		if registry.StatePowered(w.BlockAt(6, y, 4)) != powered {
			b.Fatal("comparator did not follow the shelf tag")
		}
	}
}
