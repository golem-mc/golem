package plugins_test

import (
	"slices"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

func blockScene(t *testing.T, held string, stone bool, listen func(plugin.Server)) (*server.Server, plugin.Server, *servertest.Client) {
	t.Helper()
	return blockSceneWith(t, servertest.SurvivalTestConfig(), held, stone, listen)
}

func blockSceneWith(t *testing.T, cfg *config.Config, held string, stone bool, listen func(plugin.Server)) (*server.Server, plugin.Server, *servertest.Client) {
	t.Helper()
	var host plugin.Server
	srv := servertest.NewTestServerWithPlugins(t, cfg, []plugin.Registration{{Name: "blocks", Plugin: &testPlugin{enable: func(s plugin.Server) error {
		host = s
		listen(s)
		return nil
	}}}})
	c := servertest.DialServer(t, srv)
	c.Join("Miner")
	c.MoveToGround(0.5, 64, 0.5, true)
	srv.GiveSlot("Miner", player.HotbarSlot, protocol.ItemStack{ItemID: servertest.MustItem(held), Count: 1})
	d := servertest.DigTarget
	srv.SetBlock(d[0], d[1]-1, d[2], servertest.BlockState(t, "minecraft:stone"))
	if stone {
		srv.SetBlock(d[0], d[1], d[2], servertest.BlockState(t, "minecraft:stone"))
	}
	c.Settle()
	servertest.HoldTicks(t, srv)
	return srv, host, c
}

func fired(t *testing.T, srv *server.Server, c *servertest.Client, what string, n *int, want int) (ids []int32) {
	t.Helper()
	for i := 0; *n < want; i++ {
		if i == 4000 {
			t.Fatalf("no %s", what)
		}
		servertest.RunTicks(t, srv, 1)
		time.Sleep(5 * time.Millisecond)
	}
	c.SettleAndCollect(func(id int32, _ []byte) { ids = append(ids, id) })
	return ids
}

func resent(t *testing.T, ids []int32) {
	t.Helper()
	if !slices.Contains(ids, protocol.IDPlayBlockUpdate) {
		t.Error("the cancelled action's block was not resent")
	}
}

func TestPluginBlockDamageCancelInstaBreakAndAbort(t *testing.T) {
	t.Parallel()
	var damaged, aborted int
	var cancel, insta bool
	srv, _, c := blockScene(t, "minecraft:diamond_pickaxe", true, func(s plugin.Server) {
		plugin.Listen(s, func(e *plugin.BlockDamageEvent) {
			damaged++
			if e.Player.Name() != "Miner" || e.Item.Item != registry.ItemDiamondPickaxe || e.InstaBreak {
				t.Errorf("damage inputs: %v %v %v", e.Player.Name(), e.Item.Item, e.InstaBreak)
			}
			e.SetCancelled(cancel)
			e.InstaBreak = insta
		})
		plugin.Listen(s, func(e *plugin.BlockDamageAbortEvent) { aborted++ })
	})
	d := servertest.DigTarget
	stone := servertest.BlockState(t, "minecraft:stone")

	c.StartDigging(d[0], d[1], d[2])
	fired(t, srv, c, "damage event", &damaged, 1)
	c.CancelDigging(d[0], d[1], d[2])
	fired(t, srv, c, "abort event", &aborted, 1)
	if damaged != 1 || aborted != 1 {
		t.Fatalf("damage=%d abort=%d, want 1 and 1", damaged, aborted)
	}

	cancel = true
	c.StartDigging(d[0], d[1], d[2])
	resent(t, fired(t, srv, c, "cancelled damage event", &damaged, 2))
	if damaged != 2 || srv.BlockAt(d[0], d[1], d[2]) != stone {
		t.Fatalf("cancelled dig: damage=%d, block %d", damaged, srv.BlockAt(d[0], d[1], d[2]))
	}

	cancel, insta = false, true
	c.StartDigging(d[0], d[1], d[2])
	fired(t, srv, c, "instant damage event", &damaged, 3)
	servertest.ExpectAir(t, srv, d)
}

func TestPluginBlockBreakCancelAndLoot(t *testing.T) {
	t.Parallel()
	var broke int
	var cancel, noDrops bool
	xp := -1
	srv, _, c := blockScene(t, "minecraft:diamond_pickaxe", true, func(s plugin.Server) {
		plugin.Listen(s, func(e *plugin.BlockBreakEvent) {
			broke++
			if e.Player.Name() != "Miner" || e.Block.Pos != (plugin.BlockPos{X: 2, Y: 64}) ||
				e.State != plugin.DefaultState(registry.BlockStone) || !e.DropItems {
				t.Errorf("break inputs: %v %v %v", e.Block.Pos, e.State, e.DropItems)
			}
			e.SetCancelled(cancel)
			e.DropItems = !noDrops
			if xp >= 0 {
				e.Experience = xp
			}
		})
	})
	d := servertest.DigTarget
	stone := servertest.BlockState(t, "minecraft:stone")
	dig := func() {
		c.StartDigging(d[0], d[1], d[2])
		c.Settle()
		servertest.RunTicks(t, srv, 1)
		c.StopDigging(d[0], d[1], d[2])
		c.Settle()
		servertest.RunTicks(t, srv, 12)
	}

	cancel = true
	dig()
	if broke != 1 || srv.BlockAt(d[0], d[1], d[2]) != stone || srv.ItemCount() != 0 {
		t.Fatalf("cancelled break: events=%d block=%d items=%d", broke, srv.BlockAt(d[0], d[1], d[2]), srv.ItemCount())
	}

	cancel, noDrops, xp = false, true, 4
	c.StartDigging(d[0], d[1], d[2])
	c.Settle()
	servertest.RunTicks(t, srv, 1)
	c.StopDigging(d[0], d[1], d[2])
	c.Settle()
	servertest.UntilTicks(t, srv, 20, "the block to break", func() bool { return srv.BlockAt(d[0], d[1], d[2]) == 0 })
	if srv.ItemCount() != 0 || srv.OrbCount() == 0 {
		t.Fatalf("edited break: items=%d orbs=%d, want no items and an orb", srv.ItemCount(), srv.OrbCount())
	}
}

func TestPluginBlockPlaceCancelAndInputs(t *testing.T) {
	t.Parallel()
	var placed int
	var cancel bool
	srv, _, c := blockScene(t, "minecraft:cobblestone", false, func(s plugin.Server) {
		plugin.Listen(s, func(e *plugin.BlockPlaceEvent) {
			placed++
			if e.Player.Name() != "Miner" || e.Block.Pos != (plugin.BlockPos{X: 2, Y: 64}) ||
				e.Placed != plugin.DefaultState(registry.BlockCobblestone) || e.Replaced != plugin.DefaultState(registry.BlockAir) ||
				e.Against.Pos != (plugin.BlockPos{X: 2, Y: 63}) || e.Hand != plugin.MainHand ||
				e.Item.Item != registry.ItemCobblestone || len(e.Blocks) != 1 {
				t.Errorf("place inputs: %+v", e)
			}
			e.SetCancelled(cancel)
		})
	})
	d := servertest.DigTarget
	cancel = true
	c.PlaceBlock(d[0], d[1]-1, d[2], protocol.FaceTop)
	resent(t, fired(t, srv, c, "cancelled place", &placed, 1))
	if placed != 1 || srv.BlockAt(d[0], d[1], d[2]) != 0 || srv.InventorySlot("Miner", player.HotbarSlot).Count != 1 {
		t.Fatalf("cancelled place: events=%d block=%d", placed, srv.BlockAt(d[0], d[1], d[2]))
	}

	cancel = false
	c.PlaceBlock(d[0], d[1]-1, d[2], protocol.FaceTop)
	fired(t, srv, c, "place", &placed, 2)
	if placed != 2 || srv.BlockAt(d[0], d[1], d[2]) != servertest.BlockState(t, "minecraft:cobblestone") {
		t.Fatalf("place: events=%d block=%d", placed, srv.BlockAt(d[0], d[1], d[2]))
	}
}

func TestCancelledBlockItemSpawns(t *testing.T) {
	t.Cleanup(func() { advancement.ApplyPackHiding(nil, nil) })
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()
	servertest.WritePackFile(t, cfg, "spawn", "spawn/advancement/use.json", `{"criteria":{
		"item":{"trigger":"minecraft:item_used_on_block"}, "any":{"trigger":"minecraft:any_block_use"}
	}}`)
	var spawns []registry.EntityType
	srv, _, c := blockSceneWith(t, cfg, "minecraft:pig_spawn_egg", true, func(s plugin.Server) {
		plugin.Listen(s, func(e *plugin.EntitySpawnEvent) {
			spawns = append(spawns, e.Entity.Type())
			e.SetCancelled(true)
		})
	})
	emptyTag, err := nbt.EncodeNetwork(nbt.Compound{})
	if err != nil {
		t.Fatal(err)
	}
	var standData protocol.Buffer
	standData.PutVarInt(int32(registry.EntityTypeArmorStand))
	standData.PutRaw(emptyTag)
	standEgg := protocol.ItemStack{
		ItemID: int32(registry.ItemPigSpawnEgg),
		Count:  2,
		Raw:    []protocol.RawComponent{{Type: protocol.DataComponentEntityData, Data: standData.Bytes()}},
	}
	d := servertest.DigTarget
	for _, tc := range []struct {
		block  registry.Block
		stack  protocol.ItemStack
		entity registry.EntityType
		resync bool
	}{
		{registry.BlockStone, protocol.ItemStack{ItemID: int32(registry.ItemPigSpawnEgg), Count: 1}, registry.EntityTypePig, false},
		{registry.BlockStone, standEgg, registry.EntityTypeArmorStand, false},
		{registry.BlockStone, protocol.ItemStack{ItemID: int32(registry.ItemFireworkRocket), Count: 2}, registry.EntityTypeFireworkRocket, false},
		{registry.BlockRail, protocol.ItemStack{ItemID: int32(registry.ItemMinecart), Count: 1}, registry.EntityTypeMinecart, true},
	} {
		srv.SetBlock(d[0], d[1], d[2], tc.block.DefaultState())
		srv.GiveSlot("Miner", player.HotbarSlot, tc.stack)
		var synced *protocol.ItemStack
		calls := expectCalls(srv)
		c.UseBlock(d[0], d[1], d[2])
		calls.settle(t, c, func(id int32, data []byte) {
			if id != protocol.IDPlayContainerSlot {
				return
			}
			r := protocol.NewReader(data)
			if r.ReadVarInt() != 0 {
				return
			}
			r.ReadVarInt()
			if r.ReadI16() != player.HotbarSlot {
				return
			}
			if got, ok := r.ReadSlot(); ok {
				synced = &got
			}
		})
		if len(spawns) != 1 || spawns[0] != tc.entity {
			t.Fatalf("spawn events for %s = %v", tc.entity, spawns)
		}
		spawns = nil
		if got := srv.InventorySlot("Miner", player.HotbarSlot); got.ItemID != tc.stack.ItemID || got.Count != tc.stack.Count {
			t.Errorf("held stack after cancelled %s = %+v, want item %d count %d", tc.entity, got, tc.stack.ItemID, tc.stack.Count)
		}
		if tc.resync && (synced == nil || synced.ItemID != tc.stack.ItemID || synced.Count != tc.stack.Count) {
			t.Errorf("slot correction after cancelled %s = %+v, want item %d count %d", tc.entity, synced, tc.stack.ItemID, tc.stack.Count)
		}
		for _, criterion := range []string{"item", "any"} {
			if srv.AdvancementObtained("Miner", "spawn:use", criterion) {
				t.Errorf("cancelled %s awarded %s", tc.entity, criterion)
			}
		}
	}
}

func TestPluginSignChangeEdit(t *testing.T) {
	t.Parallel()
	var changed int
	var cancel bool
	srv, host, c := blockScene(t, "minecraft:oak_sign", false, func(s plugin.Server) {
		plugin.Listen(s, func(e *plugin.SignChangeEvent) {
			changed++
			if e.Player.Name() != "Miner" || !e.Front || e.Lines[0].PlainString() != "typed" {
				t.Errorf("sign inputs: %v %v", e.Front, e.Lines)
			}
			e.SetCancelled(cancel)
			e.Lines[1] = plugin.Plain("edited")
		})
	})
	d := servertest.DigTarget
	text := func() [4]plugin.Text {
		var lines [4]plugin.Text
		host.Scheduler().RunTask(func() {
			be, _ := host.Overworld().BlockEntity(plugin.BlockPos{X: int(d[0]), Y: int(d[1]), Z: int(d[2])})
			lines = be.(plugin.Sign).Lines(true)
		})
		servertest.RunTicks(t, srv, 1)
		return lines
	}
	c.PlaceBlock(d[0], d[1]-1, d[2], protocol.FaceTop)
	c.Settle()
	c.SendSignUpdate(d[0], d[1], d[2], true, [4]string{"typed", "", "", ""})
	fired(t, srv, c, "sign change", &changed, 1)
	if lines := text(); changed != 1 || lines[0].PlainString() != "typed" || lines[1].PlainString() != "edited" {
		t.Fatalf("edited sign: events=%d lines=%v", changed, lines)
	}
}

func TestPluginBlockDispenseCancelAndEdit(t *testing.T) {
	t.Parallel()
	var fires int
	var cancel, toArrow bool
	srv, host, _ := blockScene(t, "minecraft:stick", false, func(s plugin.Server) {
		plugin.Listen(s, func(e *plugin.BlockDispenseEvent) {
			fires++
			if e.Block.Pos != (plugin.BlockPos{X: 5, Y: 64, Z: 4}) || e.Item.Item != registry.ItemDirt || e.Velocity != (plugin.Vec3{Z: 1}) {
				t.Errorf("dispense inputs: %v %v %v", e.Block.Pos, e.Item.Item, e.Velocity)
			}
			e.SetCancelled(cancel)
			if toArrow {
				e.Item = plugin.ItemStack{Item: registry.ItemArrow, Count: 1}
			}
		})
	})
	host.Scheduler().RunTask(func() {
		host.Overworld().SetBlockState(plugin.BlockPos{X: 5, Y: 64, Z: 4}, plugin.BlockState(facing(t, registry.BlockDispenser, "south")), plugin.UpdateAll)
	})
	servertest.RunTicks(t, srv, 1)
	dispense := func() {
		if !srv.SetInventoryAt(5, 64, 4, 0, servertest.ItemStack(t, "minecraft:dirt", 2)) {
			t.Fatal("missing dispenser")
		}
		srv.Dispense(5, 64, 4, protocol.FaceSouth)
	}

	cancel = true
	dispense()
	if got := srv.InventoryAt(5, 64, 4)[0]; got.Count != 2 || srv.ItemCount() != 0 {
		t.Fatalf("cancelled: slot=%+v items=%d, want the dirt back and nothing dropped", got, srv.ItemCount())
	}

	cancel, toArrow = false, true
	dispense()
	if got := srv.InventoryAt(5, 64, 4)[0]; got.Count != 1 || srv.ArrowCount() != 1 || srv.ItemCount() != 0 {
		t.Fatalf("edited: slot=%+v arrows=%d items=%d, want one dirt taken and an arrow shot", got, srv.ArrowCount(), srv.ItemCount())
	}
	if fires != 2 {
		t.Fatalf("fires=%d, want 2", fires)
	}
}

func facing(t *testing.T, b registry.Block, dir string) uint16 {
	t.Helper()
	state, ok := registry.WithProp(b.DefaultState(), registry.PropFacing, dir)
	if !ok {
		t.Fatalf("%v has no facing", b)
	}
	return state
}

func TestPluginBlockDispenseTarget(t *testing.T) {
	t.Parallel()
	var targets []plugin.LivingEntity
	var cancel bool
	srv, host, _ := blockScene(t, "minecraft:stick", false, func(s plugin.Server) {
		plugin.Listen(s, func(e *plugin.BlockDispenseEvent) {
			targets = append(targets, e.Target)
			e.SetCancelled(cancel)
		})
	})
	host.Scheduler().RunTask(func() {
		host.Overworld().SetBlockState(plugin.BlockPos{X: 5, Y: 64, Z: 4}, plugin.BlockState(facing(t, registry.BlockDispenser, "south")), plugin.UpdateAll)
	})
	servertest.RunTicks(t, srv, 1)
	stand := srv.SpawnArmorStand(5.5, 64, 5.5)
	dispense := func(item string) {
		if !srv.SetInventoryAt(5, 64, 4, 0, servertest.ItemStack(t, item, 1)) {
			t.Fatal("missing dispenser")
		}
		srv.Dispense(5, 64, 4, protocol.FaceSouth)
	}

	cancel = true
	dispense("minecraft:iron_helmet")
	if len(targets) != 1 || targets[0] == nil || targets[0].Type() != registry.EntityTypeArmorStand {
		t.Fatalf("cancelled equip target = %v", targets)
	}
	if !srv.ArmorStandStack(stand, entity.StandHead).Empty() || srv.InventoryAt(5, 64, 4)[0].Count != 1 {
		t.Fatal("cancelled dispense equipped the stand or lost the item")
	}

	cancel = false
	dispense("minecraft:iron_helmet")
	if targets[1] == nil || srv.ArmorStandStack(stand, entity.StandHead).Empty() {
		t.Fatalf("equip target=%v head=%+v", targets[1], srv.ArmorStandStack(stand, entity.StandHead))
	}

	dispense("minecraft:arrow")
	if len(targets) != 3 || targets[2] != nil {
		t.Fatalf("arrow target = %v, want nil", targets)
	}
}

func TestPluginBlockDispenseTargetEntities(t *testing.T) {
	t.Parallel()
	var targets []plugin.LivingEntity
	var cancel bool
	srv, host, _ := blockScene(t, "minecraft:stick", false, func(s plugin.Server) {
		plugin.Listen(s, func(e *plugin.BlockDispenseEvent) {
			targets = append(targets, e.Target)
			e.SetCancelled(cancel)
		})
	})
	host.Scheduler().RunTask(func() {
		host.Overworld().SetBlockState(plugin.BlockPos{X: 0, Y: 64, Z: -1}, plugin.BlockState(facing(t, registry.BlockDispenser, "south")), plugin.UpdateAll)
		host.Overworld().SetBlockState(plugin.BlockPos{X: 5, Y: 64, Z: 4}, plugin.BlockState(facing(t, registry.BlockDispenser, "south")), plugin.UpdateAll)
	})
	servertest.RunTicks(t, srv, 1)
	dispense := func(x, z int32, item string) {
		if !srv.SetInventoryAt(x, 64, z, 0, servertest.ItemStack(t, item, 1)) {
			t.Fatal("missing dispenser")
		}
		srv.Dispense(x, 64, z, protocol.FaceSouth)
	}
	last := func(want int) plugin.LivingEntity {
		t.Helper()
		if len(targets) != want {
			t.Fatalf("%d events, want %d", len(targets), want)
		}
		return targets[want-1]
	}

	cancel = true
	dispense(0, -1, "minecraft:iron_helmet")
	if e := last(1); e == nil || e.Type() != registry.EntityTypePlayer {
		t.Fatalf("player target = %v", e)
	}
	if !srv.InventorySlot("Miner", player.ArmorSlot).Empty() || srv.InventoryAt(0, 64, -1)[0].Count != 1 {
		t.Fatal("cancelled dispense dressed the player or lost the item")
	}
	cancel = false
	dispense(0, -1, "minecraft:carved_pumpkin")
	if e := last(2); e == nil || e.Type() != registry.EntityTypePlayer {
		t.Fatalf("carved pumpkin target = %v, want the player", e)
	}
	if srv.InventorySlot("Miner", player.ArmorSlot).Empty() {
		t.Fatal("the pumpkin did not go on the player's head")
	}
	dispense(0, -1, "minecraft:wither_skeleton_skull")
	if e := last(3); e != nil {
		t.Fatalf("occupied slot target = %v, want nil", e)
	}

	zombie := srv.SpawnMob("minecraft:zombie", 5.5, 64, 5.5)
	srv.SetMobCanPickUpLoot(zombie)
	dispense(5, 4, "minecraft:iron_helmet")
	if e := last(4); e == nil || e.Type() != registry.EntityTypeZombie {
		t.Fatalf("mob target = %v", e)
	}
}
