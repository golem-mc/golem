package rules

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

func TestAWallStateFollowsWhatStandsAroundIt(t *testing.T) {
	const name = "minecraft:cobblestone_wall"

	w := testWorld{}

	w.set(0, 0, -1, defaultState(t, name))
	w.set(0, 0, 1, defaultState(t, name))

	state := registry.WallStateFromConnections(registry.BlockCobblestoneWall, true, true, false, false, airState)
	props := stateProps(t, state)
	want := map[string]string{"north": "low", "south": "low", "east": "none", "west": "none", "up": "false"}
	for prop, v := range want {
		if props[prop] != v {
			t.Errorf("wall under air: %s = %q, want %q", prop, props[prop], v)
		}
	}

	state = registry.WallStateFromConnections(registry.BlockCobblestoneWall, true, true, false, false, defaultState(t, "minecraft:stone"))
	props = stateProps(t, state)
	if props["north"] != "tall" || props["south"] != "tall" {
		t.Errorf("wall under stone: north = %q, south = %q, want tall tall",
			props["north"], props["south"])
	}
	if props["up"] != "false" {
		t.Errorf("wall under stone: up = %q, want false, the tall arms covering it", props["up"])
	}

	postAbove, ok := registry.FindState(name, map[string]string{"up": "true"})
	if !ok {
		t.Fatal("the block registry has no cobblestone wall post state")
	}
	state = registry.WallStateFromConnections(registry.BlockCobblestoneWall, true, true, false, false, postAbove)
	props = stateProps(t, state)
	if props["up"] != "true" {
		t.Errorf("wall under a wall's post: up = %q, want true", props["up"])
	}
	if props["north"] != "low" {
		t.Errorf("wall under a wall's post: north = %q, want low, the wall above covering nothing", props["north"])
	}

	state = registry.WallStateFromConnections(registry.BlockCobblestoneWall, true, true, false, false, defaultState(t, "minecraft:torch"))
	props = stateProps(t, state)
	if props["up"] != "true" {
		t.Errorf("wall under a torch: up = %q, want true", props["up"])
	}
	if props["north"] != "low" {
		t.Errorf("wall under a torch: north = %q, want low, a torch covering nothing", props["north"])
	}
}
