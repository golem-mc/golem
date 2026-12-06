package entities

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestLivingBodiesTriggerTheBlockTheyStandOnOrFallOnto(t *testing.T) {
	t.Parallel()
	cracked := func(state uint16) bool { return registry.StateValue(state, registry.PropEggs) != "4" }
	for _, tc := range []struct {
		name   string
		state  uint16
		summon string
		count  int
		done   func(state uint16) bool
	}{
		{"mannequin lights ore", registry.MustState("minecraft:redstone_ore", nil), "mannequin %d.5 65 4.5", 1, registry.StateLit},
		{"mannequin tramples farmland", registry.MustState("minecraft:farmland", nil), "mannequin %d.5 68 4.5", 1,
			func(state uint16) bool { return registry.BlockOf(state) == registry.BlockDirt }},
		{"mannequin cracks eggs", registry.MustState("minecraft:turtle_egg", map[string]string{"eggs": "4"}), "mannequin %d.5 68 4.5", 16, cracked},
		{"armor stand cracks eggs", registry.MustState("minecraft:turtle_egg", map[string]string{"eggs": "4"}), "armor_stand %d.5 68 4.5", 16, cracked},
		{"burning mannequin melts snow", registry.MustState("minecraft:powder_snow", nil), "mannequin %d.5 64 4.5 {Fire:200s}", 1,
			func(state uint16) bool { return registry.BlockOf(state) != registry.BlockPowderSnow }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.BlockTestConfig()
			cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
			srv, _ := servertest.Join(t, cfg, "Actor")
			x0 := int32(4)
			if tc.count > 1 {
				x0 = 0
			}
			for i := range int32(tc.count) {
				srv.SetBlock(x0+i, 64, 4, tc.state)
			}
			servertest.HoldTicks(t, srv)
			for i := range int32(tc.count) {
				srv.RunRconLine("summon minecraft:" + fmt.Sprintf(tc.summon, x0+i))
			}
			servertest.UntilTicks(t, srv, 40, "the block reacts", func() bool {
				for i := range int32(tc.count) {
					if tc.done(srv.BlockAt(x0+i, 64, 4)) {
						return true
					}
				}
				return false
			})
		})
	}
}
