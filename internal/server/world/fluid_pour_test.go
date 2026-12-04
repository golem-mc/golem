package world

import (
	"fmt"
	"math/bits"
	"slices"
	"testing"

	"github.com/golem-mc/golem/registry"
)

type fluidPourTestReader struct {
	cells     map[[3]int32]uint16
	reads     [][3]int32
	convert   bool
	ruleReads int
}

func (r *fluidPourTestReader) BlockAt(x, y, z int32) uint16 {
	pos := [3]int32{x, y, z}
	r.reads = append(r.reads, pos)
	if state, ok := r.cells[pos]; ok {
		return state
	}
	return airState
}

func (r *fluidPourTestReader) BoolRule(GameRuleIndex) bool {
	r.ruleReads++
	return r.convert
}

// vanilla: FlowingFluid.getNewLiquid
func TestNewLiquidStopsAtSecondReachableSource(t *testing.T) {
	const x, y, z = 8, 80, 8
	neighbors := [4][3]int32{{x, y, z - 1}, {x + 1, y, z}, {x, y, z + 1}, {x - 1, y, z}}
	below, above := [3]int32{x, y - 1, z}, [3]int32{x, y + 1, z}
	walledSource, ok := registry.WithProps(registry.BlockOakStairs.DefaultState(),
		registry.PropValue{P: registry.PropFacing, V: "south"},
		registry.PropValue{P: registry.PropWaterlogged, V: "true"},
	)
	if !ok || !fluidHolding(walledSource).isSource() || passWall(airState, 2, false, walledSource) {
		t.Fatal("north neighbor must hold a source behind its south face")
	}
	for _, fluid := range []struct {
		name        string
		kind, other fluidKind
		flowAmount  int
	}{
		{"water", fluidWater, fluidLava, 7},
		{"lava", fluidLava, fluidWater, 6},
	} {
		source := fluidStateAt(fluid.kind, 0)
		falling := fluidStateAt(fluid.kind, 8)
		other := fluidStateAt(fluid.other, 0)
		sourceResult := fluidState{kind: fluid.kind, amount: 8}
		fallingResult := fluidState{kind: fluid.kind, amount: 8, falling: true}
		flowResult := fluidState{kind: fluid.kind, amount: fluid.flowAmount}
		allSources := [4]uint16{source, source, source, source}
		type liquidCase struct {
			name       string
			sides      [4]uint16
			convert    bool
			floor, top uint16
			horizontal int
			vertical   [][3]int32
			want       fluidState
		}
		cases := []liquidCase{
			{"solid floor precedes fluid above", allSources, true, stoneState, source, 2, [][3]int32{below}, sourceResult},
			{"source below", allSources, true, source, airState, 2, [][3]int32{below}, sourceResult},
			{"conversion disabled", allSources, false, stoneState, airState, 2, [][3]int32{above}, flowResult},
			{"unsupported", allSources, true, airState, airState, 2, [][3]int32{below, above}, flowResult},
			{"unsupported with fluid above", allSources, true, airState, source, 2, [][3]int32{below, above}, fallingResult},
			{"conversion disabled with fluid above", allSources, false, stoneState, source, 2, [][3]int32{above}, fallingResult},
			{"falling neighbor delays second source", [4]uint16{falling, source, source, airState}, true, stoneState, airState, 3, [][3]int32{below}, sourceResult},
			{"one matching source", [4]uint16{other, source, falling, airState}, true, stoneState, airState, 4, [][3]int32{above}, flowResult},
		}
		if fluid.kind == fluidWater {
			cases = append(cases,
				liquidCase{"wall delays second source", [4]uint16{walledSource, source, source, airState}, true, stoneState, airState, 3, [][3]int32{below}, sourceResult},
				liquidCase{"wall leaves one reachable source", [4]uint16{walledSource, source, airState, airState}, true, stoneState, airState, 4, [][3]int32{above}, flowResult},
			)
		}
		for _, tc := range cases {
			t.Run(fluid.name+"/"+tc.name, func(t *testing.T) {
				r := &fluidPourTestReader{
					convert: tc.convert,
					cells:   map[[3]int32]uint16{below: tc.floor, above: tc.top},
				}
				for i, pos := range neighbors {
					r.cells[pos] = tc.sides[i]
				}
				got := newLiquidAt(r, x, y, z, airState, fluidBehaviours[fluid.kind])
				if got != tc.want {
					t.Errorf("center fluid = %+v, want %+v", got, tc.want)
				}
				wantReads := slices.Concat(neighbors[:tc.horizontal], tc.vertical)
				if !slices.Equal(r.reads, wantReads) {
					t.Errorf("read %v, want %v", r.reads, wantReads)
				}
			})
		}
	}
}

