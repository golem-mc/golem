package entities

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: CactusBlock.entityInside, VehicleEntity.hurtServer, ExperienceOrb.hurtServer
func TestCactusDestroysBodies(t *testing.T) {
	tests := []struct {
		kind, drop string
	}{
		{"experience_orb", ""},
		{"oak_boat", "oak_boat"},
		{"oak_chest_boat", "oak_chest_boat"},
		{"minecart", "minecart"},
		{"chest_minecart", "chest_minecart"},
	}
	for _, tc := range tests {
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Prick", servertest.OpsListing(t, "Prick"))
			servertest.HoldTicks(t, srv)
			c.Settle()
			srv.SetBlock(4, 63, 4, registry.MustState("minecraft:sand", nil))
			srv.SetBlock(4, 64, 4, registry.MustState("minecraft:cactus", nil))
			srv.RunRconLine("summon minecraft:" + tc.kind + " 4.5 65.1 4.5 {Tags:[\"body\"]}")
			exists := func() bool {
				got := srv.RunRconLine("execute if entity @e[tag=body]")
				return len(got) == 1 && !strings.Contains(got[0].Plain(), "Test failed")
			}
			servertest.RunTicks(t, srv, 3)
			if !exists() {
				t.Fatalf("%s gone after 3 ticks", tc.kind)
			}
			servertest.RunTicks(t, srv, 7)
			if exists() {
				t.Fatalf("%s still there after 10 ticks", tc.kind)
			}
			if tc.drop != "" {
				got := srv.RunRconLine("execute if entity @e[type=item,nbt={Item:{id:\"minecraft:" + tc.drop + "\"}}]")
				if len(got) != 1 || strings.Contains(got[0].Plain(), "Test failed") {
					t.Errorf("no %s item dropped: %v", tc.drop, got)
				}
			}
		})
	}
}
