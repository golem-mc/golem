package rules

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func TestVinePlacementState(t *testing.T) {
	stone := registry.BlockStates["minecraft:stone"]
	eastVine, _ := registry.FindState("minecraft:vine", map[string]string{"east": "true"})

	w := testWorld{}
	w.set(1, 0, 0, stone)
	ctx := PlacementContext{Face: protocol.FaceWest}
	if got, ok := VinePlacementState(w, ctx, 0, 0, 0); !ok || got != eastVine {
		t.Errorf("vine against an east wall = %d, %v; want %d", got, ok, eastVine)
	}

	leafWall := testWorld{}
	leaves, _ := registry.FindState("minecraft:jungle_leaves", map[string]string{"persistent": "true"})
	leafWall.set(1, 0, 0, leaves)
	if got, ok := VinePlacementState(leafWall, ctx, 0, 0, 0); !ok || got != eastVine {
		t.Errorf("vine against leaves = %d, %v; want %d", got, ok, eastVine)
	}

	if _, ok := VinePlacementState(testWorld{}, ctx, 0, 0, 0); ok {
		t.Error("a vine in the open was placed")
	}

	w.set(0, 0, 0, eastVine)
	clicked := PlacementContext{Face: protocol.FaceWest, ReplacingClickedOn: true}
	if got, ok := VinePlacementState(w, clicked, 0, 0, 0); !ok || got != eastVine {
		t.Errorf("vine on a vine with no free wall = %d, %v; want it unchanged", got, ok)
	}

	w.set(0, 0, -1, stone)
	both, _ := registry.FindState("minecraft:vine", map[string]string{"east": "true", "north": "true"})
	if got, ok := VinePlacementState(w, clicked, 0, 0, 0); !ok || got != both {
		t.Errorf("vine on a vine beside a north wall = %d, %v; want %d", got, ok, both)
	}
}
