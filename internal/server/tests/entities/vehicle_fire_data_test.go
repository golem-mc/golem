package entities

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestVehicleFireDataMatchesIgnition(t *testing.T) {
	for _, kind := range []string{"oak_boat", "minecart"} {
		for _, source := range []string{"lava", "fire", "soul_fire"} {
			t.Run(kind+"/"+source, func(t *testing.T) {
				t.Parallel()
				srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Stoker", servertest.OpsListing(t, "Stoker"))
				servertest.HoldTicks(t, srv)
				srv.SetBlock(4, 64, 4, registry.MustState("minecraft:"+source, nil))
				target := "@e[type=minecraft:" + kind + ",limit=1]"
				standCommandText(t, c, "summon minecraft:"+kind+" 4.5 64.5 4.5 {Invulnerable:1b,NoGravity:1b,TicksFrozen:30}", "commands.summon.success")
				query := "data get entity " + target + " TicksFrozen"
				if got := standCommandText(t, c, query, "commands.data.entity.query").With[1].Plain(); got != "30" {
					t.Fatalf("TicksFrozen before the first tick = %q, want 30", got)
				}
				servertest.RunTicks(t, srv, 1)
				standCommandText(t, c, query, "arguments.nbtpath.nothing_found")
				want := "300s"
				if source != "lava" {
					want = "160s"
				}
				if got := awaitEntityDataCompound(t, srv, c, target, "Fire"); got != want {
					t.Fatalf("ignited Fire = %s, want %s", got, want)
				}
				c.ChatCommand("data merge entity " + target + " {Tags:[stoked]}")
				c.Settle()
				if got := awaitEntityDataCompound(t, srv, c, target, "Fire"); got != want {
					t.Fatalf("Fire after unrelated write = %s, want %s", got, want)
				}
				srv.SetBlock(4, 64, 4, 0)
				c.ChatCommand("data merge entity " + target + " {Fire:40s}")
				c.Settle()
				if got := awaitEntityDataCompound(t, srv, c, target, "Fire"); got != "40s" {
					t.Fatalf("written Fire = %s, want 40s", got)
				}
				servertest.RunTicks(t, srv, 1)
				want = "40s"
				if kind == "oak_boat" {
					want = "39s"
				}
				if got := awaitEntityDataCompound(t, srv, c, target, "Fire"); got != want {
					t.Errorf("Fire after tick in air = %s, want %s", got, want)
				}
				c.ChatCommand("data merge entity " + target + " {Fire:0s}")
				c.Settle()
				servertest.RunTicks(t, srv, 1)
				if got := awaitEntityDataCompound(t, srv, c, target, "Fire"); got != "0s" {
					t.Errorf("cleared Fire = %s, want 0s", got)
				}
				c.ChatCommand("data merge entity " + target + " {Fire:-12.5f}")
				c.Settle()
				if got := awaitEntityDataCompound(t, srv, c, target, "Fire"); got != "-13s" {
					t.Errorf("signed lenient Fire read = %s, want -13s", got)
				}
				c.ChatCommand("data remove entity " + target + " Fire")
				c.Settle()
				if got := awaitEntityDataCompound(t, srv, c, target, "Fire"); got != "0s" {
					t.Errorf("absent Fire default = %s, want 0s", got)
				}
			})
		}
	}
}

// vanilla: Entity.saveWithoutId, Entity.load, Entity.baseTick, AbstractMinecart.tick
func TestReloadedVehicleKeepsItsBurn(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	srv, c := servertest.Join(t, cfg, "Stoker", servertest.OpsListing(t, "Stoker"))
	servertest.HoldTicks(t, srv)
	for i, kind := range []string{"oak_boat", "minecart"} {
		x := int32(4 + i*3)
		srv.SetBlock(x, 70, 4, registry.BlockLava.DefaultState())
		c.ChatCommand(fmt.Sprintf("summon minecraft:%s %d.5 70.5 4.5 {Invulnerable:1b,NoGravity:1b}", kind, x))
		typ, _ := registry.EntityTypeID("minecraft:" + kind)
		c.AwaitSpawn(typ)
	}
	c.Settle()
	servertest.RunTicks(t, srv, 1)
	// Persist the lava's 300 ticks, then leave it before the first restored tick.
	srv.SetBlock(4, 70, 4, 0)
	srv.SetBlock(7, 70, 4, 0)
	srv.FlushMobs()
	for _, kind := range []string{"oak_boat", "minecart"} {
		servertest.EntityFileIs(t, cfg.LevelName, world.ChunkPos{}, "minecraft:"+kind, func(tag nbt.Compound) {
			if tag["Fire"] != nbt.Short(300) {
				t.Errorf("saved %s Fire = %v, want 300s", kind, tag["Fire"])
			}
		})
	}
	c.Disconnect()
	srv.Shutdown()
	restarted := *cfg
	againSrv, connect := servertest.Start(t, &restarted, servertest.OpsListing(t, "Stoker"))
	servertest.FreezeUntilHeld(t, againSrv)
	again := connect().Join("Stoker")
	servertest.HoldTicks(t, againSrv)
	servertest.UntilTicks(t, againSrv, 20, "saved vehicles wake", func() bool {
		return len(againSrv.SelectedEntities("minecraft:oak_boat")) == 1 && len(againSrv.SelectedEntities("minecraft:minecart")) == 1
	})
	for _, kind := range []string{"oak_boat", "minecart"} {
		target := "@e[type=minecraft:" + kind + ",limit=1]"
		if got := awaitEntityDataCompound(t, againSrv, again, target, "Fire"); got != "300s" {
			t.Fatalf("reloaded %s Fire = %s, want 300s", kind, got)
		}
		again.ChatCommand("data merge entity " + target + " {Invulnerable:0b}")
		again.ChatCommand("damage " + target + " 3.2")
	}
	again.Settle()
	servertest.RunTicks(t, againSrv, 1)
	if got := len(againSrv.SelectedEntities("minecraft:oak_boat")); got != 0 {
		t.Error("reloaded boat survived its due periodic burn")
	}
	if got := len(againSrv.SelectedEntities("minecraft:minecart")); got != 1 {
		t.Fatal("reloaded cart took periodic fire damage")
	}
	if got := awaitEntityDataCompound(t, againSrv, again, "@e[type=minecraft:minecart,limit=1]", "Fire"); got != "300s" {
		t.Errorf("cart counted down its fire: %s", got)
	}
}
