package combat

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func hurrySword(t *testing.T, srv *server.Server, name string) protocol.ItemStack {
	t.Helper()
	sword := protocol.ItemStack{
		ItemID: servertest.MustItemID(t, "minecraft:diamond_sword"), Count: 1,
	}
	srv.GiveSlot(name, player.HotbarSlot, sword)
	srv.TickSurvival()
	return sword
}

func hurriedBlow(held protocol.ItemStack, strength float64) float64 {
	return rules.AttackDamage(servertest.FistDamageTestBase+float64(registry.AttackDamage(held.ItemID)), false, strength)
}

func TestABlowInsideTheWindowLandsOnlyItsExcess(t *testing.T) {
	t.Parallel()
	srv, c, attackerID := servertest.JoinAs(t, servertest.CombatTestConfig(), "Sash")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()

	servertest.AwaitFullSwing(t, srv, "Sash")
	mobID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)

	srv.StopTick()
	if got := c.Strike(mobID, attackerID); math.Abs(float64(got)-9) > 0.01 {
		c.T.Fatalf("the fist's whole left blow %v health, want the nine", got)
	}

	sword := hurrySword(t, srv, "Sash")
	strength := rules.AttackStrengthScale(0, 4+float64(registry.AttackSpeed(sword.ItemID)))
	swordHit := hurriedBlow(sword, strength)
	c.Attack(mobID)
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayDamageEvent, protocol.IDPlayHurtAnimation,
			protocol.IDPlayEntityEvent, protocol.IDPlaySetEntityMotion,
			protocol.IDPlayEntityMetadata:
			c.T.Fatalf("a blow inside the window was told of like a whole one, packet 0x%02X (% X)", id, data)
		}
	})

	srv.TickMobs(1)
	want := float32(9 - (swordHit - 1))
	if got := servertest.ExpectMobHealth(c, mobID); math.Abs(float64(got-want)) > 0.01 {
		c.T.Errorf("the sword's %v over the last hurt's one left %v health, want the excess's %v",
			swordHit, got, want)
	}
}

func TestAReducedArrowTellsOnlyItsHealth(t *testing.T) {
	t.Parallel()
	srv, c, attackerID := servertest.JoinAs(t, servertest.CombatTestConfig(), "Archer")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()

	servertest.AwaitFullSwing(t, srv, "Archer")
	mobID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	srv.StopTick()
	if got := c.Strike(mobID, attackerID); math.Abs(float64(got)-9) > 0.01 {
		c.T.Fatalf("the fist's whole left blow %v health, want the nine", got)
	}

	srv.ShootArrow(8.5, 64.5, 5.5, -2, 0, 0)
	srv.TickEntities(4)

	var health float32
	seen := false
	c.ReadTicks(srv, 0, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayEntityEvent:
			if protocol.NewReader(data).ReadI32() == mobID {
				c.T.Fatalf("a reduced arrow blow was told of like a whole one, packet 0x%02X", id)
			}
		case protocol.IDPlayDamageEvent, protocol.IDPlayHurtAnimation, protocol.IDPlaySetEntityMotion:
			if protocol.NewReader(data).ReadVarInt() == mobID {
				c.T.Fatalf("a reduced arrow blow was told of like a whole one, packet 0x%02X", id)
			}
		case protocol.IDPlayEntityMetadata:
			if protocol.NewReader(data).ReadVarInt() != mobID {
				return false
			}
			var m servertest.SpawnedMob
			m.EntityID = mobID
			c.ReadMobMetadataInto(&m, data)
			if !seen {
				health, seen = m.Health, true
			}
		}
		return false
	})
	if !seen {
		t.Fatal("the reduced arrow's health never reached the watching client")
	}
	if math.Abs(float64(health)-6) > 0.01 {
		t.Errorf("the reduced arrow left the cow at %v, want the excess's six", health)
	}
}

func TestHasteAndMiningFatigueSetTheSwingsPace(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, effect string
		amp          int32
		speed        float64
	}{
		{"Quick", "minecraft:haste", 49, (4 + float64(registry.AttackSpeed(servertest.MustItemID(t, "minecraft:diamond_sword")))) * (1 + float64(float32(0.1))*50)},
		{"Tired", "minecraft:mining_fatigue", 2, (4 + float64(registry.AttackSpeed(servertest.MustItemID(t, "minecraft:diamond_sword")))) * (1 - float64(float32(0.1))*3)},
	} {
		t.Run(tc.effect, func(t *testing.T) {
			t.Parallel()
			srv, c, attackerID := servertest.JoinAs(t, servertest.CombatTestConfig(), tc.name)
			c.MoveToGround(2.5, 64, 5.5, true)
			c.Settle()
			mobID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
			c.ExpectMobSpawn(protocol.EntityTypeCow)

			srv.StopTick()
			srv.GiveEffect(tc.name, tc.effect, 6000, tc.amp, true)
			c.AwaitMobEffect()
			sword := hurrySword(t, srv, tc.name)
			srv.TickSurvival()
			ticks := srv.AttackTicks(tc.name)
			strength := rules.AttackStrengthScale(int(ticks), tc.speed)
			want := 10 - float32(hurriedBlow(sword, strength))
			if got := c.Strike(mobID, attackerID); math.Abs(float64(got-want)) > 0.01 {
				t.Errorf("health after the %s-paced blow = %v, want %v (strength %v after %d ticks)",
					tc.effect, got, want, strength, ticks)
			}
		})
	}
}

func helmetPlayer(t *testing.T, name string) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c, _ := servertest.JoinAs(t, servertest.SurvivalTestConfig(), name)
	srv.GiveSlot(name, player.ArmorSlot, protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:iron_helmet"), Count: 1})
	c.Settle()
	srv.StopTick()
	return srv, c
}

func TestAHelmetBlowRefusedInsideTheWindowStillWearsTheHelmet(t *testing.T) {
	t.Parallel()
	srv, _ := helmetPlayer(t, "Capped")
	srv.OpenHurtWindow("Capped", 7.5)
	if srv.HurtAs("Capped", 9, rules.DamageTypeFallingAnvil) {
		t.Fatal("a blow softened to 6.75 landed inside a window of 7.5")
	}
	if got := srv.InventorySlot("Capped", player.ArmorSlot); got.Damage == 0 {
		t.Error("the refused blow wore no helmet")
	}
}
