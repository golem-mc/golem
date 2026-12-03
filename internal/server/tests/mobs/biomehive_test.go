package mobs

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// vanilla: Bee.wantsToEnterHive, BeehiveBlockEntity.releaseOccupant
func TestBiomeHive(t *testing.T) {
	// The pack's biome and dimension type registries are process-wide.
	t.Cleanup(func() {
		entity.ApplyPackBiomeSpawns(nil)
		registry.ApplyPackBiomeEnvAttributes(nil)
		registry.ApplyPackBiomeClimates(nil)
		registry.ApplyPackRegistries(nil)
		registry.ApplyPackTags(nil)
	})
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	for biome, stay := range map[string]bool{"plains": true, "meadow": false} {
		servertest.WritePackFile(t, cfg, "hives", "minecraft/worldgen/biome/"+biome+".json", fmt.Sprintf(`{
			"has_precipitation": true, "temperature": 0.8, "downfall": 0.4,
			"effects": {"water_color": "#3f76e4"}, "carvers": [], "features": [],
			"attributes": {"minecraft:gameplay/bees_stay_in_hive": %t}
		}`, stay))
	}
	servertest.WritePackFile(t, cfg, "hives", "minecraft/tags/timeline/in_overworld.json",
		`{"replace": true, "values": []}`)
	srv, c := servertest.Join(t, cfg, "Builder", servertest.OpsListing(t, "Builder"))
	c.Settle()
	servertest.HoldTicks(t, srv)
	dim, err := registry.DecodeEnvDimension("minecraft:overworld")
	if err != nil || len(dim.Timelines) != 0 {
		t.Fatalf("want an overworld type without timelines, got %d timelines, err = %v", len(dim.Timelines), err)
	}
	srv.SetDayTime(6000)
	srv.SetWeatherState(false, false, 6000, 6000, 6000)
	srv.SetOverworldBiome(8, 8, "minecraft:plains")
	srv.SetOverworldBiome(24, 8, "minecraft:meadow")

	expectStored := func(t *testing.T, x, z int32, want int) {
		t.Helper()
		tag, ok := srv.BlockEntityTagAt(x, 64, z)
		list, _ := nbt.Get[nbt.List](tag, "bees")
		if !ok || len(list.Items) != want {
			t.Errorf("hive at (%d, 64, %d): present = %t, occupants = %d, want %d", x, z, ok, len(list.Items), want)
		}
	}
	state := nestState(t)
	mature := dueBee(false)
	mature["ticks_in_hive"] = nbt.Int(601)
	t.Run("release", func(t *testing.T) {
		putHive(srv, 8, 64, 8, state, mature)
		putHive(srv, 24, 64, 8, state, mature)
		servertest.RunTicks(t, srv, 1)
		expectStored(t, 8, 8, 1)
		expectStored(t, 24, 8, 0)
		if ids := srv.MobIDsOfKind(bee); len(ids) != 1 {
			t.Errorf("bees outside = %v, want one from the meadow hive", ids)
		}
		putHive(srv, 24, 64, 8, state, mature)
		srv.SetBlock(24, 64, 7, registry.BlockStone.DefaultState())
		servertest.RunTicks(t, srv, 1)
		expectStored(t, 24, 8, 1)
	})
	t.Run("emergency", func(t *testing.T) {
		putHive(srv, 8, 64, 8, state, mature)
		srv.SetBlock(8, 64, 7, registry.BlockStone.DefaultState())
		before := srv.MobCount()
		c.ChatCommand("setblock 9 64 8 minecraft:fire")
		c.Settle()
		expectStored(t, 8, 8, 0)
		if got := srv.MobCount(); got != before+1 {
			t.Errorf("mobs after lighting the hive = %d, want %d", got, before+1)
		}
	})
	t.Run("entry", func(t *testing.T) {
		putHive(srv, 16, 64, 12, state)
		// This wall keeps the fresh bee in the meadow as it idles beside its hive.
		srv.SetBlock(15, 64, 11, registry.BlockGlass.DefaultState())
		srv.SetBlock(15, 65, 11, registry.BlockGlass.DefaultState())
		c.ChatCommand(`summon minecraft:bee 16.5 64 11.5 {hive_pos:[I;16,64,12],Tags:["crossing"]}`)
		c.Settle()
		servertest.RunTicks(t, srv, 4)
		expectStored(t, 16, 12, 0)
		c.ChatCommand("setblock 15 64 11 minecraft:air")
		c.ChatCommand("setblock 15 65 11 minecraft:air")
		c.ChatCommand("tp @e[type=minecraft:bee,tag=crossing,limit=1] 15.5 64 11.5")
		c.Settle()
		servertest.UntilTicks(t, srv, 8, "the bee entering from plains", func() bool {
			tag, _ := srv.BlockEntityTagAt(16, 64, 12)
			list, _ := nbt.Get[nbt.List](tag, "bees")
			return len(list.Items) == 1
		})
	})
	t.Run("dispense", func(t *testing.T) {
		full := hiveState(t, "minecraft:bee_nest", "[facing=north,honey_level=5]")
		for _, x := range []int32{8, 24} {
			putHive(srv, x, 64, 4, full, storedBee(false))
			c.ChatCommand(fmt.Sprintf(`setblock %d 64 4 minecraft:dispenser[facing=west]{Items:[{Slot:0b,id:"minecraft:glass_bottle",count:1}]}`, x+1))
			c.ChatCommand(fmt.Sprintf("setblock %d 64 4 minecraft:redstone_block", x+2))
		}
		c.Settle()
		servertest.RunTicks(t, srv, 8)
		for _, x := range []int32{8, 24} {
			if got := srv.BlockAt(x, 64, 4); got != state {
				t.Errorf("dispenser did not harvest the honey from the hive at (%d, 64, 4)", x)
			}
		}
		expectStored(t, 8, 4, 1)
		expectStored(t, 24, 4, 0)
	})
}
