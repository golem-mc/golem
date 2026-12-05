package mobs

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func golemScene(t *testing.T, pumpkin string) (*server.Server, *servertest.Client, *servertest.Client) {
	t.Helper()
	cfg := servertest.MobTestConfig()
	cfg.GameMode = "creative"
	srv, connect := servertest.Start(t, cfg)
	srv.SetGameRule(world.RuleMobGriefing.String(), false)
	watcher := connect().Join("Watcher")
	builder := connect().Join("Builder")
	watcher.ExpectPlayerAdded("Builder")
	srv.GiveSlot("Builder", player.HotbarSlot, protocol.ItemStack{ItemID: servertest.MustItemID(t, pumpkin), Count: 1})
	builder.Settle()
	watcher.Settle()
	return srv, builder, watcher
}

func snowPattern() [][3]int32 {
	return [][3]int32{{2, 66, 3}, {2, 65, 3}, {2, 64, 3}}
}

func ironTPattern() [][3]int32 {
	return [][3]int32{{3, 65, 3}, {2, 66, 3}, {2, 65, 3}, {2, 64, 3}, {1, 65, 3}}
}

func assertGolemBuild(t *testing.T, srv *server.Server, c *servertest.Client, watcher *servertest.Client,
	wantType int32, wantHealth float32, wantSpeed float64, pattern [][3]int32, feet [3]int32, wantFlags uint8) {
	t.Helper()
	golem := c.ExpectMobSpawn(wantType)
	if golem.X != float64(feet[0])+0.5 || golem.Y != float64(feet[1])+0.05 || golem.Z != float64(feet[2])+0.5 {
		t.Errorf("the golem spawned at (%v, %v, %v), want the pattern's foot cell (%d.5, %d.05, %d.5)",
			golem.X, golem.Y, golem.Z, feet[0], feet[1], feet[2])
	}
	if golem.Health != wantHealth {
		t.Errorf("the golem's health = %v, want %v", golem.Health, wantHealth)
	}
	if golem.SpeedAttribute != wantSpeed {
		t.Errorf("the golem's movement speed = %v, want %v", golem.SpeedAttribute, wantSpeed)
	}
	var defaultFlags uint8
	if wantType == protocol.EntityTypeSnowGolem {
		defaultFlags = 0x10
	}
	if wantFlags == defaultFlags {
		if golem.HasGolemFlags {
			t.Errorf("the golem carries the flags byte %#x, want the client's own default left out", golem.GolemFlags)
		}
	} else if !golem.HasGolemFlags || golem.GolemFlags != wantFlags {
		t.Errorf("the golem's flags byte = %#x (carried %v), want %#x", golem.GolemFlags, golem.HasGolemFlags, wantFlags)
	}
	for _, cell := range pattern {
		if got := srv.BlockAt(cell[0], cell[1], cell[2]); got != 0 {
			name, _, _ := registry.BlockStateName(got)
			t.Errorf("the pattern cell (%d, %d, %d) still holds %s, want it cleared", cell[0], cell[1], cell[2], name)
		}
	}
	if got := srv.MobCount(); got != 1 {
		t.Errorf("mob count = %d, want the one golem", got)
	}
	if heard := servertest.HearTool(t, watcher); !slices.Equal(heard.Events[2001], pattern) {
		t.Errorf("the watcher heard the block-break events %v, want one per cleared cell in the clear's own order %v",
			heard.Events[2001], pattern)
	}
}

func TestACarvedPumpkinOnSnowBuildsASnowGolem(t *testing.T) {
	t.Parallel()
	srv, c, watcher := golemScene(t, "minecraft:carved_pumpkin")
	snow := servertest.MustState(t, "minecraft:snow_block", nil)
	srv.SetBlock(2, 64, 3, snow)
	srv.SetBlock(2, 65, 3, snow)
	c.PlaceBlock(2, 65, 3, protocol.FaceTop)
	assertGolemBuild(t, srv, c, watcher, protocol.EntityTypeSnowGolem, 4, float64(float32(0.2)), snowPattern(), [3]int32{2, 64, 3}, 0x10)
	c.ExpectBlockAck()
}