func TestDownwardLiquidMatchesNewLiquid(t *testing.T) {
	waterloggedFence, ok := registry.WithBool(registry.BlockOakFence.DefaultState(), registry.PropWaterlogged, true)
	if !ok {
		t.Fatal("oak fence has no waterlogged state")
	}
	walledSource, ok := registry.WithProps(registry.BlockOakStairs.DefaultState(),
		registry.PropValue{P: registry.PropFacing, V: "south"},
		registry.PropValue{P: registry.PropWaterlogged, V: "true"},
	)
	if !ok || !fluidHolding(walledSource).isSource() || passWall(airState, 2, false, walledSource) {
		t.Fatal("north neighbor must hold a source behind its south face")
	}
	const x, y, z = 8, 79, 8
	floor := [3]int32{x, y - 1, z}
	neighbors := [4][3]int32{{x, y, z - 1}, {x + 1, y, z}, {x, y, z + 1}, {x - 1, y, z}}
	for _, fluid := range []struct {
		name        string
		kind, other fluidKind
	}{
		{"water", fluidWater, fluidLava},
		{"lava", fluidLava, fluidWater},
	} {
		b := fluidBehaviours[fluid.kind]
		falling := fluidStateAt(fluid.kind, 8)
		source := fluidStateAt(fluid.kind, 0)
		otherSource := fluidStateAt(fluid.other, 0)
		nonSources := [4]uint16{airState, falling, otherSource, fluidStateAt(fluid.kind, 1)}
		type pourCase struct {
			name          string
			origin, floor uint16
			floorOnly     bool
			matching      bool
		}
		cases := []pourCase{
			{"air floor", falling, airState, true, true},
			{"solid floor", falling, stoneState, false, true},
			{"source below", falling, source, false, true},
			{"falling fluid below", falling, falling, true, true},
			{"other source below", falling, otherSource, true, true},
			{"origin cleared", airState, airState, false, false},
			{"origin replaced", otherSource, airState, false, false},
			{"origin replaced on solid floor", otherSource, stoneState, false, false},
		}
		if fluid.kind == fluidWater {
			cases = append(cases, pourCase{"waterlogged origin", waterloggedFence, airState, true, true})
		}
		for _, convert := range []bool{false, true} {
			for _, tc := range cases {
				t.Run(fmt.Sprintf("%s/conversion=%t/%s", fluid.name, convert, tc.name), func(t *testing.T) {
					if !canMaybePassThrough(fluid.kind, tc.origin, 1, false, airState, fluidState{}) {
						t.Fatal("fixture does not allow a downward pour")
					}
					r := &fluidPourTestReader{convert: convert, cells: map[[3]int32]uint16{
						{x, y + 1, z}: tc.origin,
						{x, y, z - 1}: source,
						{x + 1, y, z}: source,
						floor:         tc.floor,
					}}
					want := newLiquidAt(r, x, y, z, airState, b)
					r.reads = nil
					got := downwardLiquidAt(r, x, y, z, tc.origin, airState, b)
					if got != want {
						t.Errorf("destination fluid = %+v, want %+v", got, want)
					}
					if convert && (tc.floor == stoneState || tc.floor == source) && !got.isSource() {
						t.Errorf("supported destination fluid = %+v, want a source", got)
					}
					if (tc.floorOnly || (tc.matching && !convert)) && !slices.Equal(r.reads, [][3]int32{floor}) {
						t.Errorf("destination read %v, want only the floor %v", r.reads, floor)
					}
				})
			}

			for _, floorCase := range []struct {
				name  string
				state uint16
			}{
				{"solid_floor", stoneState},
				{"source_floor", source},
			} {
				t.Run(fmt.Sprintf("%s/conversion=%t/%s_masks", fluid.name, convert, floorCase.name), func(t *testing.T) {
					for mask := range 16 {
						cells := map[[3]int32]uint16{
							{x, y + 1, z}: falling,
							floor:         floorCase.state,
						}
						for i, pos := range neighbors {
							if mask&(1<<i) != 0 {
								cells[pos] = source
							} else {
								cells[pos] = nonSources[i]
							}
						}
						r := &fluidPourTestReader{convert: convert, cells: cells}
						want := newLiquidAt(r, x, y, z, airState, b)
						r.reads = nil
						got := downwardLiquidAt(r, x, y, z, falling, airState, b)
						if got != want {
							t.Errorf("mask %04b: destination fluid = %+v, want %+v", mask, got, want)
						}
						var wantReads [][3]int32
						if !convert {
							wantReads = [][3]int32{floor}
						} else {
							neighborReads := 4
							switch {
							case mask&3 == 3:
								neighborReads = 2
							case mask&7 == 0, bits.OnesCount(uint(mask&7)) == 2:
								neighborReads = 3
							}
							wantReads = append([][3]int32{floor}, neighbors[:neighborReads]...)
						}
						if !slices.Equal(r.reads, wantReads) {
							t.Errorf("mask %04b: read %v, want %v", mask, r.reads, wantReads)
						}
					}
				})
			}

			if fluid.kind == fluidWater {
				for _, wallCase := range []struct {
					name  string
					sides [4]uint16
					reads int
				}{
					{"walled source leaves one reachable", [4]uint16{walledSource, source, airState, airState}, 4},
					{"walled source delays second reachable", [4]uint16{walledSource, source, source, airState}, 3},
				} {
					t.Run(fmt.Sprintf("%s/conversion=%t/%s", fluid.name, convert, wallCase.name), func(t *testing.T) {
						cells := map[[3]int32]uint16{
							{x, y + 1, z}: falling,
							floor:         stoneState,
						}
						for i, pos := range neighbors {
							cells[pos] = wallCase.sides[i]
						}
						r := &fluidPourTestReader{convert: convert, cells: cells}
						want := newLiquidAt(r, x, y, z, airState, b)
						r.reads = nil
						got := downwardLiquidAt(r, x, y, z, falling, airState, b)
						if got != want {
							t.Errorf("destination fluid = %+v, want %+v", got, want)
						}
						wantReads := [][3]int32{floor}
						if convert {
							wantReads = append(wantReads, neighbors[:wallCase.reads]...)
						}
						if !slices.Equal(r.reads, wantReads) {
							t.Errorf("read %v, want %v", r.reads, wantReads)
						}
					})
				}
			}
		}
	}
}

