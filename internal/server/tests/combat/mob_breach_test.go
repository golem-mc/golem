package combat

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestMobMaceBreachLowersAMobsArmour(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		breach bool
		want   float64
	}{
		{"breach", true, 10},
		{"plain", false, 11.599999},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.HostileTestConfig()
			cfg.GameMode = "creative"
			srv, _ := servertest.Join(t, cfg, "Observer")
			srv.SetDifficulty(rules.DifficultyNormal)
			servertest.HoldTicks(t, srv)
			villager := srv.SpawnMob("minecraft:villager", 4.5, 64, 4.5)
			srv.SetMobNoAI(villager)
			srv.SetMobWorn(villager, 2, protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:diamond_chestplate"), Count: 1})
			vindicator := srv.SpawnMob("minecraft:vindicator", 6.5, 64, 4.5)
			mace := protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:mace"), Count: 1}
			if tc.breach {
				mace = servertest.EnchantedStack(t, "minecraft:mace", "minecraft:breach", 4)
			}
			srv.SetMobHand(vindicator, mace)
			servertest.UntilTicks(t, srv, 200, "the vindicator hits the villager", func() bool {
				hp, ok := srv.MobHealth(villager)
				return ok && hp < 20
			})
			if hp, _ := srv.MobHealth(villager); float32(hp) != float32(tc.want) {
				t.Errorf("villager health after the first hit = %v, want %v", hp, tc.want)
			}
		})
	}
}
