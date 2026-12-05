package growth

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func bambooSaplingGrew(srv *server.Server, x, y, z int32) bool {
	for range 500 {
		if name, _, _ := registry.BlockStateName(srv.BlockAt(x, y, z)); name != "minecraft:bamboo_sapling" {
			return true
		}
		srv.TickRandomTicks(1)
	}
	return false
}

func TestBambooSaplingGrowsOnRandomTicks(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Gardener", servertest.OpsListing(t, "Gardener"))

	srv.StopTick()
	servertest.SeedPhysics(t, srv, servertest.CropsSeed)
	srv.SetGameRuleValue(world.RuleRandomTickSpeed.String(), servertest.GrowthTickSpeed)

	servertest.SetFarmBlock(t, c, srv, 5, 63, 0, "minecraft:grass_block", nil)
	servertest.SetFarmBlock(t, c, srv, 5, 64, 0, "minecraft:bamboo_sapling", nil)

	if !bambooSaplingGrew(srv, 5, 64, 0) {
		t.Fatal("the sapling never grew under the raised dice")
	}

	if name, props := servertest.StateProps(srv.BlockAt(5, 64, 0)); name != "minecraft:bamboo" || props["leaves"] != "none" {
		t.Errorf("the sapling stands as %s %v, want the bamboo it became", name, props)
	}
	if name, props := servertest.StateProps(srv.BlockAt(5, 65, 0)); name != "minecraft:bamboo" || props["leaves"] != "small" {
		t.Errorf("above the sapling stands %s %v, want a bamboo with small leaves", name, props)
	}

	servertest.AwaitBlockEventually(t, c, 5, 64, 0, servertest.CropsStateOf(t, "minecraft:bamboo", nil))
}

func TestBambooStalkGrowsOnRandomTicks(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Gardener", servertest.OpsListing(t, "Gardener"))

	srv.StopTick()
	servertest.SeedPhysics(t, srv, servertest.CropsSeed)
	srv.SetGameRuleValue(world.RuleRandomTickSpeed.String(), servertest.GrowthTickSpeed)

	servertest.SetFarmBlock(t, c, srv, 5, 63, 0, "minecraft:grass_block", nil)
	servertest.SetFarmBlock(t, c, srv, 5, 64, 0, "minecraft:bamboo",
		map[string]string{"age": "0", "leaves": "none", "stage": "0"})

	grown := false
	for range 500 {
		if name, _, _ := registry.BlockStateName(srv.BlockAt(5, 65, 0)); name == "minecraft:bamboo" {
			grown = true
			break
		}
		srv.TickRandomTicks(1)
	}
	if !grown {
		t.Fatal("the stalk never grew a cell under the raised dice")
	}

	if name, props := servertest.StateProps(srv.BlockAt(5, 65, 0)); name != "minecraft:bamboo" ||
		props["age"] != "0" || props["leaves"] != "small" || props["stage"] != "0" {
		t.Errorf("above the stalk stands %s %v, want a young bamboo with small leaves", name, props)
	}

	servertest.AwaitBlockEventually(t, c, 5, 65, 0,
		servertest.CropsStateOf(t, "minecraft:bamboo", map[string]string{"age": "0", "leaves": "small", "stage": "0"}))
}