func TestScheduledLiquidMatchesNewLiquid(t *testing.T) {
	const x, y, z = 8, 80, 8
	waterloggedBottomSlab, ok := registry.WithProps(registry.BlockOakSlab.DefaultState(),
		registry.PropValue{P: registry.PropType, V: "bottom"},
		registry.PropValue{P: registry.PropWaterlogged, V: "true"},
	)
	if !ok || fluidHolding(waterloggedBottomSlab).kind != fluidWater ||
		passWall(waterByLevel[8], 1, true, waterloggedBottomSlab) {
		t.Fatal("fixture must hold water behind a closed bottom face")
	}
	t.Run("missing feeder reads above once", func(t *testing.T) {
		above := [3]int32{x, y + 1, z}
		r := &fluidPourTestReader{convert: true, cells: map[[3]int32]uint16{
			{x - 1, y, z}: fluidStateAt(fluidWater, 0),
			{x, y - 1, z}: stoneState,
		}}
		got, _, sampled := scheduledLiquidAt(r, x, y, z, waterByLevel[8], true, fluidBehaviours[fluidWater])
		if want := (fluidState{kind: fluidWater, amount: 7}); got != want || sampled {
			t.Errorf("scheduled fluid = %+v, sampled %t, want %+v", got, sampled, want)
		}
		n := 0
		for _, pos := range r.reads {
			if pos == above {
				n++
			}
		}
		if n != 1 {
			t.Errorf("read the upper position %d times, want 1", n)
		}
	})
	for _, fluid := range []struct {
		name        string
		kind, other fluidKind
	}{
		{"water", fluidWater, fluidLava},
		{"lava", fluidLava, fluidWater},
	} {
		b := fluidBehaviours[fluid.kind]
		source := fluidStateAt(fluid.kind, 0)
		falling := fluidStateAt(fluid.kind, 8)
		type visit struct {
			name                            string
			y                               int32
			state, top, floor               uint16
			convert, sampleFloor, skipSides bool
		}
		cases := []visit{
			{"falling floor", y, falling, falling, falling, true, true, true},
			{"falling floor without conversion", y, falling, falling, falling, false, true, true},
			{"solid floor", y, falling, falling, stoneState, true, true, false},
			{"solid floor without conversion", y, falling, falling, stoneState, false, true, true},
			{"source floor", y, falling, falling, source, true, true, false},
			{"absent feeder", y, falling, airState, airState, true, false, false},
			{"different fluid above", y, falling, fluidStateAt(fluid.other, 0), airState, true, false, false},
			{"legacy falling level 9", y, fluidStateAt(fluid.kind, 9), falling, airState, true, true, true},
			{"nonfalling flow", y, fluidStateAt(fluid.kind, 1), falling, airState, true, false, false},
			{"upper bound", worldMinY + worldHeight, falling, falling, airState, true, false, false},
		}
		if fluid.kind == fluidWater {
			cases = append(cases, visit{"blocked feeder", y, falling, waterloggedBottomSlab, airState, true, false, false})
		}
		for _, tc := range cases {
			t.Run(fluid.name+"/"+tc.name, func(t *testing.T) {
				above, below := [3]int32{x, tc.y + 1, z}, [3]int32{x, tc.y - 1, z}
				r := &fluidPourTestReader{convert: tc.convert, cells: map[[3]int32]uint16{
					above: tc.top, below: tc.floor,
					{x, tc.y, z - 1}: source,
					{x + 1, tc.y, z}: source,
				}}
				want := newLiquidAt(r, x, tc.y, z, tc.state, b)
				r.reads = nil
				got, floor, sampled := scheduledLiquidAt(r, x, tc.y, z, tc.state, fluidHolding(tc.state).falling, b)
				if got != want {
					t.Errorf("scheduled fluid = %+v, want %+v", got, want)
				}
				if sampled != tc.sampleFloor || sampled && floor != tc.floor {
					t.Errorf("floor sample = %d, %t, want %d, %t", floor, sampled, tc.floor, tc.sampleFloor)
				}
				if tc.skipSides && !slices.Equal(r.reads, [][3]int32{above, below}) {
					t.Errorf("read %v, want only the feeder and floor", r.reads)
				}
			})
		}
	}
}

