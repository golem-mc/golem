package combat

import (
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func strikeMovingVictim(t *testing.T, held protocol.ItemStack, onGround bool, v [3]float64, prep ...func(fencer *servertest.Client)) []float64 {
	t.Helper()
	srv, connect := servertest.Start(t, servertest.CombatTestConfig(), servertest.OpsListing(t, "Fencer"))
	victim := connect()
	victimID := victim.JoinAs("Victim")
	y := 64.0
	if !onGround {
		y = 64.5
	}
	victim.MoveToGround(4.5, y, 5.5, onGround)
	victim.Settle()
	fencer := connect().Join("Fencer")
	fencer.MoveToGrounded(2.5, 64, 5.5, -90, 0, true)
	fencer.MoveToGrounded(2.5, 64, 5.5, -90, 0, true)
	fencer.Settle()
	for _, p := range prep {
		p(fencer)
	}
	if held.Count > 0 {
		srv.GiveSlot("Fencer", player.HotbarSlot, held)
	}
	servertest.AwaitFullSwing(t, srv, "Fencer")

	servertest.HoldTicks(t, srv)
	victim.Settle()
	srv.SetPlayerVelocity("Victim", v[0], v[1], v[2])
	fencer.Attack(victimID)
	servertest.PollUntil(t, 10*time.Second, func() bool {
		return srv.AttackTicks("Fencer") < servertest.SwingRecovered
	})
	var shove []float64
	victim.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlaySetEntityMotion {
			return
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() == victimID {
			x, y, z := r.ReadLpVec3()
			shove = []float64{x, y, z}
		}
	})
	return shove
}

func TestAnAirborneVictimKeepsItsVerticalVelocity(t *testing.T) {
	t.Parallel()
	shove := strikeMovingVictim(t, protocol.ItemStack{}, false, [3]float64{0.3, -0.2, 0.1})
	wantShove(t, shove, [3]float64{0.15 + 0.4, -0.2, 0.05}, "the airborne victim")
}

func TestAGroundedVictimsVelocityIsHalvedByEachKnockback(t *testing.T) {
	t.Parallel()
	sword := servertest.EnchantedStack(t, "minecraft:iron_sword", "minecraft:knockback", 1)
	shove := strikeMovingVictim(t, sword, true, [3]float64{0.4, 0, 0})
	wantShove(t, shove, [3]float64{(0.2+0.4)/2 + 0.5, 0.4, 0}, "the grounded victim")
}
