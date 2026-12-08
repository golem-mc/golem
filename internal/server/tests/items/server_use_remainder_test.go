package items

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func TestEatingUsesTheStacksRemainder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, give string
		item       registry.Item
		count      int32
	}{
		{"override", `minecraft:apple[use_remainder={id:"minecraft:stick",count:2}] 1`, registry.ItemStick, 2},
		{"removed", `minecraft:mushroom_stew[!use_remainder]`, registry.ItemAir, 0},
		{"default", `minecraft:mushroom_stew`, registry.ItemBowl, 1},
		{"own consumable", `minecraft:mushroom_stew[consumable={}]`, registry.ItemBowl, 1},
		{"invalid creation", `minecraft:apple[use_remainder={id:"minecraft:stick",count:65}]`, registry.ItemAir, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, c := consumableWorld(t, tc.give)
			if !hotbar(srv) {
				t.Fatal("/give put nothing in the hotbar")
			}
			c.UseItemRightClicks(0)
			c.Settle()
			if !srv.Eating("Eater") {
				t.Fatal("using the food starts no meal")
			}
			servertest.RunTicks(t, srv, 35)
			got := srv.InventorySlot("Eater", player.HotbarSlot)
			if got.Count != tc.count || tc.count > 0 && registry.Item(got.ItemID) != tc.item {
				t.Fatalf("held after eating = %+v, want %d of %v", got, tc.count, tc.item)
			}
			if srv.Eating("Eater") {
				t.Fatal("meal did not finish")
			}
		})
	}
}

func TestUseRemainderGoesToInventoryOrDropsWithComponents(t *testing.T) {
	t.Parallel()
	for _, full := range []bool{false, true} {
		t.Run(map[bool]string{false: "inventory", true: "drop"}[full], func(t *testing.T) {
			srv, c := consumableWorld(t, `apple[use_remainder={id:"minecraft:stick",count:2,components:{"minecraft:custom_name":"Leftovers"}}] 2`)
			if full {
				for slot := player.MainSlot; slot < player.OffHandSlot; slot++ {
					if slot != player.HotbarSlot {
						srv.GiveSlot("Eater", slot, protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 64})
					}
				}
			}
			c.UseItemRightClicks(0)
			c.Settle()
			servertest.RunTicks(t, srv, 35)
			if got := srv.InventorySlot("Eater", player.HotbarSlot); registry.Item(got.ItemID) != registry.ItemApple || got.Count != 1 {
				t.Fatalf("remaining food = %+v", got)
			}
			got := srv.InventorySlot("Eater", player.HotbarSlot+1)
			if full {
				items := srv.ItemsInDimension(world.DimensionName)
				if len(items) != 1 {
					t.Fatalf("dropped remainders = %+v", items)
				}
				got = items[0].Stack
			}
			if registry.Item(got.ItemID) != registry.ItemStick || got.Count != 2 || got.CustomName == nil || got.CustomName.Plain() != "Leftovers" {
				t.Fatalf("extra remainder = %+v", got)
			}
		})
	}
}

func TestUsingTheLastItemLeavesItsRemainderInHand(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, item string
		want       registry.Item
	}{
		{"place stone", "stone", registry.ItemStick},
		{"fertilize", "bone_meal", registry.ItemStick},
		{"place powder snow", "powder_snow_bucket", registry.ItemStick},
		{"strip log", "powder_snow_bucket", registry.ItemBucket},
		{"throw snowball", "snowball", registry.ItemStick},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const name = "User"
			srv, connect := servertest.Start(t, servertest.SurvivalTestConfig(), servertest.OpsListing(t, name))
			c := connect().Join(name)
			var watcher *servertest.Client
			if tc.item == "snowball" {
				watcher = connect().Join("Watcher")
			}
			components := `use_remainder={id:"stick"}`
			if tc.name == "strip log" {
				components += `,block_transformer="minecraft:axe"`
			}
			giveHeld(t, srv, c, name, tc.item+"["+components+"]")
			servertest.HoldTicks(t, srv)
			c.Settle()
			switch tc.name {
			case "throw snowball":
				watcher.Settle()
				servertest.UseHeld(c, 0, 0)
			case "fertilize":
				srv.SetBlock(2, 63, 0, registry.BlockFarmland.DefaultState())
				srv.SetBlock(2, 64, 0, registry.BlockWheat.DefaultState())
				c.UseBlock(2, 64, 0)
			case "strip log":
				srv.SetBlock(2, 63, 0, registry.BlockOakLog.DefaultState())
				srv.SetBlock(2, 64, 0, registry.BlockStone.DefaultState())
				c.UseBlock(2, 63, 0)
			default:
				c.UseBlock(2, 63, 0)
			}
			updates := (&servertest.WindowedClient{Client: c}).CollectContainerSlots()
			if len(updates) != 1 || updates[0].Slot != player.HotbarSlot || registry.Item(updates[0].Stack.ItemID) != tc.want || updates[0].Stack.Count != 1 {
				t.Fatalf("slot updates after %s = %+v, want one update to one %v", tc.name, updates, tc.want)
			}
			if got := srv.InventorySlot(name, player.HotbarSlot); got.ItemID != int32(tc.want) || got.Count != 1 {
				t.Fatalf("hand after %s = %v x %d, want one %v", tc.name, registry.Item(got.ItemID), got.Count, tc.want)
			}
			if tc.name == "strip log" && registry.BlockOf(srv.BlockAt(2, 63, 0)) != registry.BlockStrippedOakLog {
				t.Error("log was not stripped")
			}
			if watcher != nil {
				got := servertest.EquipEntry(watcher.ExpectEquipment(c.PlayerEntityID), protocol.EquipMainHand)
				if registry.Item(got.ItemID) != tc.want || got.Count != 1 {
					t.Fatalf("first main-hand update = %v x %d, want one %v", registry.Item(got.ItemID), got.Count, tc.want)
				}
				watcher.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlayEntityEquipment))
			}
		})
	}
}
