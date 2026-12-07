package world

import (
	"strconv"
	"testing"

	"github.com/golem-mc/golem/registry"
)

var fluidWallSink bool
var fluidCollisionSink *fluidCollision
var fluidSlopeSink int

func BenchmarkLavaNeighborWake(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { w.Close() })
	w.Acquire(ChunkPos{})
	w.FlushLighting()
	const x, y, z = 8, 80, 8
	if !w.SetBlock(x, y, z, lavaByLevel[0]) {
		b.Fatal("could not place the lava source")
	}
	p := NewPhysics(w)
	var changes []BlockChange
	p.blockNeighborChanged(x, y, z, stoneState, &changes)
	b.ReportAllocs()
	for b.Loop() {
		p.blockNeighborChanged(x, y, z, stoneState, &changes)
	}
	if len(changes) != 0 || len(p.fluidBooked) != 1 {
		b.Fatalf("got %d changes and %d fluid bookings, want zero changes and one booking", len(changes), len(p.fluidBooked))
	}
}

func BenchmarkFluidWall(b *testing.B) {
	for _, tc := range []struct {
		name     string
		block    registry.Block
		axis     int
		positive bool
	}{
		{"slab_side", registry.BlockOakSlab, 0, true},
		{"stairs_side", registry.BlockOakStairs, 2, false},
		{"slab_down", registry.BlockOakSlab, 1, false},
		{"trapdoor_down", registry.BlockOakTrapdoor, 1, false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			dst := tc.block.DefaultState()
			fluidWallSink = passWall(airState, tc.axis, tc.positive, dst)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				fluidWallSink = passWall(airState, tc.axis, tc.positive, dst)
			}
		})
	}
	b.Run("mixture", func(b *testing.B) {
		type wall struct {
			src, dst uint16
			axis     int
			positive bool
		}
		var walls []wall
		stairs := 0
		for state := range uint16(registry.StateCount) {
			if registry.BlockOf(state) != registry.BlockOakStairs || registry.StateBool(state, registry.PropWaterlogged) {
				continue
			}
			stairs++
			for _, water := range waterByLevel[:8] {
				for _, d := range horizontal4 {
					axis, positive := faceOf(d[0], d[1])
					walls = append(walls, wall{state, water, axis, positive}, wall{water, state, axis, !positive})
				}
			}
		}
		if stairs != 40 {
			b.Fatalf("got %d dry oak stair states, want 40", stairs)
		}
		want := 0
		for _, w := range walls {
			if !mergedFaceOccludes(collisionOf(w.src).boxes, collisionOf(w.dst).boxes, w.axis, w.positive) {
				want++
			}
			fluidWallSink = passWall(w.src, w.axis, w.positive, w.dst)
		}
		b.ReportAllocs()
		open := 0
		for b.Loop() {
			for _, w := range walls {
				if passWall(w.src, w.axis, w.positive, w.dst) {
					open++
				}
			}
		}
		if open != b.N*want {
			b.Fatalf("got %d open faces across %d sweeps, want %d", open, b.N, b.N*want)
		}
	})
}

