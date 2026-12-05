package rules

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func TestFacingFromPlayer(t *testing.T) {
	cases := []struct {
		yaw    float32
		facing string
	}{
		{0, "north"},
		{44.9, "north"},
		{90, "east"},
		{180, "south"},
		{270, "west"},
		{315, "north"},
		{-90, "west"},
		{-1, "north"},
		{720.5, "north"},
	}
	for _, c := range cases {
		if got := facingFromPlayer(c.yaw); got != c.facing {
			t.Errorf("facingFromPlayer(%v) = %q, want %q", c.yaw, got, c.facing)
		}
	}
}

func TestHalfAndTypeFromFaceAndCursor(t *testing.T) {
	cases := []struct {
		face    int32
		cursorY float32
		half    string
	}{
		{protocol.FaceTop, 0, "bottom"},
		{protocol.FaceTop, 1, "bottom"},
		{protocol.FaceBottom, 0, "top"},
		{protocol.FaceBottom, 1, "top"},
		{protocol.FaceNorth, 0.3, "bottom"},
		{protocol.FaceNorth, 0.5, "bottom"},
		{protocol.FaceNorth, 0.5001, "top"},
		{protocol.FaceSouth, 0.9, "top"},
	}
	for _, c := range cases {
		if got := halfFromFace(c.face, c.cursorY); got != c.half {
			t.Errorf("halfFromFace(%d, %v) = %q, want %q", c.face, c.cursorY, got, c.half)
		}
		if got := typeFromCursor(c.face, c.cursorY); got != c.half {
			t.Errorf("typeFromCursor(%d, %v) = %q, want %q", c.face, c.cursorY, got, c.half)
		}
	}
}

func TestPlacementOverridesPickRealBlocksProperties(t *testing.T) {
	cases := []struct {
		name     string
		ctx      PlacementContext
		want     map[string]string
		excluded []string
	}{
		{
			name: "minecraft:oak_log",
			ctx:  PlacementContext{Face: protocol.FaceTop, Yaw: 180, CursorY: 0.2},
			want: map[string]string{"axis": "y"},
		},
		{
			name: "minecraft:oak_log",
			ctx:  PlacementContext{Face: protocol.FaceEast, Yaw: 180, CursorY: 0.2},
			want: map[string]string{"axis": "x"},
		},
		{

			name: "minecraft:piston",
			ctx:  PlacementContext{Face: protocol.FaceTop, Yaw: 90, CursorY: 0.2},
			want: map[string]string{"facing": "east"},
		},
		{

			name: "minecraft:furnace",
			ctx:  PlacementContext{Face: protocol.FaceTop, Yaw: 90, CursorY: 0.2},
			want: map[string]string{"facing": "east"},
		},
		{
			name: "minecraft:oak_slab",
			ctx:  PlacementContext{Face: protocol.FaceNorth, CursorY: 0.7},
			want: map[string]string{"type": "top"},
		},
		{
			name: "minecraft:oak_slab",
			ctx:  PlacementContext{Face: protocol.FaceTop, CursorY: 0.9},
			want: map[string]string{"type": "bottom"},
		},
		{

			name:     "minecraft:chest",
			ctx:      PlacementContext{Face: protocol.FaceNorth, Yaw: 0, CursorY: 0.7},
			want:     map[string]string{"facing": "north"},
			excluded: []string{"type"},
		},
		{

			name: "minecraft:oak_stairs",
			ctx:  PlacementContext{Face: protocol.FaceTop, Yaw: 0, CursorY: 0.2},
			want: map[string]string{"facing": "south", "half": "bottom"},
		},
		{
			name: "minecraft:oak_stairs",
			ctx:  PlacementContext{Face: protocol.FaceTop, Yaw: 180, CursorY: 0.2},
			want: map[string]string{"facing": "north", "half": "bottom"},
		},
	}
	for _, c := range cases {
		overrides := PlacementOverrides(blockNamed(c.name), c.ctx)
		got := overrideMap(overrides)
		for prop, want := range c.want {
			if got[prop] != want {
				t.Errorf("PlacementOverrides(%s, %+v)[%s] = %q, want %q",
					c.name, c.ctx, prop, got[prop], want)
			}
		}
		for _, prop := range c.excluded {
			if _, has := got[prop]; has {
				t.Errorf("PlacementOverrides(%s, %+v) set %s, want it left at its default",
					c.name, c.ctx, prop)
			}
		}
		if _, ok := registry.WithProps(blockNamed(c.name).DefaultState(), overrides...); !ok {
			t.Errorf("PlacementOverrides(%s, %+v) = %v, which no state carries", c.name, c.ctx, overrides)
		}
	}
}