func TestPourSurroundedBySources(t *testing.T) {
	const x, y, z = 8, 80, 8
	for _, kind := range []fluidKind{fluidWater, fluidLava} {
		other := fluidLava
		if kind == fluidLava {
			other = fluidWater
		}
		for mask := range 16 {
			r := &fluidPourTestReader{cells: make(map[[3]int32]uint16)}
			neighbors := [4][3]int32{}
			nonSources := [4]uint16{airState, fluidStateAt(kind, 8), fluidStateAt(other, 0), fluidStateAt(kind, 1)}
			for i, d := range horizontal4 {
				pos := [3]int32{x + d[0], y, z + d[1]}
				neighbors[i] = pos
				if mask&(1<<i) != 0 {
					r.cells[pos] = fluidStateAt(kind, 0)
				} else if mask != 0 {
					r.cells[pos] = nonSources[i]
				}
			}
			want := bits.OnesCount(uint(mask)) >= 3
			if got := pourSurroundedBySources(r, x, y, z, kind); got != want {
				t.Errorf("fluid %d, mask %04b: surrounded = %t, want %t", kind, mask, got, want)
			}
			wantReads := 4
			firstThree := bits.OnesCount(uint(mask & 7))
			switch {
			case mask&3 == 0:
				wantReads = 2
			case firstThree == 1 || firstThree == 3:
				wantReads = 3
			}
			if !slices.Equal(r.reads, neighbors[:wantReads]) {
				t.Errorf("fluid %d, mask %04b: read %v, want %v", kind, mask, r.reads, neighbors[:wantReads])
			}
		}
	}
}

