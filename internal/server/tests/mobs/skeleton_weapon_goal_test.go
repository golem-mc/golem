package mobs

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestASkeletonWithoutABowFightsInMelee(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, equipment string
	}{
		{"iron sword", `,equipment:{mainhand:{id:"minecraft:iron_sword",count:1}}`},
		{"empty hands", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, connect := servertest.Start(t, servertest.HostileTestConfig(), servertest.OpsListing(t, "Prey"))
			srv.SetDayTime(18000) // midnight, whose dark is no daylight burn
			servertest.FreezeUntilHeld(t, srv)
			c := connect()
			c.JoinAs("Prey")
			c.MoveToGround(0.5, 64, 0.5, true)
			c.Settle()

			pos := srv.PlayerPosition("Prey")
			c.ChatCommand(fmt.Sprintf(`summon minecraft:skeleton %.2f %.2f %.2f {attributes:[{id:"minecraft:movement_speed",base:0.0d}]%s}`,
				pos.X+1, pos.Y, pos.Z, tc.equipment))
			c.ExpectMobSpawn(protocol.EntityTypeSkeleton)
			servertest.HoldTicks(t, srv)

			servertest.UntilTicks(t, srv, 100, "the skeleton's blow", func() bool { return srv.PlayerHealth("Prey") < 20 })

			c.ChatCommand("item replace entity @e[type=minecraft:skeleton] weapon.mainhand with minecraft:bow")
			if !servertest.ASpawnOfWithinTicks(c, srv, 100, protocol.EntityTypeArrow) {
				t.Error("the skeleton handed a bow shot no arrow within 100 ticks")
			}
		})
	}
}
