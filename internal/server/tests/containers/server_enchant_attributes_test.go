package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

const (
	attrBurningTime                  = 10
	attrExplosionKnockbackResistance = 12
)

type wornPiece struct {
	slot  int
	stack protocol.ItemStack
}

func dressAndAwait(srv *server.Server, c *servertest.Client, name string, id int32, worn []wornPiece, attribute int32, mods int) {
	c.T.Helper()
	for _, p := range worn {
		srv.GiveSlot(name, p.slot, p.stack)
	}
	if mods > 0 {
		c.AwaitAttributes(id, attribute, func(e servertest.AttrEntry) bool { return len(e.Modifiers) == mods })
	}
}

func brokenStack(t *testing.T, stack protocol.ItemStack) protocol.ItemStack {
	t.Helper()
	stack.Damage = registry.MaxDamage(stack.ItemID)
	if stack.Damage <= 0 {
		t.Fatalf("item %d has no durability", stack.ItemID)
	}
	return stack
}

func blastPush(t *testing.T, name string, worn []wornPiece, awaitBurning bool, mods int) float64 {
	t.Helper()
	srv, c, id := servertest.JoinAs(t, servertest.HostileTestConfig(), name)
	attribute := int32(attrExplosionKnockbackResistance)
	if awaitBurning {
		attribute = attrBurningTime
	}
	dressAndAwait(srv, c, name, id, worn, attribute, mods)
	c.MoveTo(3.5, 64, 0.5, 0, 0)
	c.Settle()
	srv.RunExplosion(0.5, 64.5, 0.5, 4)
	var push float64
	if !c.ReadTicks(srv, 200, func(id int32, data []byte) bool {
		if id != protocol.IDPlayExplosion {
			return false
		}
		boom := servertest.ReadExplosion(c, data)
		if !boom.Pushed {
			t.Fatal("the blast pushed nobody")
		}
		push = boom.KX
		return true
	}) {
		t.Fatal("no Explosion packet arrived")
	}
	return push
}

func TestBlastProtectionShrinksTheBlastPush(t *testing.T) {
	t.Parallel()
	chest := func() protocol.ItemStack {
		return servertest.EnchantedStack(t, "minecraft:diamond_chestplate", "minecraft:blast_protection", 4)
	}
	bare := blastPush(t, "Bare", nil, false, 0)
	if bare <= 0 {
		t.Fatalf("the unarmoured push is %v, want a push away from the blast", bare)
	}
	one := blastPush(t, "OnePiece", []wornPiece{{player.ArmorSlot + 1, chest()}}, false, 1)
	if want := bare * 0.4; math.Abs(one-want) > 1e-6 {
		t.Errorf("one Blast Protection IV piece pushes %v, want 40%% of %v", one, bare)
	}
	set := blastPush(t, "FullSet", []wornPiece{
		{player.ArmorSlot, servertest.EnchantedStack(t, "minecraft:diamond_helmet", "minecraft:blast_protection", 4)},
		{player.ArmorSlot + 1, chest()},
		{player.ArmorSlot + 2, servertest.EnchantedStack(t, "minecraft:diamond_leggings", "minecraft:blast_protection", 4)},
		{player.ArmorSlot + 3, servertest.EnchantedStack(t, "minecraft:diamond_boots", "minecraft:blast_protection", 4)},
	}, false, 4)
	if set != 0 {
		t.Errorf("a full Blast Protection IV set pushes %v, want none", set)
	}
	broken := blastPush(t, "Broken", []wornPiece{
		{player.ArmorSlot + 1, brokenStack(t, chest())},
		{player.ArmorSlot + 3, servertest.EnchantedStack(t, "minecraft:diamond_boots", "minecraft:fire_protection", 1)},
	}, true, 1)
	if math.Abs(broken-bare) > 1e-6 {
		t.Errorf("a broken Blast Protection IV chestplate pushes %v, want the bare %v", broken, bare)
	}
}

func windChargeLift(t *testing.T, name string, worn []wornPiece, mods int) float64 {
	t.Helper()
	srv, c, id := servertest.JoinAs(t, servertest.BowTestConfig(), name)
	dressAndAwait(srv, c, name, id, worn, attrExplosionKnockbackResistance, mods)
	srv.GiveSlot(name, 36, protocol.ItemStack{ItemID: servertest.MustItem("minecraft:wind_charge"), Count: 4})
	c.MoveTo(0.5, 64, 0.5, 0, 90)
	c.Settle()
	servertest.UseHeld(c, 0, 90)
	var lift float64
	if c.ReadTicks(srv, 60, func(id int32, data []byte) bool {
		if id == protocol.IDPlayExplosion {
			b := servertest.ReadWindBurst(c, data)
			if !b.Pushed {
				t.Fatal("the burst pushed nobody")
			}
			lift = b.KY
			return true
		}
		return false
	}) {
		return lift
	}
	t.Fatal("the charge never burst")
	return 0
}

func mobBlastPush(t *testing.T, chest *protocol.ItemStack) float64 {
	t.Helper()
	srv, c, _ := servertest.JoinAs(t, servertest.HostileTestConfig(), "Watcher")
	c.MoveToGround(0.5, 64, 10.5, true)
	c.Settle()
	srv.StopTick()
	cow := srv.SpawnMob("minecraft:cow", 6.5, 64, 0.5)
	if chest != nil {
		srv.SetMobWorn(cow, 2, *chest)
	}
	before, _, _, ok := srv.MobVelocity(cow)
	if !ok {
		t.Fatal("the cow is not in the herd")
	}
	srv.BlastAt(0.5, 64, 0.5, 4)
	after, _, _, ok := srv.MobVelocity(cow)
	if !ok {
		t.Fatal("the cow is not in the herd after the blast")
	}
	return after - before
}

func TestFireProtectionShortensAPlayersBurn(t *testing.T) {
	t.Parallel()
	srv, c, id := servertest.JoinAs(t, servertest.HostileTestConfig(), "Boots")
	dressAndAwait(srv, c, "Boots", id, []wornPiece{
		{player.ArmorSlot + 3, servertest.EnchantedStack(t, "minecraft:diamond_boots", "minecraft:fire_protection", 4)},
	}, attrBurningTime, 1)
	srv.IgnitePlayer("Boots", 160)
	if got := srv.PlayerFire("Boots"); got != 64 {
		t.Errorf("Fire Protection IV boots left a burn of %d ticks, want 64", got)
	}
}