func TestDoorStateWithHinge(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	door := defaultState(t, "minecraft:oak_door")
	slab, ok := registry.FindState("minecraft:oak_slab", map[string]string{"type": "double"})
	if !ok {
		t.Fatal("the block registry has no double oak slab")
	}
	piston, ok := registry.FindState("minecraft:piston", map[string]string{"facing": "up"})
	if !ok {
		t.Fatal("the block registry has no retracted piston")
	}
	mud, ok := registry.FindState("minecraft:mud", nil)
	if !ok {
		t.Fatal("the block registry has no mud")
	}
	grate, ok := registry.FindState("minecraft:copper_grate", nil)
	if !ok {
		t.Fatal("the block registry has no copper grate")
	}

	cases := []struct {
		name  string
		walls [][3]int32

		wallState uint16
		doors     [][3]int32
		ctx       PlacementContext
		want      string
	}{
		{
			name: "an open placement with a centred click takes the left",
			ctx:  PlacementContext{Face: protocol.FaceTop, Yaw: 0, CursorX: 0.5, CursorZ: 0.5},
			want: "left",
		},
		{
			name:  "a wall beside the lower half's left side tips the hinge left",
			walls: [][3]int32{{1, 64, 0}},
			ctx:   PlacementContext{Face: protocol.FaceTop, Yaw: 0, CursorX: 0.5, CursorZ: 0.5},
			want:  "left",
		},
		{
			name:  "a wall beside the upper half's left side tips the hinge left too",
			walls: [][3]int32{{1, 65, 0}},
			ctx:   PlacementContext{Face: protocol.FaceTop, Yaw: 0, CursorX: 0.5, CursorZ: 0.5},
			want:  "left",
		},
		{
			name:  "a wall on the right tips the hinge right",
			walls: [][3]int32{{-1, 64, 0}, {-1, 65, 0}},
			ctx:   PlacementContext{Face: protocol.FaceTop, Yaw: 0, CursorX: 0.5, CursorZ: 0.5},
			want:  "right",
		},
		{
			name:      "a double slab on the right tips the hinge right",
			walls:     [][3]int32{{-1, 64, 0}, {-1, 65, 0}},
			wallState: slab,
			ctx:       PlacementContext{Face: protocol.FaceTop, Yaw: 0, CursorX: 0.5, CursorZ: 0.5},
			want:      "right",
		},
		{
			name:      "a retracted piston on the right tips the hinge right",
			walls:     [][3]int32{{-1, 64, 0}, {-1, 65, 0}},
			wallState: piston,
			ctx:       PlacementContext{Face: protocol.FaceTop, Yaw: 0, CursorX: 0.5, CursorZ: 0.5},
			want:      "right",
		},
		{

			name:      "mud on the right leaves the hinge left",
			walls:     [][3]int32{{-1, 64, 0}, {-1, 65, 0}},
			wallState: mud,
			ctx:       PlacementContext{Face: protocol.FaceTop, Yaw: 0, CursorX: 0.5, CursorZ: 0.5},
			want:      "left",
		},
		{

			name:      "a copper grate on the right tips the hinge right",
			walls:     [][3]int32{{-1, 64, 0}, {-1, 65, 0}},
			wallState: grate,
			ctx:       PlacementContext{Face: protocol.FaceTop, Yaw: 0, CursorX: 0.5, CursorZ: 0.5},
			want:      "right",
		},
		{
			name:  "walls on both sides leave the click to decide",
			walls: [][3]int32{{-1, 64, 0}, {-1, 65, 0}, {1, 64, 0}, {1, 65, 0}},
			ctx:   PlacementContext{Face: protocol.FaceTop, Yaw: 0, CursorX: 0.8, CursorZ: 0.5},
			want:  "left",
		},
		{
			name:  "a door on the left makes the pair's mirror",
			doors: [][3]int32{{1, 64, 0}},
			ctx:   PlacementContext{Face: protocol.FaceTop, Yaw: 0, CursorX: 0.5, CursorZ: 0.5},
			want:  "right",
		},
		{

			name:  "a door on the right makes the pair's mirror",
			doors: [][3]int32{{-1, 64, 0}},
			ctx:   PlacementContext{Face: protocol.FaceTop, Yaw: 0, CursorX: 0.2, CursorZ: 0.5},
			want:  "left",
		},
		{
			name:  "doors on both sides leave the click to decide",
			doors: [][3]int32{{-1, 64, 0}, {1, 64, 0}},
			ctx:   PlacementContext{Face: protocol.FaceTop, Yaw: 0, CursorX: 0.5, CursorZ: 0.5},
			want:  "left",
		},
		{

			name: "a click on the south look's west half is a right hinge",
			ctx:  PlacementContext{Face: protocol.FaceTop, Yaw: 0, CursorX: 0.2, CursorZ: 0.5},
			want: "right",
		},
		{
			name: "a click on the north look's east half is a right hinge",
			ctx:  PlacementContext{Face: protocol.FaceTop, Yaw: 180, CursorX: 0.8, CursorZ: 0.5},
			want: "right",
		},
		{
			name: "a click on the east look's south half is a right hinge",
			ctx:  PlacementContext{Face: protocol.FaceTop, Yaw: 270, CursorX: 0.5, CursorZ: 0.8},
			want: "right",
		},
		{
			name: "a click on the west look's north half is a right hinge",
			ctx:  PlacementContext{Face: protocol.FaceTop, Yaw: 90, CursorX: 0.5, CursorZ: 0.2},
			want: "right",
		},
		{

			name: "a wall-face click reads the cursor off the face's block",
			ctx:  PlacementContext{Face: protocol.FaceNorth, Yaw: 90, CursorX: 0.5, CursorZ: 0},
			want: "left",
		},
		{
			name: "a click that replaced its target reads the cursor as it is",
			ctx:  PlacementContext{Face: protocol.FaceNorth, Yaw: 90, CursorX: 0.5, CursorZ: 0, ReplacingClickedOn: true},
			want: "right",
		},
	}
	for _, c := range cases {
		w := testWorld{}
		wall := stone
		if c.wallState != 0 {
			wall = c.wallState
		}
		for _, p := range c.walls {
			w.set(p[0], p[1], p[2], wall)
		}
		for _, p := range c.doors {
			w.set(p[0], p[1], p[2], door)
		}
		state, ok := DoorStateWithHinge(w, door, c.ctx, 0, 64, 0)
		if !ok {
			t.Errorf("%s: no state came back", c.name)
			continue
		}
		_, props, _ := registry.BlockStateName(state)
		if got := registry.ParseStateProps(props)["hinge"]; got != c.want {
			t.Errorf("%s: hinge = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestWaterloggedForPlacement(t *testing.T) {
	state := func(name string, props map[string]string) uint16 {
		t.Helper()
		s, ok := registry.FindState(name, props)
		if !ok {
			t.Fatalf("the block registry has no %s with %v", name, props)
		}
		return s
	}
	water := func(level string) uint16 {
		return state("minecraft:water", map[string]string{"level": level})
	}
	cases := []struct {
		what string
		name string
		cell uint16
		want map[string]string
		ok   bool
	}{
		{"a fence in a source is waterlogged", "minecraft:oak_fence", water("0"), map[string]string{"waterlogged": "true"}, true},
		{"a fence in flowing water stays dry", "minecraft:oak_fence", water("1"), map[string]string{"waterlogged": "false"}, true},
		{"a fence in falling water stays dry", "minecraft:oak_fence", water("8"), map[string]string{"waterlogged": "false"}, true},
		{"a coral in a source is waterlogged", "minecraft:tube_coral", water("0"), map[string]string{"waterlogged": "true"}, true},
		{"a coral in flowing water stays dry", "minecraft:tube_coral", water("1"), map[string]string{"waterlogged": "false"}, true},
		{"a coral in falling water is waterlogged", "minecraft:tube_coral", water("8"), map[string]string{"waterlogged": "true"}, true},
		{"a coral in falling water at level 9 is waterlogged", "minecraft:tube_coral", water("9"), map[string]string{"waterlogged": "true"}, true},
		{"a coral in falling water at level 15 is waterlogged", "minecraft:tube_coral", water("15"), map[string]string{"waterlogged": "true"}, true},
		{"a coral on dry land stays dry", "minecraft:tube_coral", 0, map[string]string{"waterlogged": "false"}, true},
		{"a coral wall fan in falling water is waterlogged", "minecraft:tube_coral_wall_fan", water("8"), map[string]string{"waterlogged": "true"}, true},
		{"a dead coral wall fan in flowing water stays dry", "minecraft:dead_horn_coral_wall_fan", water("3"), map[string]string{"waterlogged": "false"}, true},
		{"a conduit in falling water is waterlogged", "minecraft:conduit", water("8"), map[string]string{"waterlogged": "true"}, true},
		{"a conduit in falling water at level 15 is waterlogged", "minecraft:conduit", water("15"), map[string]string{"waterlogged": "true"}, true},
		{"a campfire in a source is unlit", "minecraft:campfire", water("0"), map[string]string{"waterlogged": "true", "lit": "false"}, true},
		{"a campfire in flowing water stays lit", "minecraft:campfire", water("1"), map[string]string{"waterlogged": "false", "lit": "true"}, true},
		{"a light in a source stays dry", "minecraft:light", water("0"), nil, false},
		{"a block without the property is refused", "minecraft:stone", water("0"), nil, false},
		{"a slab doubling onto itself keeps the stacking state", "minecraft:oak_slab",
			state("minecraft:oak_slab", map[string]string{"type": "bottom", "waterlogged": "true"}), nil, false},
		{"a candle stacking onto itself keeps the stacking state", "minecraft:candle",
			state("minecraft:candle", map[string]string{"candles": "1", "lit": "false", "waterlogged": "true"}), nil, false},
		{"a sea pickle stacking onto itself keeps the stacking state", "minecraft:sea_pickle",
			state("minecraft:sea_pickle", map[string]string{"pickles": "1", "waterlogged": "true"}), nil, false},
	}
	for _, c := range cases {
		w := testWorld{}
		w.set(0, 64, 0, c.cell)
		placed := defaultState(t, c.name)
		got, ok := WaterloggedForPlacement(w, blockNamed(c.name), placed, 0, 64, 0)
		if ok != c.ok {
			t.Errorf("%s: ok = %v, want %v", c.what, ok, c.ok)
			continue
		}
		if !c.ok {
			continue
		}
		_, raw, _ := registry.BlockStateName(got)
		props := registry.ParseStateProps(raw)
		for prop, want := range c.want {
			if props[prop] != want {
				t.Errorf("%s: %s = %q, want %q", c.what, prop, props[prop], want)
			}
		}
	}
}

func TestBlockStateFromItemComponent(t *testing.T) {
	state := func(name string, props map[string]string) uint16 {
		t.Helper()
		s, ok := registry.FindState(name, props)
		if !ok {
			t.Fatalf("the block registry has no %s with %v", name, props)
		}
		return s
	}
	lights := func(level string) uint16 {
		return state("minecraft:light", map[string]string{"level": level})
	}
	placed := lights("15")
	oriented := state("minecraft:furnace", map[string]string{"facing": "north"})
	cases := []struct {
		what   string
		name   string
		placed uint16
		props  map[string]string
		want   uint16
	}{
		{"a light takes the level the stack names", "minecraft:light",
			placed, map[string]string{"level": "5"}, lights("5")},
		{"a light takes level zero", "minecraft:light",
			placed, map[string]string{"level": "0"}, lights("0")},
		{"a light takes the waterlogged the stack names", "minecraft:light",
			placed, map[string]string{"level": "5", "waterlogged": "true"},
			state("minecraft:light", map[string]string{"level": "5", "waterlogged": "true"})},
		{"a value the level does not take is passed by", "minecraft:light",
			placed, map[string]string{"level": "16"}, placed},
		{"a property the light does not carry is passed by", "minecraft:light",
			placed, map[string]string{"snowy": "true"}, placed},
		{"the valid property applies around the invalid one", "minecraft:light",
			placed, map[string]string{"level": "5", "snowy": "true"}, lights("5")},
		{"a block with no properties answers nothing", "minecraft:stone",
			state("minecraft:stone", nil),
			map[string]string{"level": "5", "facing": "north"}, state("minecraft:stone", nil)},
		{"an oriented state is what the properties land on", "minecraft:furnace",
			oriented, map[string]string{"facing": "east"},
			state("minecraft:furnace", map[string]string{"facing": "east"})},
		{"a facing the light does not carry is passed by", "minecraft:light",
			placed, map[string]string{"facing": "east"}, placed},
		{"empty properties leave the placement's state", "minecraft:light",
			placed, nil, placed},
	}
	for _, c := range cases {
		if got := BlockStateFromItemComponent(c.placed, c.props); got != c.want {
			t.Errorf("%s: state = %d, want %d", c.what, got, c.want)
		}
	}
}

func overrideMap(pvs []registry.PropValue) map[string]string {
	m := map[string]string{}
	for _, pv := range pvs {
		m[pv.P.Name()] = pv.V
	}
	return m
}
