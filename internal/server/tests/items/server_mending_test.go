package items

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// The mending tests: the repair pass of an orb's pickup, read from the wire
// the experience tests read. Vanilla's ExperienceOrb.repairPlayerItems takes
// a random damaged item carrying a repair_with_xp enchantment from the hands
// and the armour a player holds, repairs it two a point the orb was worth,
// and hands what the repair did not spend to the next item and then to the
// bar — the numbers these tests pin. Most stand one candidate up, so the
// random pick has nothing to decide between; the two-candidate test is
// shaped so whichever the pick takes first, its answer is the same.

func TestAnOrbMendsOnlyABreakableHeldItem(t *testing.T) {
	for _, tc := range []struct {
		name        string
		unbreakable bool
		worth       int
		wantDamage  int32
		wantTotal   int32
	}{
		{"damaged tool", false, 10, 80, 0},
		{"unbreakable tool", true, 5, 100, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, _ := servertest.ExperienceSetup(t)
			srv, c, _ := servertest.JoinAs(t, cfg, "Mender")
			servertest.HoldTicks(t, srv)

			pick := servertest.EnchantedStack(t, "minecraft:diamond_pickaxe", "minecraft:mending", 1)
			pick.Damage = 100
			pick.Unbreakable = tc.unbreakable
			srv.GiveSlot("Mender", player.HotbarSlot, pick)

			w := servertest.NewOrbWatcher(t, c)
			srv.SpawnOrb(0.5, 64, 0.5, tc.worth)
			w.ReadUntilTicks(srv, 240, func() bool {
				_, told := w.Slots[player.HotbarSlot]
				return len(w.Takes) > 0 && (told || tc.unbreakable)
			})

			if len(w.Takes) != 1 {
				t.Fatalf("the orb was taken %d times, want the one pickup of it", len(w.Takes))
			}
			if got := srv.InventorySlot("Mender", player.HotbarSlot).Damage; got != tc.wantDamage {
				t.Errorf("the pickaxe's damage after the pickup = %d, want %d", got, tc.wantDamage)
			}
			if !tc.unbreakable {
				if got := w.Slots[player.HotbarSlot]; got != tc.wantDamage {
					t.Errorf("the slot correction carried damage %d, want %d", got, tc.wantDamage)
				}
			}
			if tc.wantTotal == 0 {
				if len(w.Exps) > 0 {
					report := w.LastExperience()
					t.Errorf("the bar took %d points (level %d, progress %g) of a pickup the pickaxe mended whole",
						report.Total, report.Level, report.Progress)
				}
			} else if got := w.LastExperience().Total; got != tc.wantTotal {
				t.Errorf("experience total after pickup = %d, want %d", got, tc.wantTotal)
			}
		})
	}
}
