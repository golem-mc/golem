package combat

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func swiftnessPotion(t *testing.T) protocol.ItemStack {
	t.Helper()
	var value protocol.Buffer
	value.PutBool(true)
	value.PutVarInt(13)
	value.PutBool(false) // no custom colour
	value.PutVarInt(0)   // no custom effects
	value.PutBool(false) // no custom name
	return protocol.ItemStack{
		ItemID: servertest.MustItemID(t, "minecraft:potion"), Count: 1,
		Raw: []protocol.RawComponent{
			{Type: protocol.DataComponentPotionContents, Data: value.Bytes()},
		},
	}
}

func brewedPotion(t *testing.T, id int32) protocol.ItemStack {
	t.Helper()
	var value protocol.Buffer
	value.PutBool(true)
	value.PutVarInt(id)
	value.PutBool(false) // no custom colour
	value.PutVarInt(0)   // no custom effects
	value.PutBool(false) // no custom name
	return protocol.ItemStack{
		ItemID: servertest.MustItemID(t, "minecraft:potion"), Count: 1,
		Raw: []protocol.RawComponent{
			{Type: protocol.DataComponentPotionContents, Data: value.Bytes()},
		},
	}
}

func waterBottle(t *testing.T) protocol.ItemStack {
	t.Helper()
	var value protocol.Buffer
	value.PutBool(true)
	value.PutVarInt(0)   // water
	value.PutBool(false) // no custom colour
	value.PutVarInt(0)   // no custom effects
	value.PutBool(false) // no custom name
	return protocol.ItemStack{
		ItemID: servertest.MustItemID(t, "minecraft:potion"), Count: 1,
		Raw: []protocol.RawComponent{
			{Type: protocol.DataComponentPotionContents, Data: value.Bytes()},
		},
	}
}

func TestDrinkingAWaterBottleUsesItUpAndLeavesTheBottle(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.SurvivalTestConfig(), "Drinker")
	c.Settle()

	srv.GiveSlot("Drinker", player.HotbarSlot, waterBottle(t))
	c.UseItemRightClicks(protocol.HandMain)

	bottle := servertest.MustItemID(t, "minecraft:glass_bottle")
	servertest.UntilTicks(t, srv, 100, "condition", func() bool {
		got := srv.InventorySlot("Drinker", player.HotbarSlot)
		return got.ItemID == bottle && got.Count == 1
	})
}

func TestDrinkingASwiftnessPotionAppliesItsEffectsAndLeavesTheBottle(t *testing.T) {
	t.Parallel()
	srv, c, id := servertest.JoinAs(t, servertest.SurvivalTestConfig(), "Drinker")
	c.Settle()

	srv.GiveSlot("Drinker", player.HotbarSlot, swiftnessPotion(t))
	c.UseItemRightClicks(protocol.HandMain)
	c.ExpectHandState(id, protocol.EntityFlagHandActive)

	if got, want := c.AwaitMobEffect(), (servertest.MobEffect{
		Entity: id, Effect: registry.MustMobEffect("minecraft:speed"),
		Amplifier: 0, Duration: 3600, Flags: 0x02 | 0x04 | 0x08,
	}); got != want {
		t.Errorf("update mob effect = %+v, want %+v", got, want)
	}
	bottle := servertest.MustItemID(t, "minecraft:glass_bottle")
	servertest.UntilTicks(t, srv, 100, "condition", func() bool {
		got := srv.InventorySlot("Drinker", player.HotbarSlot)
		return got.ItemID == bottle && got.Count == 1
	})
}