func BenchmarkFluidWallPartialPairs(b *testing.B) {
	var wet, dry []uint16
	for state := range uint16(registry.StateCount) {
		if registry.BlockOf(state) != registry.BlockOakStairs {
			continue
		}
		shape := collisionOf(state)
		if shape.fullCube || len(shape.boxes) == 0 {
			b.Fatalf("oak stair state %d has no partial collision shape", state)
		}
		if registry.StateBool(state, registry.PropWaterlogged) {
			wet = append(wet, state)
		} else {
			dry = append(dry, state)
		}
	}
	if len(wet) != 40 || len(dry) != 40 {
		b.Fatalf("got %d wet and %d dry stair states, want 40 each", len(wet), len(dry))
	}
	type wall struct {
		src, dst uint16
		axis     int
		positive bool
	}
	cases := make([]wall, 0, len(wet)*len(dry)*4)
	for _, src := range wet {
		for _, dst := range dry {
			cases = append(cases, wall{src, dst, 0, false}, wall{src, dst, 0, true},
				wall{src, dst, 2, false}, wall{src, dst, 2, true})
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		open := 0
		for _, c := range cases {
			if passWall(c.src, c.axis, c.positive, c.dst) {
				open++
			}
		}
		if open != 1400 {
			b.Fatalf("got %d open faces, want 1400", open)
		}
	}
}

// BenchmarkFluidWallFallback measures a shape-cache miss and warmed wall checks
// for waterloggable blocks that reach collisionGeometry's unmodelled fallback.
func BenchmarkFluidWallFallback(b *testing.B) {
	for _, tc := range []struct {
		name  string
		block registry.Block
	}{
		{"copper_grate", registry.BlockCopperGrate},
		{"oak_leaves", registry.BlockOakLeaves},
		{"barrier", registry.BlockBarrier},
		{"conduit", registry.BlockConduit},
		{"decorated_pot", registry.BlockDecoratedPot},
		{"azalea", registry.BlockAzalea},
		{"flowering_azalea", registry.BlockFloweringAzalea},
	} {
		b.Run(tc.name, func(b *testing.B) {
			state := tc.block.DefaultState()
			if !openBush[tc.block] {
				var ok bool
				if state, ok = registry.WithBool(state, registry.PropWaterlogged, true); !ok {
					b.Fatal("block has no waterlogged property")
				}
			}
			_, props, _ := registry.BlockStateName(state)
			if _, modelled := modelledGeometry(state, tc.block, registry.ParseStateProps(props)); modelled || tc.block.NoCollision() || thinPlate(state) {
				b.Fatal("block does not reach the collision fallback")
			}
			// The entity table is global; each fluid shape is still built below.
			_ = CollisionBoxes(state)
			b.Run("construct", func(b *testing.B) {
				b.ReportAllocs()
				for range b.N {
					// Include one invalidating atomic store so every lookup builds
					// the shape, including property parsing and cache publication.
					fluidCollisions[state].Store(nil)
					fluidCollisionSink = collisionOf(state)
				}
			})
			for _, wall := range []struct {
				name     string
				src, dst uint16
			}{
				{"cached_source", state, airState},
				{"cached_destination", airState, state},
			} {
				b.Run(wall.name, func(b *testing.B) {
					fluidWallSink = passWall(wall.src, 0, true, wall.dst)
					b.ReportAllocs()
					b.ResetTimer()
					for range b.N {
						fluidWallSink = passWall(wall.src, 0, true, wall.dst)
					}
				})
			}
		})
	}
}

// BenchmarkFluidClassify runs the fluid paths' block-kind checks over a mix
// of states a spreading flow meets: air, stone, water at two levels, lava, a
// waterlogged and a dry stair, kelp, a bubble column, a door and a ladder.
func BenchmarkFluidClassify(b *testing.B) {
	states := []uint16{
		airState,
		registry.MustState("minecraft:stone", nil),
		registry.MustState("minecraft:water", nil),
		registry.MustState("minecraft:water", map[string]string{"level": "3"}),
		registry.MustState("minecraft:lava", nil),
		registry.MustState("minecraft:oak_stairs", map[string]string{"waterlogged": "true"}),
		registry.MustState("minecraft:oak_stairs", nil),
		registry.MustState("minecraft:kelp", nil),
		registry.MustState("minecraft:bubble_column", nil),
		registry.MustState("minecraft:oak_door", nil),
		registry.MustState("minecraft:ladder", nil),
	}
	source := fluidState{kind: fluidWater, amount: 8}
	b.ReportAllocs()
	n := 0
	for range b.N {
		for _, s := range states {
			if fluidHolding(s).kind != fluidNone {
				n++
			}
			if liquidBlock(s) {
				n++
			}
			if canHoldAny(s) {
				n++
			}
			if canHoldSpecific(s, source) {
				n++
			}
		}
	}
	if n == 0 {
		b.Fatal("no state classified as fluid")
	}
}

// BenchmarkFluidSpreadToSides runs the sideways flood of a water source on a
// floor with a hole three cells off and a few obstacles, which makes the
// slope search walk its whole reach.
func BenchmarkFluidSpreadToSides(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { w.Close() })
	for cx := int32(-1); cx <= 1; cx++ {
		for cz := int32(-1); cz <= 1; cz++ {
			w.Acquire(ChunkPos{X: cx, Z: cz})
		}
	}
	p := NewPhysics(w)
	stone := registry.MustState("minecraft:stone", nil)
	slab := registry.MustState("minecraft:oak_slab", map[string]string{"type": "top"})
	w.SetBlock(3, 63, 0, airState)
	w.SetBlock(-4, 63, 2, airState)
	w.SetBlock(1, 64, 1, stone)
	w.SetBlock(-2, 64, 0, slab)
	src := registry.MustState("minecraft:water", nil)
	fs := fluidState{kind: fluidWater, amount: 8}
	var changes []BlockChange
	b.ReportAllocs()
	for range b.N {
		changes = changes[:0]
		p.spreadToSides(0, 64, 0, src, fs, &changes)
	}
}

