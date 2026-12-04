package survival

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestFallResetEffects(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		id         int32
		wantHealth float32
	}{
		{"slow_falling", registry.MobEffectSlowFalling, 20},
		{"levitation", registry.MobEffectLevitation, 20},
		{"speed", registry.MobEffectSpeed, 14},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Default()
			cfg.OnlineMode = false
			srv, c, id := servertest.JoinAs(t, cfg, "Faller", servertest.OpsListing(t, "Faller"))
			servertest.HoldTicks(t, srv)

			// Bank five blocks before applying the effect, then land four
			// blocks lower so the last step alone could cause damage.
			c.MoveToGround(0.5, 73, 0.5, false)
			c.MoveToGround(0.5, 68, 0.5, false)
			c.ChatCommand("effect give @s " + tc.name + " infinite")
			c.ExpectMobEffectAdded(id, tc.id, 0, effect.Infinite)
			c.MoveToGround(0.5, 64, 0.5, true)

			if tc.wantHealth == 20 {
				c.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlayDamageEvent, protocol.IDPlaySetHealth))
			} else {
				data := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySetHealth)
				if got := protocol.NewReader(data).ReadF32(); got != tc.wantHealth {
					t.Errorf("health after landing = %v, want %v", got, tc.wantHealth)
				}
			}
		})
	}
}
