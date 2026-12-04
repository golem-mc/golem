package world

import (
	"maps"
	"math/rand"
	"slices"
	"testing"

	"github.com/golem-mc/golem/registry"
)

func TestFluidSlopeWinnersMatchesOracle(t *testing.T) {
	w := newTestWorld(t, NewFlatGenerator())
	t.Cleanup(func() { w.Close() })
	for cx := int32(-1); cx <= 0; cx++ {
		for cz := int32(-1); cz <= 0; cz++ {
			w.Acquire(ChunkPos{X: cx, Z: cz})
		}
	}
	p := NewPhysics(w)
	rng := rand.New(rand.NewSource(3651))
	states := []uint16{
		stoneState, airState,
		registry.MustState("minecraft:water", map[string]string{"level": "3"}),
		registry.BlockOakSlab.DefaultState(),
		registry.MustState("minecraft:oak_slab", map[string]string{"type": "top"}),
		registry.BlockOakStairs.DefaultState(),
		registry.MustState("minecraft:oak_stairs", map[string]string{"shape": "inner_left"}),
		registry.BlockOakTrapdoor.DefaultState(),
		registry.MustState("minecraft:oak_trapdoor", map[string]string{"open": "true"}),
	}
	origins := []uint16{waterByLevel[0], waterByLevel[1]}
	maxReach := p.behaviourOf(fluidWater).slopeFindDistance
	for plane := range 500 {
		for x := int32(-spreadReach); x <= spreadReach; x++ {
			for z := int32(-spreadReach); z <= spreadReach; z++ {
				w.SetBlock(x, 64, z, states[rng.Intn(len(states))])
				w.SetBlock(x, 63, z, states[rng.Intn(2)])
			}
		}
		origin := origins[plane%len(origins)]
		w.SetBlock(0, 64, 0, origin)
		w.SetBlock(0, 63, 0, stoneState)

		// Match fluidSideFlows' eligible set with no immediate hole.
		var eligibleMask uint8
		for i, d := range horizontal4 {
			tState := w.BlockAt(d[0], 64, d[1])
			axis, positive := faceOf(d[0], d[1])
			if !canMaybePassThrough(fluidWater, origin, axis, positive, tState, fluidHolding(tState)) {
				continue
			}
			if fluidContainer(tState) {
				into := newLiquidAt(p.w, d[0], 64, d[1], tState, p.behaviourOf(fluidWater))
				if !canHoldSpecific(tState, into) {
					continue
				}
			}
			// Keep immediate side cells off holes so the slope search runs.
			w.SetBlock(d[0], 63, d[1], stoneState)
			eligibleMask |= 1 << i
		}
		if eligibleMask == 0 || eligibleMask&(eligibleMask-1) == 0 {
			continue
		}
		for reach := 1; reach <= maxReach; reach++ {
			ref := newSpreadContext(p.w, 0, 64, 0, fluidWater)
			bfs := newSpreadContext(p.w, 0, 64, 0, fluidWater)
			wantDist := 1000
			var wantMask uint8
			for i, d := range horizontal4 {
				if eligibleMask&(1<<i) == 0 {
					continue
				}
				ref.state(d[0], d[1])
				bfs.state(d[0], d[1])
				ci, _ := ref.index(d[0], d[1])
				dist := ref.slopeDistanceRef(ci, 1, i^2, reach)
				if dist < wantDist {
					wantDist = dist
					wantMask = 1 << i
				} else if dist == wantDist {
					wantMask |= 1 << i
				}
			}
			gotMask, gotDist := bfs.slopeWinners(eligibleMask, reach)
			if gotMask != wantMask || gotDist != wantDist {
				t.Fatalf("plane=%d reach=%d eligible=%04b: got (%04b, %d), want (%04b, %d)",
					plane, reach, eligibleMask, gotMask, gotDist, wantMask, wantDist)
			}
		}
	}
}