func BenchmarkFluidSpreadLip(b *testing.B) {
	for _, tc := range []struct {
		name   string
		dx, dz int32
	}{
		{name: "flat"},
		{name: "north", dz: -1},
		{name: "west", dx: -1},
	} {
		b.Run(tc.name, func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { w.Close() })
			for x := int32(-1); x <= 0; x++ {
				for z := int32(-1); z <= 0; z++ {
					w.Acquire(ChunkPos{X: x, Z: z})
				}
			}
			const y = 64
			source := waterByLevel[0]
			w.SetBlock(0, y, 0, source)
			// Flowing water is eligible for slope selection but cannot be replaced sideways.
			for _, d := range horizontal4 {
				w.SetBlock(d[0], y, d[1], waterByLevel[1])
			}
			if tc.dx != 0 || tc.dz != 0 {
				w.SetBlock(tc.dx, y-1, tc.dz, airState)
			}
			p := NewPhysics(w)
			fs := fluidHolding(source)
			var changes []BlockChange
			b.ReportAllocs()
			for b.Loop() {
				p.spreadToSides(0, y, 0, source, fs, &changes)
			}
			if len(changes) != 0 {
				b.Fatalf("spread changed %d blocks in the fixture", len(changes))
			}
		})
	}
}

// BenchmarkFluidSingleOutlet spreads a source with one open side, where the
// slope search cannot change the outcome.
func BenchmarkFluidSingleOutlet(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { w.Close() })
	w.Acquire(ChunkPos{})
	const x, y, z = 8, GroundLevel, 8
	source := waterByLevel[0]
	w.SetBlock(x, y, z, source)
	w.SetBlock(x-1, y, z, stoneState)
	w.SetBlock(x, y, z-1, stoneState)
	w.SetBlock(x, y, z+1, stoneState)
	p := NewPhysics(w)
	fs := fluidHolding(source)
	var changes []BlockChange
	b.ReportAllocs()
	for b.Loop() {
		w.SetBlock(x+1, y, z, airState)
		changes = changes[:0]
		p.spreadToSides(x, y, z, source, fs, &changes)
	}
	if len(changes) != 1 {
		b.Fatalf("spread wrote %d blocks, want 1", len(changes))
	}
	if got := fluidHolding(w.BlockAt(x+1, y, z)); got.kind != fluidWater || got.amount != 7 {
		b.Fatalf("east cell holds %+v, want level-1 water", got)
	}
}

