package growth

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
)

func TestCopperOxidizesOnRandomTicks(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Camper", servertest.OpsListing(t, "Camper"))

	srv.StopTick()
	servertest.SeedPhysics(t, srv, servertest.CropsSeed)
	srv.SetGameRuleValue(world.RuleRandomTickSpeed.String(), servertest.CropsTickSpeed)

	servertest.SetFarmBlock(t, c, srv, 5, 64, 0, "minecraft:copper_block", nil)
	servertest.SetFarmBlock(t, c, srv, 7, 64, 0, "minecraft:waxed_copper_block", nil)

	var weathered string
	for range 200 {
		srv.TickRandomTicks(100)
		if w := servertest.CropsNameOf(t, srv.BlockAt(7, 64, 0)); w != "minecraft:waxed_copper_block" {
			t.Fatalf("the waxed twin weathered to %s, want it staying waxed", w)
		}
		if name := servertest.CropsNameOf(t, srv.BlockAt(5, 64, 0)); name != "minecraft:copper_block" {
			weathered = name
			break
		}
	}
	if weathered == "" {
		t.Fatal("20000 random tick passes never weathered the copper block")
	}
	if weathered != "minecraft:exposed_copper" {
		t.Errorf("the copper block's first stage was %s, want minecraft:exposed_copper", weathered)
	}
}
