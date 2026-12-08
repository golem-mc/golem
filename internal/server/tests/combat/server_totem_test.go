package combat

import (
	"math"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestCustomDeathProtectionTeleportsAndPlaysSound(t *testing.T) {
	t.Parallel()
	const chorus = "minecraft:item.chorus_fruit.teleport"
	const bell = "minecraft:block.bell.use"
	const stick = `stick[minecraft:death_protection={death_effects:[{type:"minecraft:teleport_randomly",diameter:16},{type:"minecraft:play_sound",sound:"minecraft:block.bell.use"}]}]`
	for _, holder := range []string{"player", "fox"} {
		t.Run(holder, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.SurvivalConfig()
			cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
			srv, c := servertest.Join(t, cfg, "Holder", servertest.OpsListing(t, "Holder"))
			servertest.HoldTicks(t, srv)
			target, id := "@s", c.PlayerEntityID
			category, teleportSound := int32(protocol.SoundCategoryPlayer), chorus
			var stand int32
			var damageAtStart atomic.Bool
			if holder == "fox" {
				c.MoveToGround(8, 64, 8, true)
				c.ChatCommand("summon fox 8 73 8 {NoAI:1b,NoGravity:1b}")
				id = c.ExpectMobSpawn(protocol.EntityTypeFox).EntityID
				target = "@e[type=fox,limit=1]"
				stand = srv.SpawnArmorStand(8, 73, 8)
				c.ChatCommand("ride " + target + " mount @e[type=armor_stand,limit=1]")
				if got := servertest.AwaitPassengersFor(c, stand); !slices.Equal(got, []int32{id}) {
					t.Fatalf("stand passengers before damage = %v, want [%d]", got, id)
				}
				category, teleportSound = protocol.SoundCategoryNeutral, "minecraft:entity.fox.teleport"
			} else {
				c.MoveToGround(8, 73, 8, false)
				srv.ObserveGameEvents(func(event string, x, y, z float64) {
					if event == "minecraft:entity_damage" {
						damageAtStart.Store(x == 8 && y == 73 && z == 8)
					}
				})
			}
			c.ChatCommand("item replace entity " + target + " weapon.mainhand with " + stick)
			c.ChatCommand("damage " + target + " 100 generic")
			var sounds []string
			var bellAt [3]int32
			dismounted := false
			saved := c.ReadTicks(srv, 0, func(packet int32, data []byte) bool {
				switch packet {
				case protocol.IDPlaySetPassengers:
					vehicle, riders := servertest.ReadPassengers(c, data)
					if vehicle == stand && len(riders) == 0 && len(sounds) == 0 {
						dismounted = true
					}
				case protocol.IDPlaySoundEffect:
					name, source, x, y, z, _, _ := servertest.ReadAmbient(t, data)
					if source == category && (name == bell || name == teleportSound) {
						sounds = append(sounds, name)
						if name == bell {
							bellAt = [3]int32{x, y, z}
						}
					}
				case protocol.IDPlayEntityEvent:
					r := protocol.NewReader(data)
					return r.ReadI32() == id && r.ReadU8() == protocol.EntityStatusTotem
				}
				return false
			})
			if !saved || !slices.Equal(sounds, []string{teleportSound, bell}) {
				t.Errorf("totem animation = %v, sounds before it = %v, want %s then %s", saved, sounds, teleportSound, bell)
			}
			pos := srv.PlayerPosition("Holder")
			x, y, z, health := pos.X, pos.Y, pos.Z, srv.PlayerHealth("Holder")
			if holder == "fox" {
				x, y, z, _ = srv.MobPos(id)
				health, _ = srv.MobHealth(id)
				if !dismounted {
					t.Error("stand did not release its passenger before the teleport sound")
				}
			} else if !damageAtStart.Load() {
				t.Error("missing entity_damage at the hit position")
			}
			if want := [3]int32{int32(math.Floor(x))*8 + 4, int32(math.Floor(y))*8 + 4, int32(math.Floor(z))*8 + 4}; bellAt != want {
				t.Errorf("bell position = %v, want %v at the destination", bellAt, want)
			}
			if health != 1 || x == 8 && z == 8 || math.Abs(x-8) > 8 || math.Abs(z-8) > 8 {
				t.Errorf("health = %v, position = (%v, %v), want half a heart at a new position within the teleport diameter", health, x, z)
			}
		})
	}
}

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

	if held := servertest.EquipEntry(watcher.ExpectEquipment(holderID), 0); !held.Empty() {
		t.Errorf("watcher saw %+v in hand after the save, want it spent", held)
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