func BenchmarkWaterSourceOutlets(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { w.Close() })
	w.Acquire(ChunkPos{})
	const x, y, z = 8, 80, 8
	w.SetBlock(x, y-1, z, stoneState)
	source := waterByLevel[0]
	w.SetBlock(x, y, z, source)
	for _, d := range horizontal4 {
		for dy := int32(-1); dy <= 0; dy++ {
			w.SetBlock(x+d[0], y+dy, z+d[1], airState)
		}
	}
	w.FlushLighting()
	fs := fluidHolding(source)
	var flows [4]fluidState
	var winners [4]bool
	b.ReportAllocs()
	for b.Loop() {
		flows, winners = fluidSideFlows(w, x, y, z, source, fs, fluidBehaviours[fluidWater])
	}
	for i := range flows {
		if !winners[i] || flows[i] != (fluidState{kind: fluidWater, amount: 7}) {
			b.Fatalf("side %d = %+v winner %v, want nonfalling amount 7", i, flows[i], winners[i])
		}
	}
}

func BenchmarkLavaSourceOutlets(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { w.Close() })
	w.Acquire(ChunkPos{})
	const x, y, z = 8, 80, 8
	w.SetBlock(x, y-1, z, stoneState)
	source := lavaByLevel[0]
	w.SetBlock(x, y, z, source)
	for _, d := range horizontal4 {
		for dy := int32(-1); dy <= 0; dy++ {
			w.SetBlock(x+d[0], y+dy, z+d[1], airState)
		}
	}
	w.FlushLighting()
	fs := fluidHolding(source)
	var flows [4]fluidState
	var winners [4]bool
	b.ReportAllocs()
	for b.Loop() {
		flows, winners = fluidSideFlows(w, x, y, z, source, fs, fluidBehaviours[fluidLava])
	}
	for i := range flows {
		if !winners[i] || flows[i] != (fluidState{kind: fluidLava, amount: 6}) {
			b.Fatalf("side %d = %+v winner %v, want nonfalling amount 6", i, flows[i], winners[i])
		}
	}
}

func BenchmarkLavaBesideSlabs(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { w.Close() })
	w.Acquire(ChunkPos{})
	const x, y, z = 8, 80, 8
	source := lavaByLevel[0]
	w.SetBlock(x, y, z, source)
	slab := registry.BlockOakSlab.DefaultState()
	for _, d := range horizontal4 {
		w.SetBlock(x+d[0], y, z+d[1], slab)
	}
	fs := fluidHolding(source)
	var winners [4]bool
	b.ReportAllocs()
	for b.Loop() {
		_, winners = fluidSideFlows(w, x, y, z, source, fs, fluidBehaviours[fluidLava])
	}
	if winners != [4]bool{} {
		b.Fatalf("winning directions = %v, want none", winners)
	}
}

func BenchmarkWaterBesideSlabs(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { w.Close() })
	w.Acquire(ChunkPos{})
	const x, y, z = 8, 80, 8
	source := waterByLevel[0]
	w.SetBlock(x, y, z, source)
	slab := registry.BlockOakSlab.DefaultState()
	for _, d := range horizontal4 {
		w.SetBlock(x+d[0], y, z+d[1], slab)
	}
	fs := fluidHolding(source)
	var winners [4]bool
	b.ReportAllocs()
	for b.Loop() {
		_, winners = fluidSideFlows(w, x, y, z, source, fs, fluidBehaviours[fluidWater])
	}
	if winners != [4]bool{} {
		b.Fatalf("winning directions = %v, want none", winners)
	}
}

