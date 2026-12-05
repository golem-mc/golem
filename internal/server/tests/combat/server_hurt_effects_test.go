package combat

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
)

func TestResistanceScalesAMobsSwing(t *testing.T) {
	t.Parallel()
	srv, c, attacker := servertest.JoinAs(t, servertest.CombatTestConfig(), "Duelist", servertest.OpsListing(t, "Duelist"))
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()

	mobID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.Give("effect give @e[type=minecraft:cow] minecraft:resistance 999 0", mobID)

	srv.GiveSlot("Duelist", player.HotbarSlot, protocol.ItemStack{
		ItemID: servertest.MustItemID(t, "minecraft:diamond_sword"), Count: 1,
	})
	servertest.AwaitFullSwing(t, srv, "Duelist")
	want := 10 - 0.8*servertest.SwordDamage()
	if got := c.Strike(mobID, attacker); math.Abs(float64(got)-want) > 0.01 {
		t.Errorf("the cow with Resistance kept %v health after a whole sword blow, want %v", got, want)
	}
}

func burnTwoCows(t *testing.T, c *servertest.Client, srv *server.Server, setFire func(resistant, plain int32), ticks int) (resistant, plain int32, healths map[int32][]float32) {
	t.Helper()
	resistant = srv.SpawnMob("minecraft:cow", 4.5, 64, 0.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	srv.SetMobNoAI(resistant)
	c.Give("effect give @e[type=minecraft:cow] minecraft:fire_resistance 999 0", resistant)
	plain = srv.SpawnMob("minecraft:cow", 12.5, 64, 0.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	srv.SetMobNoAI(plain)

	srv.StopTick()
	setFire(resistant, plain)

	healths = map[int32][]float32{}
	bodies := map[int32]bool{resistant: true, plain: true}
	for range ticks {
		srv.TickMobs(1)
		c.SettleAndCollect(func(id int32, data []byte) {
			if id != protocol.IDPlayEntityMetadata {
				return
			}
			if m, mine := servertest.ReadBodyMetadata(c, data, bodies); mine && m.HasHealth {
				healths[m.EntityID] = append(healths[m.EntityID], m.Health)
			}
		})
	}
	return resistant, plain, healths
}

func TestFireResistanceSavesABurningMob(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Arsonist", servertest.OpsListing(t, "Arsonist"))
	c.Settle()

	resistant, plain, healths := burnTwoCows(t, c, srv,
		func(resistant, plain int32) { srv.SetMobFire(resistant, 600); srv.SetMobFire(plain, 600) }, 45)
	if got := healths[resistant]; len(got) != 0 {
		t.Errorf("the fire-resistant cow took burning damage %v, want none", got)
	}
	t.Logf("plain burning cow healths: %v", healths[plain])
	if got := healths[plain]; len(got) == 0 || got[len(got)-1] >= 10 {
		t.Errorf("the plain burning cow's health = %v, want it bitten below its ten", got)
	}
}