func TestNearbyPumpkinBuildsSnowGolem(t *testing.T) {
	t.Parallel()
	srv, c, watcher := golemScene(t, "minecraft:carved_pumpkin")
	stone := registry.BlockStone.DefaultState()
	for x := range int32(2) {
		for z := int32(1); z <= 3; z++ {
			srv.SetBlock(x, 79, z, stone)
		}
	}
	c.MoveToGround(0.5, 80, 1.5, true)
	c.Settle()
	watcher.Settle()
	servertest.HoldTicks(t, srv)

	srv.SetBlock(1, 82, 3, registry.BlockCarvedPumpkin.DefaultState())
	snow := registry.BlockSnowBlock.DefaultState()
	srv.SetBlock(1, 80, 3, snow)
	srv.SetBlock(1, 81, 3, snow)
	c.PlaceBlock(0, 79, 3, protocol.FaceTop)
	spawn := c.ExpectWithinTicks(srv, 2, protocol.IDPlaySpawnEntity)
	c.Unread(servertest.PushedPacket{Id: protocol.IDPlaySpawnEntity, Data: spawn})
	pattern := [][3]int32{{1, 82, 3}, {1, 81, 3}, {1, 80, 3}}
	assertGolemBuild(t, srv, c, watcher, protocol.EntityTypeSnowGolem, 4, float64(float32(0.2)), pattern, pattern[2], 0x10)
	if got := registry.BlockOf(srv.BlockAt(0, 80, 3)); got != registry.BlockCarvedPumpkin {
		t.Errorf("the triggering pumpkin's cell holds %v, want a carved pumpkin", got)
	}
}

func TestACarvedPumpkinOnIronBuildsAnIronGolem(t *testing.T) {
	t.Parallel()
	srv, c, watcher := golemScene(t, "minecraft:carved_pumpkin")
	iron := servertest.MustState(t, "minecraft:iron_block", nil)
	srv.SetBlock(2, 64, 3, iron)
	srv.SetBlock(1, 65, 3, iron)
	srv.SetBlock(2, 65, 3, iron)
	srv.SetBlock(3, 65, 3, iron)
	c.PlaceBlock(2, 65, 3, protocol.FaceTop)
	assertGolemBuild(t, srv, c, watcher, protocol.EntityTypeIronGolem, 100, 0.25, ironTPattern(), [3]int32{2, 64, 3}, 0x01)
	c.ExpectBlockAck()
}

func TestABuiltIronGolemKeepsItsPlayerCreatedBitAcrossAReload(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.GameMode = "creative"
	srv, connect := servertest.Start(t, cfg)
	c := connect().Join("Keeper")
	srv.GiveSlot("Keeper", player.HotbarSlot, protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:carved_pumpkin"), Count: 1})
	c.Settle()
	iron := servertest.MustState(t, "minecraft:iron_block", nil)
	srv.SetBlock(2, 64, 3, iron)
	srv.SetBlock(1, 65, 3, iron)
	srv.SetBlock(2, 65, 3, iron)
	srv.SetBlock(3, 65, 3, iron)
	c.PlaceBlock(2, 65, 3, protocol.FaceTop)
	c.ExpectMobSpawn(protocol.EntityTypeIronGolem)
	c.ExpectBlockAck()

	c.Disconnect()
	servertest.UntilTicks(t, srv, 100, "condition", func() bool { return srv.MobCount() == 0 })
	srv.FlushMobs()

	second := connect()
	second.Login("Keeper")
	second.Configure()
	returned, back := second.EnterWorldSeeingMob("Keeper", protocol.EntityTypeIronGolem)
	if !back {
		t.Fatal("the iron golem was not restored with its chunk")
	}
	if !returned.HasGolemFlags || returned.GolemFlags != 0x01 {
		t.Errorf("the reloaded golem's flags = %#x (carried %v), want the player-created bit 0x01", returned.GolemFlags, returned.HasGolemFlags)
	}
}

func golemSounds(t *testing.T, sounds map[string]int) func(id int32, data []byte) bool {
	return func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlaySoundEffect:
			name, _, _, _, _, _, _ := servertest.ReadAmbient(t, data)
			sounds[name]++
		case protocol.IDPlayEntitySoundEffect:
			name, _, _, _, _ := servertest.ReadEntitySound(t, data)
			sounds[name]++
		}
		return false
	}
}

func golemInteractionScene(t *testing.T, name string) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := servertest.Join(t, servertest.HostileTestConfig(), name)
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	srv.SetSpawning(false)
	servertest.HoldTicks(t, srv)
	return srv, c
}