// vanilla: FlowingFluid.spread, WaterFluid.canBeReplacedWith, LavaFluid.canBeReplacedWith
func TestSpreadDownwardSameFluidBypass(t *testing.T) {
	t.Parallel()
	const x, y, z = 8, 80, 8
	waterloggedTopSlab, ok := registry.WithProps(registry.BlockOakSlab.DefaultState(),
		registry.PropValue{P: registry.PropType, V: "top"},
		registry.PropValue{P: registry.PropWaterlogged, V: "true"},
	)
	if !ok || fluidHolding(waterloggedTopSlab).kind != fluidWater || passWall(waterByLevel[8], 1, false, waterloggedTopSlab) {
		t.Fatal("waterlogged top slab must hold water and block the downward face")
	}
	sideChanges := func(state uint16) []BlockChange {
		out := make([]BlockChange, 0, len(horizontal4))
		for _, d := range horizontal4 {
			out = append(out, BlockChange{X: x + d[0], Y: y, Z: z + d[1], State: state})
		}
		return out
	}
	for _, tc := range []struct {
		name        string
		origin      uint16
		fs          fluidState
		below       uint16
		wantChanges []BlockChange
		wantEffects []Effect
	}{
		{
			name:   "water falling over falling",
			origin: waterByLevel[8],
			fs:     fluidHolding(waterByLevel[8]),
			below:  waterByLevel[8],
		},
		{
			name:   "lava falling over falling",
			origin: lavaByLevel[8],
			fs:     fluidHolding(lavaByLevel[8]),
			below:  lavaByLevel[8],
		},
		{
			name:        "water source over falling",
			origin:      waterByLevel[0],
			fs:          fluidHolding(waterByLevel[0]),
			below:       waterByLevel[8],
			wantChanges: sideChanges(waterByLevel[1]),
		},
		{
			name:        "lava source over falling",
			origin:      lavaByLevel[0],
			fs:          fluidHolding(lavaByLevel[0]),
			below:       lavaByLevel[8],
			wantChanges: sideChanges(lavaByLevel[2]),
		},
		{
			name:        "replaced water origin",
			origin:      airState,
			fs:          fluidHolding(waterByLevel[8]),
			below:       waterByLevel[8],
			wantChanges: []BlockChange{{X: x, Y: y - 1, Z: z, State: airState}},
		},
		{
			name:        "blocked downward face",
			origin:      waterByLevel[8],
			fs:          fluidHolding(waterByLevel[8]),
			below:       waterloggedTopSlab,
			wantChanges: sideChanges(waterByLevel[1]),
		},
		{
			name:        "lava pouring onto water",
			origin:      lavaByLevel[8],
			fs:          fluidHolding(lavaByLevel[8]),
			below:       waterByLevel[8],
			wantChanges: []BlockChange{{X: x, Y: y - 1, Z: z, State: stoneState, Reshaped: true}},
			wantEffects: []Effect{{LevelEvent: 1501, X: x, Y: y - 1, Z: z}},
		},
		{
			name:        "water pouring onto deep lava",
			origin:      waterByLevel[8],
			fs:          fluidHolding(waterByLevel[8]),
			below:       lavaByLevel[8],
			wantChanges: []BlockChange{{X: x, Y: y - 1, Z: z, State: waterByLevel[8]}},
			wantEffects: []Effect{{BreakDrop: lavaByLevel[8], X: x, Y: y - 1, Z: z}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := newTestWorld(t, NewFlatGenerator())
			t.Cleanup(func() { w.Close() })
			w.Acquire(ChunkPos{})
			w.SetBlock(x, y, z, tc.origin)
			w.SetBlock(x, y-1, z, tc.below)
			w.SetBlock(x, y-2, z, stoneState)
			p := NewPhysics(w)
			var changes []BlockChange
			p.spread(x, y, z, tc.origin, tc.fs, &changes)
			if !slices.Equal(changes, tc.wantChanges) {
				t.Errorf("changes = %+v, want %+v", changes, tc.wantChanges)
			}
			if !slices.EqualFunc(p.effects, tc.wantEffects, func(a, b Effect) bool {
				return a.LevelEvent == b.LevelEvent && a.BreakDrop == b.BreakDrop &&
					a.X == b.X && a.Y == b.Y && a.Z == b.Z &&
					a.SoundID == b.SoundID && a.CustomSound == b.CustomSound
			}) {
				t.Errorf("effects = %+v, want %+v", p.effects, tc.wantEffects)
			}
		})
	}
}
