package commands

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestPlaceInlineFixedPlacementAndHeightProviders(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelType = "minecraft:flat"
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)

	height := func(provider string) string {
		return fmt.Sprintf(`{type:"minecraft:height_range",height:%s}`, provider)
	}
	tests := []struct {
		name, mod string
		x, z      int32
		glass     [][3]int32
		clear     [][3]int32
	}{
		{"fixed", `{type:"minecraft:fixed_placement",positions:[[1,-58,1],[3,-57,1],[21,-56,1]]}`, 1, 1,
			[][3]int32{{1, -58, 1}, {3, -57, 1}}, [][3]int32{{21, -56, 1}}},
		{"constant absolute", height(`{type:"minecraft:constant",value:{absolute:-50}}`), 1, 3, [][3]int32{{1, -50, 3}}, nil},
		{"constant above_bottom", height(`{type:"minecraft:constant",value:{above_bottom:8}}`), 1, 5, [][3]int32{{1, -56, 5}}, nil},
		{"bare anchor", height(`{absolute:-52}`), 1, 7, [][3]int32{{1, -52, 7}}, nil},
		{"biased_to_bottom", height(`{type:"minecraft:biased_to_bottom",min_inclusive:{absolute:-50},max_inclusive:{absolute:-50}}`), 1, 9, [][3]int32{{1, -50, 9}}, nil},
		{"very_biased_to_bottom", height(`{type:"minecraft:very_biased_to_bottom",min_inclusive:{absolute:-49},max_inclusive:{absolute:-49},inner:4}`), 1, 11, [][3]int32{{1, -49, 11}}, nil},
		{"trapezoid plateau", height(`{type:"minecraft:trapezoid",min_inclusive:{absolute:-48},max_inclusive:{absolute:-48},plateau:3}`), 1, 13, [][3]int32{{1, -48, 13}}, nil},
		{"weighted_list", height(`{type:"minecraft:weighted_list",distribution:[{data:{absolute:-47},weight:1}]}`), 1, 15, [][3]int32{{1, -47, 15}}, nil},
	}
	for _, tc := range tests {
		c.ChatCommand(fmt.Sprintf(`place feature {type:"minecraft:sequence",features:[{feature:{type:"minecraft:simple_block",to_place:{id:"minecraft:glass"}},placement:[%s]}]} %d -60 %d`, tc.mod, tc.x, tc.z))
		c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
		for _, p := range tc.glass {
			if got := registry.BlockOf(srv.BlockAt(p[0], p[1], p[2])); got != registry.BlockGlass {
				t.Errorf("%s: block at %v is %s, want glass", tc.name, p, got.Name())
			}
		}
		for _, p := range tc.clear {
			if got := registry.BlockOf(srv.BlockAt(p[0], p[1], p[2])); got == registry.BlockGlass {
				t.Errorf("%s: glass placed at %v in another chunk", tc.name, p)
			}
		}
	}
}
