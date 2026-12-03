package mobs

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// standAt reads the overworld stand with the given ID.
func standAt(t *testing.T, srv *server.Server, id int32) server.TestArmorStand {
	t.Helper()
	for _, s := range srv.ArmorStandsInDimension("minecraft:overworld") {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("armor stand %d is gone", id)
	return server.TestArmorStand{}
}

// A goat shoves a visible armor stand without damaging it, and full knockback
// resistance stops the shove.
// vanilla: GoatAi.RAM_TARGET_CONDITIONS, RamTarget.tick, ArmorStand.hurtServer

func TestAGoatRamsAnArmorStandAndShovesItWithoutDamage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		resist bool
	}{{"bare", false}, {"resistant", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.BreedingPlayer(t, "creative", "Watcher", "", 0, servertest.OpsListing(t, "Watcher"))
			srv.SetGameRule("mob_griefing", true)
			servertest.HoldTicks(t, srv)
			id := srv.SpawnMob("minecraft:goat", 4.5, 64, 0.5)
			c.ExpectMobSpawn(protocol.EntityTypeGoat)
			stand := srv.SpawnArmorStand(10.5, 64, 0.5)
			if tc.resist {
				c.ChatCommand("attribute @e[type=armor_stand,limit=1] minecraft:knockback_resistance base set 1")
				c.Settle()
			}
			srv.SetGoatRamCooldown(id, 0)
			before := standAt(t, srv, stand)
			var heard goatWatch
			if !c.ReadTicks(srv, 400, func(packet int32, data []byte) bool {
				readGoat(t, c, id, &heard, data, packet)
				return heard.sounds["minecraft:entity.goat.ram_impact"]+heard.sounds["minecraft:entity.goat.screaming.ram_impact"] > 0
			}) {
				t.Fatal("goat did not ram the stand")
			}
			servertest.RunTicks(t, srv, 10)
			after := standAt(t, srv, stand)
			if after.Health != before.Health {
				t.Errorf("stand health = %v, want %v", after.Health, before.Health)
			}
			moved := math.Hypot(after.X-before.X, after.Z-before.Z)
			if tc.resist && moved > 1e-6 || !tc.resist && moved <= 0.5 {
				t.Errorf("resistance = %t, stand moved %v blocks", tc.resist, moved)
			}
		})
	}
}
