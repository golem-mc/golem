package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestMobCrammedAmongVehiclesTakesCrammingDamage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ kind, mob string }{
		{"minecart", "minecraft:pig"},
		{"boat", "minecraft:iron_golem"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder")
			servertest.HoldTicks(t, srv)
			c.MoveToGround(0.5, 64, 0.5, true)
			c.Settle()
			srv.SetGameRuleValue("max_entity_cramming", 2)
			const x, z = 4.5, 0.5
			mob := srv.SpawnMob(tc.mob, x, 64, z)
			if !srv.SetMobNoAI(mob) {
				t.Fatal("the mob could not be held")
			}
			for range 3 {
				if tc.kind == "boat" {
					srv.SpawnBoat(x, 64, z, "minecraft:oak_boat")
				} else {
					srv.SpawnMinecart(x, 64, z)
				}
			}
			servertest.RunTicks(t, srv, 60)
			want := registry.MustID("minecraft:damage_type", "minecraft:cramming")
			hit := false
			c.SettleAndCollect(func(pid int32, data []byte) {
				if pid != protocol.IDPlayDamageEvent {
					return
				}
				r := protocol.NewReader(data)
				if r.ReadVarInt() == mob && r.ReadVarInt() == want {
					hit = true
				}
			})
			if !hit {
				t.Error("no cramming damage event for the mob")
			}
		})
	}
}
