package growth

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

const leafSeed = int64(9)

func leafStateProps(t *testing.T, state uint16) map[string]string {
	t.Helper()
	_, props, ok := registry.BlockStateName(state)
	if !ok || !registry.BlockOf(state).IsLeaves() {
		t.Fatalf("block state %d is not a leaf", state)
	}
	return registry.ParseStateProps(props)
}

func setLeafBlock(t *testing.T, c *servertest.Client, x, y, z int32, overrides map[string]string) uint16 {
	t.Helper()
	state, ok := registry.FindState("minecraft:oak_leaves", overrides)
	if !ok {
		t.Fatalf("the registry has no oak leaves with %v", overrides)
	}
	word := "oak_leaves"
	if len(overrides) > 0 {
		word += "["
		first := true
		for k, v := range overrides {
			if !first {
				word += ","
			}
			word += k + "=" + v
			first = false
		}
		word += "]"
	}
	c.ChatCommand("setblock " + strconv.FormatInt(int64(x), 10) + " " +
		strconv.FormatInt(int64(y), 10) + " " + strconv.FormatInt(int64(z), 10) + " " + word)
	servertest.AwaitBlockUpdate(t, c, x, y, z, state)
	return state
}

func giveLeaves(t *testing.T, c *servertest.Client) {
	t.Helper()
	leafID, ok := registry.ItemID("minecraft:oak_leaves")
	if !ok {
		t.Fatal("the item registry has no oak leaves")
	}
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: leafID, Count: 1})
}

func TestPlacingLeavesMarksThemPersistent(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Camper", servertest.OpsListing(t, "Camper"))

	servertest.Setblock(t, c, 7, 64, 0, "oak_log")

	giveLeaves(t, c)

	c.PlaceBlock(6, 63, 0, protocol.FaceTop)
	c.ExpectBlockAck()
	props := leafStateProps(t, srv.BlockAt(6, 64, 0))
	if props["persistent"] != "true" {
		t.Errorf("the leaf beside the log is persistent=%s, want true", props["persistent"])
	}
	if props["distance"] != "1" {
		t.Errorf("the leaf beside the log stands at distance=%s, want 1", props["distance"])
	}

	c.PlaceBlock(5, 63, 0, protocol.FaceTop)
	c.ExpectBlockAck()
	props = leafStateProps(t, srv.BlockAt(5, 64, 0))
	if props["persistent"] != "true" {
		t.Errorf("the leaf beside the leaf is persistent=%s, want true", props["persistent"])
	}
	if props["distance"] != "2" {
		t.Errorf("the leaf beside the leaf stands at distance=%s, want 2", props["distance"])
	}

	c.PlaceBlock(3, 63, 0, protocol.FaceTop)
	c.ExpectBlockAck()
	props = leafStateProps(t, srv.BlockAt(3, 64, 0))
	if props["persistent"] != "true" {
		t.Errorf("the leaf in the open is persistent=%s, want true", props["persistent"])
	}
	if props["distance"] != "7" {
		t.Errorf("the leaf in the open stands at distance=%s, want 7", props["distance"])
	}
}

func TestDecayingLeafDropsItsLoot(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Camper", servertest.OpsListing(t, "Camper"))

	srv.StopTick()
	servertest.SeedPhysics(t, srv, leafSeed)

	leaf := setLeafBlock(t, c, 5, 64, 0, map[string]string{"persistent": "false"})
	if props := leafStateProps(t, leaf); props["distance"] != "7" {
		t.Fatalf("the registry's non-persistent oak leaf stands at distance=%s, want 7", props["distance"])
	}

	srv.LootSequenceSeed("minecraft:blocks/oak_leaves", 123)

	srv.TickRandomTicks(20000)

	if got := srv.BlockAt(5, 64, 0); got != 0 {
		t.Fatalf("the leaf after the passes = %d, want 0 (air)", got)
	}
	got := c.ExpectBlockUpdate()
	if got.X != 5 || got.Y != 64 || got.Z != 0 {
		t.Errorf("block update at (%d, %d, %d), want (5, 64, 0)", got.X, got.Y, got.Z)
	}
	if got.State != 0 {
		t.Errorf("block state after the decay = %d, want 0 (air)", got.State)
	}

	var drops []protocol.ItemStack
	servertest.CollectDropsTicks(c, srv, 0, func(stack protocol.ItemStack) bool {
		drops = append(drops, stack)
		return false
	})
	if len(drops) != 1 {
		t.Fatalf("the decay laid down %d drops, want 1", len(drops))
	}
	name, _ := registry.ItemName(drops[0].ItemID)
	if name != "minecraft:oak_sapling" {
		t.Errorf("the decay dropped %s, want minecraft:oak_sapling", name)
	}
	if drops[0].Count != 1 {
		t.Errorf("the decay dropped %d saplings, want 1", drops[0].Count)
	}
}

func TestWaterloggedLeafUpdatesItsDistanceAndDecays(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Camper", servertest.OpsListing(t, "Camper"))

	srv.StopTick()
	srv.SetPhysicsSeed(leafSeed)

	servertest.Setblock(t, c, 6, 64, 0, "oak_log")
	leaf := setLeafBlock(t, c, 5, 64, 0, map[string]string{
		"distance": "1", "persistent": "false", "waterlogged": "true",
	})
	if props := leafStateProps(t, leaf); props["waterlogged"] != "true" {
		t.Fatalf("the leaf is waterlogged=%s, want true", props["waterlogged"])
	}

	servertest.Setblock(t, c, 6, 64, 0, "air")
	srv.TickPhysics(6)
	props := leafStateProps(t, srv.BlockAt(5, 64, 0))
	if props["distance"] != "7" {
		t.Fatalf("the waterlogged leaf stands at distance=%s after the log went, want 7", props["distance"])
	}
	if props["waterlogged"] != "true" {
		t.Errorf("the leaf is waterlogged=%s, want true", props["waterlogged"])
	}

	srv.TickRandomTicks(20000)
	name, _, ok := registry.BlockStateName(srv.BlockAt(5, 64, 0))
	if !ok || name != "minecraft:water" {
		t.Fatalf("the decayed waterlogged leaf became %q, want minecraft:water", name)
	}
}
