package rules

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

type testWorld map[[3]int32]uint16

func (w testWorld) BlockAt(x, y, z int32) uint16 { return w[[3]int32{x, y, z}] }

func (w testWorld) set(x, y, z int32, state uint16) {
	w[[3]int32{x, y, z}] = state
}

func defaultState(t *testing.T, name string) uint16 {
	t.Helper()
	state, ok := registry.FindState(name, nil)
	if !ok {
		t.Fatalf("the block registry has no %s", name)
	}
	return state
}

func TestAFenceConnectsToOneKindOfNeighbourAndNotAnother(t *testing.T) {
	fence := defaultState(t, "minecraft:oak_fence")
	bars := defaultState(t, "minecraft:iron_bars")
	grass := defaultState(t, "minecraft:short_grass")

	w := testWorld{}
	w.set(1, 0, 0, fence)
	w.set(0, 0, 1, grass)
	w.set(0, 0, -1, bars)
	north, south, east, west := CrossConnections(w, registry.BlockOakFence, 0, 0, 0)
	if !east {
		t.Error("east = false, want the fence connected to the oak fence there")
	}
	if north {
		t.Error("north = true, want no connection toward iron bars")
	}
	if south {
		t.Error("south = true, want no connection toward grass")
	}
	if west {
		t.Error("west = true, want no connection where nothing stands")
	}

	w = testWorld{}
	w.set(0, 0, -1, bars)
	north, _, _, _ = CrossConnections(w, registry.BlockIronBars, 0, 0, 0)
	if !north {
		t.Error("north = false, want the bars connected to the bars there")
	}
}

func stateProps(t *testing.T, state uint16) map[string]string {
	t.Helper()
	_, props, ok := registry.BlockStateName(state)
	if !ok {
		t.Fatalf("the block registry has no state %d", state)
	}
	return registry.ParseStateProps(props)
}