func BenchmarkWaterWashesAwayCobweb(b *testing.B) {
	for _, hives := range []int{0, 64, 256} {
		b.Run("hives="+strconv.Itoa(hives), func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { w.Close() })
			chunk, _ := w.Acquire(ChunkPos{})
			hive := registry.BlockBeehive.DefaultState()
			for i := range int32(hives) {
				x, z := i%16, i/16
				w.SetBlock(x, 70, z, hive)
				w.EnsureBlockEntityForBlock(x, 70, z)
			}
			if got := len(chunk.carriedBlockEntities.Items); got != hives {
				b.Fatalf("got %d carried beehives, want %d", got, hives)
			}

			const x, y, z = 8, 80, 8
			cobweb := registry.BlockCobweb.DefaultState()
			water := waterByLevel[1]
			flow := fluidHolding(water)
			from := [3]int32{x - 1, y, z}
			p := NewPhysics(w)
			var changes []BlockChange
			w.SetBlock(x, y, z, cobweb)
			p.spreadTo(x, y, z, cobweb, flow, from, &changes)
			b.ReportAllocs()
			for b.Loop() {
				w.SetBlock(x, y, z, cobweb)
				p.effects = p.effects[:0]
				changes = changes[:0]
				p.spreadTo(x, y, z, cobweb, flow, from, &changes)
			}
			if len(changes) != 1 || changes[0].State != water {
				b.Fatalf("got block changes %+v, want one level-1 water change", changes)
			}
			if len(p.effects) != 1 || p.effects[0].BreakDrop != cobweb || p.effects[0].BreakTag != nil {
				b.Fatalf("got effects %+v, want one cobweb break-drop with no tag", p.effects)
			}
		})
	}
}

func BenchmarkConfinedFluidVisit(b *testing.B) {
	for _, tc := range []struct {
		name       string
		level      int
		westSource bool
	}{
		{name: "source"},
		{name: "stable_flow", level: 1, westSource: true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { w.Close() })
			w.Acquire(ChunkPos{})
			const x, y, z = 8, 80, 8
			w.SetBlock(x, y-1, z, stoneState)
			for _, d := range horizontal4 {
				w.SetBlock(x+d[0], y, z+d[1], stoneState)
			}
			if tc.westSource {
				w.SetBlock(x-1, y, z, waterByLevel[0])
			}
			w.SetBlock(x, y, z, waterByLevel[tc.level])
			w.FlushLighting()
			p := NewPhysics(w)
			var changes []BlockChange
			b.ReportAllocs()
			for b.Loop() {
				state := w.BlockAt(x, y, z)
				p.fluidTick(x, y, z, state, fluidHolding(state), &changes)
			}
			if len(changes) != 0 {
				b.Fatalf("fluid visit wrote %d blocks, want none", len(changes))
			}
		})
	}
}

func BenchmarkWaterfallDestination(b *testing.B) {
	for _, tc := range []struct {
		name    string
		kind    fluidKind
		floor   uint16
		convert bool
	}{
		{name: "open_shaft", kind: fluidWater, floor: airState, convert: true},
		{name: "supported_lava_conversion_off", kind: fluidLava, floor: stoneState, convert: false},
		{name: "supported_lava_conversion_on", kind: fluidLava, floor: stoneState, convert: true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { w.Close() })
			w.Acquire(ChunkPos{})
			const x, y, z = 8, 80, 8
			beh := NewPhysics(w).behaviourOf(tc.kind)
			w.SetBoolRule(beh.conversionRule, tc.convert)
			falling := fluidStateAt(tc.kind, 8)
			w.SetBlock(x, y, z, falling)
			if tc.floor != airState {
				w.SetBlock(x, y-2, z, tc.floor)
			}
			origin := w.BlockAt(x, y, z)
			destination := w.BlockAt(x, y-1, z)
			var got fluidState
			b.ReportAllocs()
			for b.Loop() {
				got = downwardLiquidAt(w, x, y-1, z, origin, destination, beh)
			}
			if want := fluidHolding(falling); got != want {
				b.Fatalf("destination fluid = %+v, want %+v", got, want)
			}
		})
	}
}