// slopeDistanceRef preserves the exhaustive walk as a differential oracle.
func (c *spreadContext) slopeDistanceRef(i, pass, from, reach int) int {
	lowest := 1000
	flags := c.flags[i]
	for d, step := range spreadStep {
		if d == from {
			continue
		}
		n := i + step
		nf := c.flags[n]
		if nf&cellKnown == 0 {
			c.load(n)
			nf = c.flags[n]
		}
		if nf&cellEnterable == 0 || (flags|nf)&cellFullShape != 0 {
			continue
		}
		if flags&nf&cellEmptyShape == 0 {
			axis, positive := faceOf(horizontal4[d][0], horizontal4[d][1])
			if mergedFaceOccludes(collisionOf(c.states[i]).boxes, collisionOf(c.states[n]).boxes, axis, positive) {
				continue
			}
		}
		if nf&cellHoleKnown == 0 {
			c.holeAt(n)
			nf = c.flags[n]
		}
		if nf&cellHole != 0 {
			return pass
		}
		if pass >= reach {
			continue
		}
		if v := c.slopeDistanceRef(n, pass+1, d^2, reach); v < lowest {
			lowest = v
		}
	}
	return lowest
}

// TestFluidSlopeAsymmetricOcclusionAndTies checks multi-source BFS parity with
// vanilla FlowingFluid.getSpread on asymmetric face occlusion (stairs and slabs)
// and tied multi-side paths.
func TestFluidSlopeAsymmetricOcclusionAndTies(t *testing.T) {
	stairsEast := registry.MustState("minecraft:oak_stairs", map[string]string{"facing": "east"})
	stairsNorth := registry.MustState("minecraft:oak_stairs", map[string]string{"facing": "north"})
	topSlab := registry.MustState("minecraft:oak_slab", map[string]string{"type": "top"})
	// Half-height snow is washed away by fluids (enterable) and occupies the bottom half.
	halfSnow := registry.MustState("minecraft:snow", map[string]string{"layers": "5"})

	for _, tc := range []struct {
		name    string
		surface map[[2]int32]uint16
		hole    [2]int32
		want    [4]bool // north, east, south, west
	}{
		{
			name: "tied diagonal hole via north and east",
			hole: [2]int32{1, -1},
			want: [4]bool{0: true, 1: true},
		},
		{
			name: "top slab blocks east entry into half-snow while north reaches hole",
			surface: map[[2]int32]uint16{
				// Second water source at (1, 1) makes the waterloggable topSlab at (1, 0) eligible.
				{1, 1}:  waterByLevel[0],
				{1, 0}:  topSlab,
				{1, -1}: halfSnow,
				{2, 0}:  stoneState,
				{-1, 0}: stoneState,
				{0, 1}:  stoneState,
			},
			hole: [2]int32{2, -1},
			// North (0, -1) -> (1, -1) halfSnow -> (2, -1) hole (distance 2).
			// East (1, 0) topSlab -> (1, -1) halfSnow is occluded (merged face is full).
			want: [4]bool{0: true},
		},
		{
			name: "stairs facing east block east passage into hole at (2, 0)",
			surface: map[[2]int32]uint16{
				// Second water source at (1, 1) makes the waterloggable stairs at (1, 0) eligible.
				{1, 1}:  waterByLevel[0],
				{1, 0}:  stairsEast,
				{-1, 0}: stoneState,
				{0, 1}:  stoneState,
			},
			hole: [2]int32{2, 0},
			// East (1, 0) -> (2, 0) hits stairsEast's full east face (occluded);
			// East (1, 0) -> (1, -1) -> (2, -1) -> (2, 0) and North (0, -1) -> (1, -1) -> (2, -1) -> (2, 0)
			// tie at distance 3.
			want: [4]bool{0: true, 1: true},
		},
		{
			name: "stairs facing north allow east passage into hole at (2, 0)",
			surface: map[[2]int32]uint16{
				// Second water source at (1, 1) makes the waterloggable stairs at (1, 0) eligible.
				{1, 1}:  waterByLevel[0],
				{1, 0}:  stairsNorth,
				{-1, 0}: stoneState,
				{0, 1}:  stoneState,
			},
			hole: [2]int32{2, 0},
			// East (1, 0) -> (2, 0) exits stairsNorth's open east face at distance 1, beating north (distance 3).
			want: [4]bool{1: true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			surface := map[[2]int32]uint16{{0, 0}: waterByLevel[0]}
			maps.Copy(surface, tc.surface)
			hole := tc.hole
			r := &fluidSpreadTestReader{surface: surface, floorHole: &hole}
			_, got := fluidSideFlows(r, 0, 64, 0, waterByLevel[0], fluidHolding(waterByLevel[0]), fluidBehaviours[fluidWater])
			if got != tc.want {
				t.Fatalf("winning directions = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFluidSlopeTagReload(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackTags(nil) })

	w := newTestWorld(t, NewFlatGenerator())
	t.Cleanup(func() { w.Close() })
	w.Acquire(ChunkPos{X: 0, Z: 0})

	water := registry.MustState("minecraft:water", nil)
	torch := registry.MustState("minecraft:torch", nil)
	w.SetBlock(8, 64, 8, water)
	// Two adjacent cells share the same (air, torch) top/bottom state pair.
	w.SetBlock(8, 63, 10, torch)
	w.SetBlock(9, 63, 10, torch)

	p := NewPhysics(w)
	reach := p.behaviourOf(fluidWater).slopeFindDistance
	searchSouth := func(c *spreadContext) int {
		c.state(8, 9)
		_, dist := c.slopeWinners(1<<2, reach)
		return dist
	}

	// Built-in tags include torch in washed_away_by_fluids.
	before := newSpreadContext(p.w, 8, 64, 8, fluidWater)
	if !before.isHole(8, 10) || !before.isHole(9, 10) {
		t.Fatal("torch floor not classified as a hole under built-in tags")
	}
	if got := searchSouth(&before); got != 1 {
		t.Fatalf("slope distance before reload = %d, want 1", got)
	}

	// Removing torch from washed_away_by_fluids changes hole classification for
	// the next spread while the earlier spread keeps its tag snapshot.
	registry.ApplyPackTags(registry.PackTags{"minecraft:block": {
		"minecraft:washed_away_by_fluids": {Replace: true, Entries: []registry.PackTagEntry{
			{ID: "minecraft:oak_stairs", Required: true},
		}},
	}})
	after := newSpreadContext(p.w, 8, 64, 8, fluidWater)
	if after.isHole(8, 10) || after.isHole(9, 10) {
		t.Fatal("torch floor still classified as a hole after removal from washed_away_by_fluids")
	}
	if got := searchSouth(&after); got != 1000 {
		t.Fatalf("slope distance after reload = %d, want 1000", got)
	}
	// Earlier spread context retains its pre-reload snapshot on an unvisited cell.
	w.SetBlock(3, 63, 3, torch)
	if !before.isHole(3, 3) {
		t.Fatal("earlier spread did not keep its tag snapshot")
	}

	// Restoring built-in tags makes a fresh spread see the hole again.
	registry.ApplyPackTags(nil)
	restored := newSpreadContext(p.w, 8, 64, 8, fluidWater)
	if !restored.isHole(8, 10) || !restored.isHole(9, 10) {
		t.Fatal("torch floor not classified as a hole after restoring built-in tags")
	}
	if got := searchSouth(&restored); got != 1 {
		t.Fatalf("slope distance after restore = %d, want 1", got)
	}
}

type fluidSpreadTestReader struct {
	surface    map[[2]int32]uint16
	floorHole  *[2]int32
	floorReads int
	reads      int
}

func (r *fluidSpreadTestReader) BlockAt(x, y, z int32) uint16 {
	r.reads++
	switch y {
	case 63:
		r.floorReads++
		if r.floorHole != nil && *r.floorHole == [2]int32{x, z} {
			return airState
		}
		return stoneState
	case 64:
		if state, ok := r.surface[[2]int32{x, z}]; ok {
			return state
		}
	}
	return airState
}

func (r *fluidSpreadTestReader) BoolRule(GameRuleIndex) bool { return true }

func TestFluidSpreadSkipsUnneededHoleReads(t *testing.T) {
	source, flowing := waterByLevel[0], waterByLevel[1]
	for _, tc := range []struct {
		name  string
		sides [4]uint16 // north, east, south, west
		want  [4]bool
	}{
		{name: "same fluid", sides: [4]uint16{flowing, flowing, flowing, flowing}},
		{name: "single outlet", sides: [4]uint16{stoneState, airState, stoneState, stoneState}, want: [4]bool{1: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &fluidSpreadTestReader{surface: map[[2]int32]uint16{{0, 0}: source}}
			for i, d := range horizontal4 {
				r.surface[d] = tc.sides[i]
			}
			flows, winners := fluidSideFlows(r, 0, 64, 0, source, fluidHolding(source), fluidBehaviours[fluidWater])
			if winners != tc.want {
				t.Fatalf("winning directions = %v, want %v", winners, tc.want)
			}
			for i, won := range winners {
				if won && flows[i] != fluidHolding(flowing) {
					t.Errorf("flow in direction %d = %+v, want level-1 water", i, flows[i])
				}
			}
			if r.floorReads != 0 {
				t.Errorf("fluid spread read %d floor cells with no outlets to rank, want 0", r.floorReads)
			}
		})
	}
}

func TestLavaSpreadSkipsContainerReads(t *testing.T) {
	source := lavaByLevel[0]
	fs := fluidHolding(source)
	slab := registry.BlockOakSlab.DefaultState()
	r := &fluidSpreadTestReader{surface: map[[2]int32]uint16{{0, 0}: source}}
	for _, d := range horizontal4 {
		r.surface[d] = slab
	}

	_, winners := fluidSideFlows(r, 0, 64, 0, source, fs, fluidBehaviours[fluidLava])
	if winners != [4]bool{} {
		t.Errorf("winning directions beside slabs = %v, want none", winners)
	}
	if r.reads != len(horizontal4) {
		t.Errorf("lava beside slabs read %d cells, want only the %d adjacent cells", r.reads, len(horizontal4))
	}

	r.surface[[2]int32{1, 0}] = airState
	flows, winners := fluidSideFlows(r, 0, 64, 0, source, fs, fluidBehaviours[fluidLava])
	if want := [4]bool{1: true}; winners != want {
		t.Errorf("winning directions with east outlet = %v, want %v", winners, want)
	}
	if want := fluidHolding(lavaByLevel[2]); flows[1] != want {
		t.Errorf("flow into east outlet = %+v, want %+v", flows[1], want)
	}
}

func TestWaterSpreadIntoDrySlab(t *testing.T) {
	source, falling := waterByLevel[0], waterByLevel[8]
	slab := registry.BlockOakSlab.DefaultState()
	walledSource := registry.MustState("minecraft:oak_stairs", map[string]string{
		"facing": "west", "waterlogged": "true",
	})
	if !fluidHolding(walledSource).isSource() || passWall(slab, 0, true, walledSource) {
		t.Fatal("east neighbor must hold a source behind its west face")
	}
	if !passWall(slab, 1, true, falling) {
		t.Fatal("slab must have an open top face")
	}
	north, east, south, west := [3]int32{0, 64, -1}, [3]int32{1, 64, 0}, [3]int32{0, 64, 1}, [3]int32{-1, 64, 0}
	origin, feeder := [3]int32{0, 64, 0}, [3]int32{1, 64, 1}
	floor, above := [3]int32{0, 63, 1}, [3]int32{0, 65, 1}
	feeders := [][3]int32{origin, feeder, {0, 64, 2}, {-1, 64, 1}}
	t.Run("conversion reads per plan", func(t *testing.T) {
		r := &fluidPourTestReader{cells: map[[3]int32]uint16{origin: source}}
		for _, tc := range []struct {
			name       string
			side       uint16
			convert    bool
			ruleReads  int
			blockReads int
		}{
			{name: "four unsupported slabs", side: slab, convert: true, ruleReads: 1, blockReads: 8},
			{name: "conversion turned off", side: slab, ruleReads: 1, blockReads: 4},
			{name: "four stone sides", side: stoneState, convert: true, blockReads: 4},
		} {
			for _, pos := range [4][3]int32{north, east, south, west} {
				r.cells[pos] = tc.side
			}
			r.convert, r.ruleReads, r.reads = tc.convert, 0, nil
			_, winners := fluidSideFlows(r, 0, 64, 0, source, fluidHolding(source), fluidBehaviours[fluidWater])
			if winners != [4]bool{} {
				t.Errorf("%s: winning directions = %v, want none", tc.name, winners)
			}
			if r.ruleReads != tc.ruleReads || len(r.reads) != tc.blockReads {
				t.Errorf("%s: read the conversion rule %d times and %d blocks, want %d and %d", tc.name, r.ruleReads, len(r.reads), tc.ruleReads, tc.blockReads)
			}
		}
	})
	for _, tc := range []struct {
		name                string
		floor, origin, east uint16
		above               uint16
		convert             bool
		feederReads         int
		waterlogs           bool
	}{
		{name: "unsupported", floor: airState, origin: source, east: source, convert: true},
		{name: "conversion disabled", floor: stoneState, origin: source, east: source},
		{name: "one source", floor: stoneState, origin: source, east: airState, convert: true, feederReads: 4},
		{name: "blocked source", floor: stoneState, origin: source, east: walledSource, convert: true, feederReads: 4},
		{name: "two sources", floor: stoneState, origin: source, east: source, convert: true, feederReads: 2, waterlogs: true},
		{name: "two sources over water", floor: source, origin: source, east: source, convert: true, feederReads: 2, waterlogs: true},
		{name: "falling feeder overhead", floor: stoneState, origin: source, east: airState, above: falling, convert: true, feederReads: 4},
		{name: "three misses", floor: stoneState, origin: waterByLevel[1], east: airState, above: falling, convert: true, feederReads: 3},
		{name: "two sources with falling feeder overhead", floor: stoneState, origin: source, east: source, above: falling, convert: true, feederReads: 2, waterlogs: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &fluidPourTestReader{convert: tc.convert, cells: map[[3]int32]uint16{
				origin: tc.origin, north: stoneState, east: stoneState, south: slab, west: stoneState,
				floor: tc.floor, above: tc.above, feeder: tc.east,
				feeders[2]: stoneState, feeders[3]: stoneState,
			}}
			fs := fluidHolding(tc.origin)
			check := func(t *testing.T, want [4]bool) {
				t.Helper()
				flows, winners := fluidSideFlows(r, 0, 64, 0, tc.origin, fs, fluidBehaviours[fluidWater])
				if winners != want {
					t.Errorf("winning directions = %v, want %v", winners, want)
				}
				if want[2] && flows[2] != fluidHolding(source) {
					t.Errorf("flow into slab = %+v, want source water", flows[2])
				}
				expected := fluidState{kind: fluidWater, amount: fs.amount - 1}
				if want[0] && flows[0] != expected {
					t.Errorf("flow into ordinary outlet = %+v, want %+v", flows[0], expected)
				}
			}
			check(t, [4]bool{2: tc.waterlogs})
			wantReads := [][3]int32{north, east, south}
			if tc.convert {
				wantReads = append(wantReads, floor)
				wantReads = append(wantReads, feeders[:tc.feederReads]...)
			}
			wantReads = append(wantReads, west)
			if !slices.Equal(r.reads, wantReads) {
				t.Errorf("block reads = %v, want %v", r.reads, wantReads)
			}

			// A boxed ordinary outlet ties with the slab until it has a drop.
			northFloor := [3]int32{0, 63, -1}
			r.cells[north] = airState
			r.cells[northFloor] = stoneState
			r.cells[[3]int32{0, 64, -2}] = stoneState
			r.cells[[3]int32{1, 64, -1}] = stoneState
			r.cells[[3]int32{-1, 64, -1}] = stoneState
			t.Run("tied ordinary outlet", func(t *testing.T) {
				check(t, [4]bool{0: true, 2: tc.waterlogs})
			})
			delete(r.cells, northFloor)
			t.Run("ordinary outlet with drop", func(t *testing.T) {
				check(t, [4]bool{0: true})
			})
		})
	}
}