func TestASnowGolemThrowsSnowballsAtAnEnemy(t *testing.T) {
	t.Parallel()
	srv, c := golemInteractionScene(t, "Pelter")
	golem := srv.SpawnMob("minecraft:snow_golem", 4.5, 64, 0.5)
	zombie := srv.SpawnMob("minecraft:zombie", 10.5, 64, 0.5)
	srv.SetMobNoAI(zombie)
	sounds := map[string]int{}
	thrown := false
	c.ReadTicks(srv, 100, func(id int32, data []byte) bool {
		golemSounds(t, sounds)(id, data)
		for _, it := range srv.ThrownInDimension("minecraft:overworld") {
			thrown = thrown || it.Kind == "minecraft:snowball"
		}
		return thrown && sounds["minecraft:entity.snow_golem.shoot"] > 0
	})
	if srv.MobTargetID(golem) != zombie {
		t.Errorf("the golem targets %d, want the zombie %d", srv.MobTargetID(golem), zombie)
	}
	if !thrown {
		t.Error("no snowball flew within 100 ticks")
	}
	if sounds["minecraft:entity.snow_golem.shoot"] == 0 {
		t.Error("entity.snow_golem.shoot was not sent")
	}
}

func TestShearingASnowGolemTakesItsPumpkin(t *testing.T) {
	t.Parallel()
	srv, c := golemInteractionScene(t, "Shearer")
	id := srv.SpawnMob("minecraft:snow_golem", 1.5, 64, 0.5)
	srv.SetMobNoAI(id)
	giveHand(t, srv, "Shearer", "minecraft:shears", 1)
	pumpkin := servertest.MustItemID(t, "minecraft:carved_pumpkin")

	sounds := map[string]int{}
	cleared := false
	sawSounds := golemSounds(t, sounds)
	c.UseOn(id)
	c.ReadTicks(srv, 3, func(pid int32, data []byte) bool {
		sawSounds(pid, data)
		if pid == protocol.IDPlayEntityMetadata {
			r := protocol.NewReader(data)
			if r.ReadVarInt() == id {
				for index := r.ReadU8(); index != 0xff && r.ReadVarInt() == protocol.MetadataByte; index = r.ReadU8() {
					if v := r.ReadU8(); index == protocol.MetadataIndexGolemFlags {
						cleared = v == 0
					}
				}
			}
		}
		return false
	})
	if sounds["minecraft:entity.snow_golem.shear"] != 1 {
		t.Errorf("entity.snow_golem.shear sent %d times, want once", sounds["minecraft:entity.snow_golem.shear"])
	}
	if !cleared {
		t.Error("no metadata packet cleared the pumpkin bit")
	}
	items := srv.ItemsInDimension("minecraft:overworld")
	if len(items) != 1 || items[0].Stack.ItemID != pumpkin {
		t.Fatalf("shearing dropped %+v, want one carved pumpkin", items)
	}
	for _, m := range srv.Mobs() {
		if m.ID == id && !m.Sheared {
			t.Error("the golem kept its pumpkin")
		}
	}

	c.UseOn(id)
	c.Settle()
	if got := len(srv.ItemsInDimension("minecraft:overworld")); got != 1 {
		t.Errorf("a second shearing left %d items, want the one", got)
	}
}

func TestIronIngotsRepairAnIronGolem(t *testing.T) {
	t.Parallel()
	srv, c := golemInteractionScene(t, "Smith")
	id := srv.SpawnMob("minecraft:iron_golem", 1.5, 64, 0.5)
	srv.SetMobNoAI(id)
	srv.SetMobHealth(id, 40)
	giveHand(t, srv, "Smith", "minecraft:iron_ingot", 2)

	sounds := map[string]int{}
	c.UseOn(id)
	c.ReadTicks(srv, 2, golemSounds(t, sounds))
	if hp, _ := srv.MobHealth(id); hp != 65 {
		t.Errorf("health after an ingot = %v, want 65", hp)
	}
	if sounds["minecraft:entity.iron_golem.repair"] != 1 {
		t.Errorf("entity.iron_golem.repair sent %d times, want once", sounds["minecraft:entity.iron_golem.repair"])
	}
	if left := srv.InventorySlot("Smith", player.HotbarSlot).Count; left != 1 {
		t.Errorf("ingots left = %d, want 1", left)
	}

	srv.SetMobHealth(id, 100)
	c.UseOn(id)
	c.Settle()
	if left := srv.InventorySlot("Smith", player.HotbarSlot).Count; left != 1 {
		t.Errorf("ingots left = %d at full health, want 1", left)
	}
}