func TestPotionContentsSurviveARestart(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()

	srv, c := servertest.Join(t, cfg, "Drinker")
	c.Settle()
	srv.GiveSlot("Drinker", player.HotbarSlot, swiftnessPotion(t))
	c.Settle()
	srv.Shutdown()

	restarted := *cfg
	srv, again, id := servertest.JoinAs(t, &restarted, "Drinker")
	again.Settle()

	potion := servertest.MustItemID(t, "minecraft:potion")
	kept := srv.InventorySlot("Drinker", player.HotbarSlot)
	if kept.ItemID != potion || kept.Count != 1 {
		t.Fatalf("the rejoined hotbar holds %+v, want the potion that was put away", kept)
	}
	contents, ok := kept.PotionContentsOf()
	if !ok || contents.Potion != registry.MustPotion("minecraft:swiftness") {
		t.Fatalf("the rejoined potion's contents = %+v, %v; want swiftness", contents, ok)
	}

	again.UseItemRightClicks(protocol.HandMain)
	if got, want := again.AwaitMobEffect(), (servertest.MobEffect{
		Entity: id, Effect: registry.MustMobEffect("minecraft:speed"),
		Amplifier: 0, Duration: 3600, Flags: 0x02 | 0x04 | 0x08,
	}); got != want {
		t.Errorf("update mob effect = %+v, want %+v", got, want)
	}
}

func TestDrinkingAHealingPotionHealsAtOnceAndTellsNoEffect(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.SurvivalTestConfig(), "Healed")
	c.Settle()
	srv.StopTick()
	c.Settle()

	srv.SetHealth("Healed", 10)
	srv.SetFood("Healed", 6)
	srv.GiveSlot("Healed", player.HotbarSlot, brewedPotion(t, 24)) // healing
	c.Settle()

	c.UseItemRightClicks(protocol.HandMain)
	c.Settle()
	for range 40 {
		srv.TickSurvival()
	}

	if got := srv.PlayerHealth("Healed"); got != 14 {
		t.Errorf("health after the healing potion = %v, want 14", got)
	}
	var updates, removals, healths int
	c.SettleAndCollect(func(packetID int32, data []byte) {
		switch packetID {
		case protocol.IDPlayUpdateMobEffect:
			updates++
		case protocol.IDPlayRemoveMobEffect:
			removals++
		case protocol.IDPlaySetHealth:
			healths++
		}
	})
	if updates != 0 || removals != 0 {
		t.Errorf("the instant heal sent %d effect updates and %d removals, want none", updates, removals)
	}
	if healths == 0 {
		t.Error("the instant heal sent no Set Health")
	}
}

func TestDrinkingAHarmingPotionKillsWithIndirectMagic(t *testing.T) {
	t.Parallel()
	srv, c, id := servertest.JoinAs(t, servertest.SurvivalTestConfig(), "Doomed")
	c.Settle()
	srv.StopTick()
	c.Settle()

	srv.SetGameRule("keep_inventory", true)
	srv.SetHealth("Doomed", 2)
	srv.SetFood("Doomed", 6)
	srv.GiveSlot("Doomed", player.HotbarSlot, brewedPotion(t, 26)) // harming
	srv.TickSurvival()
	c.Settle()

	c.UseItemRightClicks(protocol.HandMain)
	c.Settle()
	for range 40 {
		srv.TickSurvival()
	}

	if got := srv.PlayerHealth("Doomed"); got != 0 {
		t.Errorf("health after the harming potion = %v, want 0", got)
	}
	message := protocol.Text{
		Translate: "death.attack.indirectMagic",
		With:      []protocol.Text{servertest.PlayerDisplayComponent("Doomed"), servertest.PlayerDisplayComponent("Doomed")},
	}
	health := protocol.NewReader(c.ExpectWithinTicks(srv, 180, protocol.IDPlaySetHealth))
	if got := health.ReadF32(); got != 0 {
		t.Errorf("health at the death = %v, want 0", got)
	}
	c.ExpectDamageEvent(id, "minecraft:indirect_magic", id+1) // indirectMagic(drinker, drinker)
	c.ExpectHurtAnimation(id)
	c.ExpectCombatDeath(id, message)
	c.ExpectDeathMessage(message)
	c.Disconnect()
}