func BenchmarkPourSurroundedBySources(b *testing.B) {
	for _, tc := range []struct {
		name    string
		sources int
	}{
		{name: "no_sources"},
		{name: "three_sources", sources: 3},
	} {
		b.Run(tc.name, func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { w.Close() })
			w.Acquire(ChunkPos{})
			const x, y, z = 8, 80, 8
			for _, d := range horizontal4[:tc.sources] {
				w.SetBlock(x+d[0], y, z+d[1], waterByLevel[0])
			}
			var got bool
			b.ReportAllocs()
			for b.Loop() {
				got = pourSurroundedBySources(w, x, y, z, fluidWater)
			}
			if want := tc.sources >= 3; got != want {
				b.Fatalf("surrounded by sources = %t, want %t", got, want)
			}
		})
	}
}

func BenchmarkFormFluidSource(b *testing.B) {
	for _, tc := range []struct {
		name    string
		sources int
		amount  int
	}{
		{name: "one_source", sources: 1, amount: 7},
		{name: "two_sources", sources: 2, amount: 8},
		{name: "four_sources", sources: 4, amount: 8},
	} {
		b.Run(tc.name, func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { w.Close() })
			w.Acquire(ChunkPos{})
			const x, y, z = 8, 80, 8
			w.SetBlock(x, y-1, z, stoneState)
			for _, d := range horizontal4[:tc.sources] {
				w.SetBlock(x+d[0], y, z+d[1], waterByLevel[0])
			}
			behaviour := fluidBehaviours[fluidWater]
			var got fluidState
			b.ReportAllocs()
			for b.Loop() {
				got = newLiquidAt(w, x, y, z, airState, behaviour)
			}
			if want := (fluidState{kind: fluidWater, amount: tc.amount}); got != want {
				b.Fatalf("center fluid = %+v, want %+v", got, want)
			}
		})
	}
}

// BenchmarkFluidSlopeLayouts measures the four first-step slope searches of a
// water source at (0,64,0) on a 13x13 stone floor with no hole, a far hole at
// (3,63,2), and a near hole at (0,63,2).
func BenchmarkFluidSlopeLayouts(b *testing.B) {
	water := registry.MustState("minecraft:water", nil)
	for _, tc := range []struct {
		name string
		hole *[3]int32
		want int
	}{
		{"flat", nil, 1000},
		{"far_hole", &[3]int32{3, 63, 2}, 4},
		{"near_hole", &[3]int32{0, 63, 2}, 1},
	} {
		b.Run(tc.name, func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { w.Close() })
			for cx := int32(-1); cx <= 1; cx++ {
				for cz := int32(-1); cz <= 1; cz++ {
					w.Acquire(ChunkPos{X: cx, Z: cz})
				}
			}
			for x := int32(-spreadReach); x <= spreadReach; x++ {
				for z := int32(-spreadReach); z <= spreadReach; z++ {
					w.SetBlock(x, 63, z, stoneState)
					w.SetBlock(x, 64, z, airState)
				}
			}
			w.SetBlock(0, 64, 0, water)
			if tc.hole != nil {
				w.SetBlock(tc.hole[0], tc.hole[1], tc.hole[2], airState)
			}
			p := NewPhysics(w)
			reach := p.behaviourOf(fluidWater).slopeFindDistance
			search := func() int {
				ctx := newSpreadContext(p.w, 0, 64, 0, fluidWater)
				for _, d := range horizontal4 {
					ctx.state(d[0], d[1])
					if ctx.isHole(d[0], d[1]) {
						return 0
					}
				}
				_, dist := ctx.slopeWinners(0b1111, reach)
				return dist
			}
			if got := search(); got != tc.want {
				b.Fatalf("%s nearest distance = %d, want %d", tc.name, got, tc.want)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				fluidSlopeSink = search()
			}
		})
	}
}

