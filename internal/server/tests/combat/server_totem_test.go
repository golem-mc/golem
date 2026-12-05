package combat

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func totemStack(t *testing.T) protocol.ItemStack {
	t.Helper()
	id, ok := registry.ItemID("minecraft:totem_of_undying")
	if !ok {
		t.Fatal("the item registry has no totem of undying")
	}
	return protocol.ItemStack{ItemID: id, Count: 1}
}

func TestATotemOfUndyingSavesFromALethalBlow(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalConfig()

	srv, connect := servertest.Start(t, cfg)
	watcher := connect()
	watcher.JoinAs("Watcher")

	holder := connect()
	holderID := holder.JoinAs("Holder")
	if got := watcher.ExpectPlayerAdded("Holder"); got != holderID {
		t.Fatalf("entity ID disagreement: watcher saw %d, holder is %d", got, holderID)
	}
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Holder")

	srv.StopTick()

	srv.GiveSlot("Holder", player.HotbarSlot, totemStack(t))
	if !srv.Hurt("Holder", 40) {
		t.Fatal("the blow did not land")
	}

	if got := servertest.ExpectEmptiedSlot(holder); got != player.HotbarSlot {
		t.Errorf("the spent slot = %d, want the hotbar's %d", got, player.HotbarSlot)
	}
	holder.ExpectMobEffectAdded(holderID, registry.MustMobEffect("minecraft:regeneration"), 1, 900)
	holder.ExpectMobEffectAdded(holderID, registry.MustMobEffect("minecraft:absorption"), 1, 100)
	holder.ExpectMobEffectAdded(holderID, registry.MustMobEffect("minecraft:fire_resistance"), 0, 800)
	holder.ExpectEntityEvent(holderID, protocol.EntityStatusTotem)
	if got := holder.ExpectHealth(); got.Health != 1 || got.Food != 20 || got.Saturation != 5 {
		t.Errorf("bar after the save = %v health, %v food, %v saturation, want 1 with the bar fed",
			got.Health, got.Food, got.Saturation)
	}
	holder.ExpectDamageEvent(holderID, "minecraft:mob_attack", 1)

	entries := watcher.ExpectEquipment(holderID)
	if got := servertest.EquipEntry(entries, 0); !got.Empty() {
		t.Errorf("the watcher was shown the main hand holding %+v after the totem was spent", got)
	}
	watcher.ExpectEntityEvent(holderID, protocol.EntityStatusTotem)
	watcher.ExpectDamageEvent(holderID, "minecraft:mob_attack", 1)

	if got := srv.PlayerHealth("Holder"); got != 1 {
		t.Errorf("health after the save = %v, want 1", got)
	}
	if got := srv.InventorySlot("Holder", player.HotbarSlot); !got.Empty() {
		t.Errorf("the hand still holds %+v after the save", got)
	}
}

func TestTheMainHandTotemIsSpentBeforeTheOffHand(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalConfig()

	srv, c := servertest.Join(t, cfg, "Holder")
	srv.StopTick()

	srv.GiveSlot("Holder", player.HotbarSlot, totemStack(t))
	srv.GiveSlot("Holder", player.OffHandSlot, totemStack(t))
	holderID := c.PlayerEntityID
	if !srv.Hurt("Holder", 25) {
		t.Fatal("the blow did not land")
	}
	if got := servertest.ExpectEmptiedSlot(c); got != player.HotbarSlot {
		t.Errorf("the first spent slot = %d, want the main hand's %d", got, player.HotbarSlot)
	}
	if got := srv.InventorySlot("Holder", player.OffHandSlot); got.Count != 1 {
		t.Errorf("the offhand totem = %+v after a main-hand save, want one left", got)
	}
	c.ExpectMobEffectAdded(holderID, registry.MustMobEffect("minecraft:regeneration"), 1, 900)
	c.ExpectMobEffectAdded(holderID, registry.MustMobEffect("minecraft:absorption"), 1, 100)
	c.ExpectMobEffectAdded(holderID, registry.MustMobEffect("minecraft:fire_resistance"), 0, 800)
	c.ExpectEntityEvent(holderID, protocol.EntityStatusTotem)
	if got := c.ExpectHealth(); got.Health != 1 {
		t.Errorf("bar after the first save = %v, want 1", got.Health)
	}
	c.ExpectDamageEvent(holderID, "minecraft:mob_attack", 1)
	c.ExpectHurtAnimation(holderID)

	if !srv.Hurt("Holder", 100) {
		t.Fatal("the second blow was dropped by the first's window")
	}
	if got := servertest.ExpectEmptiedSlot(c); got != player.OffHandSlot {
		t.Errorf("the second spent slot = %d, want the offhand's %d", got, player.OffHandSlot)
	}
	want := []int32{
		registry.MustMobEffect("minecraft:regeneration"),
		registry.MustMobEffect("minecraft:fire_resistance"),
		registry.MustMobEffect("minecraft:absorption"),
	}
	for _, effect := range want {
		if got := c.ExpectMobEffectRemoved(holderID); got != effect {
			t.Errorf("cleared effect = %d, want %d", got, effect)
		}
	}
	c.ExpectMobEffectAdded(holderID, registry.MustMobEffect("minecraft:regeneration"), 1, 900)
	c.ExpectMobEffectAdded(holderID, registry.MustMobEffect("minecraft:absorption"), 1, 100)
	c.ExpectMobEffectAdded(holderID, registry.MustMobEffect("minecraft:fire_resistance"), 0, 800)
	c.ExpectEntityEvent(holderID, protocol.EntityStatusTotem)
	if got := srv.PlayerHealth("Holder"); got != 1 {
		t.Errorf("health after the offhand's save = %v, want 1", got)
	}

	if !srv.Hurt("Holder", 150) {
		t.Fatal("the third blow was dropped by the second's window")
	}
	if got := srv.PlayerHealth("Holder"); got != 0 {
		t.Errorf("health after a third blow past both totems = %v, want 0", got)
	}
}

func TestKillStillKillsThroughATotem(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalConfig()

	srv, c, entityID := servertest.JoinAs(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	srv.GiveSlot("Testificate", player.HotbarSlot, totemStack(t))

	c.ChatCommand("kill")
	killMessage := protocol.Text{
		Translate: "death.attack.genericKill",
		With:      []protocol.Text{servertest.PlayerDisplayComponent("Testificate")},
	}
	servertest.ExpectDeathSequence(t, c, entityID, killMessage)
}
