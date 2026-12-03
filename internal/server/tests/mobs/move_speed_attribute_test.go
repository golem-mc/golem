package mobs

import (
	"fmt"
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestMobMoveControlsUseSpeedAttributes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, kind, attribute, summonArgs string
	}{
		{"slime", "slime", "movement_speed", "8.5 64 6.5"},
		{"magma_cube", "magma_cube", "movement_speed", "8.5 64 6.5"},
		{"sulfur_cube", "sulfur_cube", "movement_speed", "8.5 64 6.5"},
		{"cod", "cod", "movement_speed", "8.5 62 -8.5"},
		{"ghast", "ghast", "flying_speed", "8.5 82 6.5"},
		{"happy_ghast", "happy_ghast", "flying_speed", "8.5 82 6.5"},
		{"ghastling", "happy_ghast", "flying_speed", "8.5 82 6.5 {Age:-24000}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := servertest.HostileTestConfig()
			cfg.GameMode = "creative"
			cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
			srv, c := servertest.Join(t, cfg, "Keeper", servertest.OpsListing(t, "Keeper"))
			servertest.HoldTicks(t, srv)
			srv.SetSpawning(false)
			switch tc.kind {
			case "cod":
				layPond(t, srv)
			case "slime", "magma_cube", "sulfur_cube":
				c.ChatCommand("fill 3 63 1 13 67 11 minecraft:barrier outline")
				servertest.AwaitSystemChatSaying(t, c, "commands.fill.success")
			}

			kind := "minecraft:" + tc.kind
			c.ChatCommand(fmt.Sprintf("summon %s %s", kind, tc.summonArgs))
			servertest.AwaitSummonFeedback(t, c, kind, "entity.minecraft."+tc.kind)
			mob := c.ExpectMobSpawn(fishType(t, kind))
			c.ChatCommand(fmt.Sprintf("attribute @e[type=%s,limit=1] minecraft:%s base set 0", kind, tc.attribute))
			servertest.AwaitSystemChatSaying(t, c, "commands.attribute.base_value.set.success")

			servertest.RunTicks(t, srv, 100)
			x, _, z, ok := srv.MobPos(mob.EntityID)
			if !ok {
				t.Fatal("mob left the world during the 100 ticks")
			}
			if moved := math.Hypot(x-mob.X, z-mob.Z); moved > 0.1 {
				t.Errorf("with %s base 0, moved %.3f blocks horizontally in 100 ticks, want at most 0.1", tc.attribute, moved)
			}
		})
	}
}
