package combat

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
)

// The strength and weakness effects on a player's melee blow: the blow is
// the attack_damage attribute, so an effect's modifier rides it and every
// caller - a bare fist, a blade, and the sweep the blade raises - reads the
// same number. The zombie's natural two armour points soften what lands, so
// the health each test wants is the blow put through DamageAfterArmour.

func TestAnEffectChangesAMeleeBlow(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		item   string
		effect string
		level  int32
		damage float64
	}{
		{"strength II raises a bare fist to seven", "", "minecraft:strength", 1, 7},
		{"weakness I cuts a diamond sword's seven by four", "minecraft:diamond_sword", "minecraft:weakness", 0, 7 - 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv, c, attacker := servertest.JoinAs(t, servertest.CombatTestConfig(), "Bruiser")
			c.MoveToGround(2.5, 64, 5.5, true)
			c.Settle()

			if tt.item != "" {
				srv.GiveSlot("Bruiser", player.HotbarSlot, protocol.ItemStack{
					ItemID: servertest.MustItemID(t, tt.item), Count: 1,
				})
			}
			srv.GiveEffect("Bruiser", tt.effect, 60, tt.level, false)
			servertest.AwaitFullSwing(t, srv, "Bruiser")
			c.AwaitMobEffect()

			srv.StopTick()
			zombie := srv.SpawnMob("minecraft:zombie", 5.5, 64, 5.5)
			c.ExpectMobSpawn(protocol.EntityTypeZombie)

			want := float32(20 - rules.DamageAfterArmour(tt.damage, 2, 0))
			if got := c.Strike(zombie, attacker); math.Abs(float64(got-want)) > 0.01 {
				t.Errorf("the zombie is left at %v, want %v", got, want)
			}
		})
	}
}

// TestAWeaknessFistOnAMobLandsNothing swings the same clamped-to-nought fist
// at a mob: none of a landed blow's feedback plays, not even the nodamage
// sound a mob's refused hurt answers with.
func TestAWeaknessFistOnAMobLandsNothing(t *testing.T) {
	t.Parallel()
	srv, attacker, watcher := feedbackFixture(t)
	srv.GiveEffect("Fencer", "minecraft:weakness", 60, 0, false)
	servertest.AwaitFullSwing(t, srv, "Fencer")
	cow := feedbackCow(srv, attacker, watcher)

	attacker.Attack(cow)
	for _, c := range []*servertest.Client{attacker, watcher} {
		h := c.HearBlow(cow)
		if len(h.Sounds) != 0 {
			t.Errorf("a zero-damage fist played %v, want no attack sound at all", h.Sounds)
		}
		if len(h.Animations) != 0 {
			t.Errorf("a zero-damage fist animated the cow with %v", h.Animations)
		}
	}
}