// BenchmarkFluidFlood measures 200 ticks of 36 sources flooding a flat world.
func BenchmarkFluidFlood(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { w.Close() })
	for cx := int32(-3); cx <= 3; cx++ {
		for cz := int32(-3); cz <= 3; cz++ {
			w.Acquire(ChunkPos{X: cx, Z: cz})
		}
	}
	w.FlushLighting()
	source := registry.MustState("minecraft:water", nil)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		b.StopTimer()
		p := NewPhysics(w)
		for x := int32(-40); x <= 40; x += 16 {
			for z := int32(-40); z <= 40; z += 16 {
				w.SetBlock(x, 80, z, source)
				p.NotifyPlaced(x, 80, z, airState)
			}
		}
		b.StartTimer()
		for tick := int64(1); tick <= 200; tick++ {
			p.Tick(tick)
		}
		b.StopTimer()
		for x := int32(-56); x <= 56; x++ {
			for z := int32(-56); z <= 56; z++ {
				for y := int32(-64); y <= 90; y++ {
					if fluidHolding(w.BlockAt(x, y, z)).kind == fluidWater {
						w.SetBlock(x, y, z, airState)
					}
				}
			}
		}
		b.StartTimer()
	}
}

func BenchmarkSettledFluidColumn(b *testing.B) {
	for _, tc := range []struct {
		name  string
		state uint16
	}{
		{name: "water", state: waterByLevel[8]},
		{name: "lava", state: lavaByLevel[8]},
	} {
		b.Run(tc.name, func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { w.Close() })
			w.Acquire(ChunkPos{})
			const x, y, z = 8, 80, 8
			w.SetBlock(x, y, z, tc.state)
			w.SetBlock(x, y-1, z, tc.state)
			w.SetBlock(x, y-2, z, stoneState)
			w.FlushLighting()
			p := NewPhysics(w)
			fs := fluidHolding(tc.state)
			var changes []BlockChange
			p.spread(x, y, z, tc.state, fs, &changes)
			b.ReportAllocs()
			for b.Loop() {
				p.spread(x, y, z, tc.state, fs, &changes)
			}
			if len(changes) != 0 {
				b.Fatalf("spread wrote %d blocks, want none", len(changes))
			}
		})
	}
}

func BenchmarkFallingFluidVisit(b *testing.B) {
	for _, tc := range []struct {
		name  string
		state uint16
	}{
		{name: "water", state: waterByLevel[8]},
		{name: "lava", state: lavaByLevel[8]},
	} {
		b.Run(tc.name, func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { w.Close() })
			w.Acquire(ChunkPos{})
			const x, y, z = 8, 80, 8
			for cellY := int32(y - 1); cellY <= y+1; cellY++ {
				if !w.SetBlock(x, cellY, z, tc.state) {
					b.Fatalf("could not place falling fluid at y=%d", cellY)
				}
			}
			w.FlushLighting()
			p := NewPhysics(w)
			fs := fluidHolding(tc.state)
			var changes []BlockChange
			p.fluidTick(x, y, z, tc.state, fs, &changes)
			b.ReportAllocs()
			for b.Loop() {
				p.fluidTick(x, y, z, tc.state, fs, &changes)
			}
			if len(changes) != 0 || w.BlockAt(x, y, z) != tc.state {
				b.Fatalf("falling fluid visit made %d block changes, want none and the same fluid level", len(changes))
			}
		})
	}
}

func BenchmarkMissingFallingFeeder(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { w.Close() })
	w.Acquire(ChunkPos{})
	const x, y, z = 8, 80, 8
	if !w.SetBlock(x, y, z, waterByLevel[8]) || !w.SetBlock(x-1, y, z, waterByLevel[0]) {
		b.Fatal("could not place the fixture")
	}
	w.FlushLighting()
	behaviour := fluidBehaviours[fluidWater]
	want := fluidState{kind: fluidWater, amount: 7}
	b.ReportAllocs()
	for b.Loop() {
		if got, _, _ := scheduledLiquidAt(w, x, y, z, waterByLevel[8], true, behaviour); got != want {
			b.Fatalf("fluid = %+v, want %+v", got, want)
		}
	}
}
