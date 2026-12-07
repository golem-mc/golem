package combat

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestFallingAnvilRespectsHelmetComponents(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, components string
		damage           int32
	}{
		{"ordinary", "", 3},
		{"wear disabled", `[equippable={slot:"head",damage_on_hurt:false}]`, 0},
		{"anvil resistant", `[damage_resistant={types:"minecraft:falling_anvil"}]`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Smith")
			servertest.HoldTicks(t, srv)
			c.MoveToGround(0.5, 64, 0.5, true)
			c.Settle()
			srv.RunLine("item replace entity Smith armor.head with iron_helmet" + tc.components)
			srv.RunLine("setblock 0 70 0 anvil")
			servertest.UntilTicks(t, srv, 40, "anvil hits player", func() bool {
				return srv.PlayerHealth("Smith") < 20
			})
			if got := srv.PlayerHealth("Smith"); math.Abs(got-12.62) > 0.001 {
				t.Errorf("health after impact = %v, want 12.62", got)
			}
			if got := srv.InventorySlot("Smith", player.ArmorSlot); got.ItemID != int32(registry.ItemIronHelmet) || got.Damage != tc.damage {
				t.Errorf("head slot after impact = item %d with damage %d, want iron helmet with damage %d", got.ItemID, got.Damage, tc.damage)
			}
		})
	}
}

func TestFallingAnvilSparesZombieHelmet(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.SurvivalTestConfig(), "Smith")
	servertest.HoldTicks(t, srv)
	srv.RunLine("time set midnight")
	helmet := servertest.ItemStack(t, "minecraft:iron_helmet", 1)
	zombie := srv.SpawnMobTagged("minecraft:zombie", 4.5, 64, 0.5, nbt.Compound{
		"NoAI":      nbt.Byte(1),
		"equipment": nbt.Compound{"head": registry.StackTag(helmet)},
	})
	srv.RunLine("setblock 4 70 0 anvil")
	servertest.UntilTicks(t, srv, 40, "anvil hits zombie", func() bool {
		hp, ok := srv.MobHealth(zombie)
		return ok && hp < 20
	})
	if got, _ := srv.MobHealth(zombie); math.Abs(got-12.74) > 0.001 {
		t.Errorf("health after impact = %v, want 12.74", got)
	}
	if got := srv.MobEquipment(zombie, "head"); !got.Equal(helmet) {
		t.Errorf("head slot after impact = item %d with damage %d, want an undamaged iron helmet", got.ItemID, got.Damage)
	}
}
