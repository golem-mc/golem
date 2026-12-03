package entities

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: LivingEntity.hurtServer, checkTotemDeathProtection
func TestATotemSavesAMannequin(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "TotemHolder")
	c.ChatCommand(`summon mannequin 1.5 64 2.5 {Health:1f,immovable:1b,equipment:{mainhand:{id:"totem_of_undying"}}}`)
	id := awaitMannequin(t, c, srv).id
	mannequinEquipment(t, c, srv, id) // the equipment in the spawn bundle
	srv.SetBlock(4, 64, 2, registry.BlockSculkSensor.DefaultState())
	if phase := sensorPhase(t, srv); phase != "inactive" {
		t.Fatalf("sensor phase before the hit = %q, want inactive", phase)
	}
	c.ChatCommand("damage @e[type=mannequin,limit=1] 100 generic")
	seen := readMannequinHurt(c, srv, id, 3, func(s *mannequinHurtSeen) bool {
		return slices.Contains(s.statuses, protocol.EntityStatusTotem)
	})
	if !seen.damageEvent || !slices.Equal(seen.statuses, []uint8{protocol.EntityStatusTotem}) {
		t.Fatalf("damage event = %v, entity events = %v, want damage and totem events", seen.damageEvent, seen.statuses)
	}
	assertSpentMannequinHand(t, c, srv, id, protocol.EquipMainHand)
	tail := readMannequinHurt(c, srv, id, 0, func(*mannequinHurtSeen) bool { return false })
	for _, sound := range append(seen.sounds, tail.sounds...) {
		if sound == "minecraft:entity.generic.hurt" || sound == "minecraft:entity.generic.death" {
			t.Errorf("a saved mannequin played %s", sound)
		}
	}
	if health := dataOfMannequin(t, c, srv, "Health"); health != "1.0f" {
		t.Errorf("health = %s, want 1.0f", health)
	}
	servertest.UntilTicks(t, srv, 8, "the sensor hears the lethal hit", func() bool {
		return sensorPhase(t, srv) == "active"
	})
	saved := dataOfMannequin(t, c, srv, "active_effects")
	for _, effect := range []string{"regeneration", "absorption", "fire_resistance"} {
		if !strings.Contains(saved, "minecraft:"+effect) {
			t.Errorf("saved effects = %s, missing %s", saved, effect)
		}
	}
}

func assertSpentMannequinHand(t *testing.T, c *servertest.Client, srv *server.Server, id int32, slot uint8) {
	t.Helper()
	got := mannequinEquipment(t, c, srv, id)
	if len(got) != 1 || got[0].Slot != slot || !got[0].Stack.Empty() {
		t.Fatalf("spent hand update = %+v, want only empty slot %d", got, slot)
	}
}

// vanilla: DeathProtection.applyEffects, TeleportRandomlyConsumeEffect.apply
func TestAMannequinAppliesCustomDeathProtectionEffectsInOrder(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "TotemEffects")
	c.ChatCommand("summon mannequin 2.5 65 2.5 {immovable:1b}")
	id := awaitMannequin(t, c, srv).id
	c.ChatCommand(`item replace entity @e[type=mannequin,limit=1] weapon.offhand with stick[death_protection={death_effects:[{type:"play_sound",sound:"entity.warden.heartbeat"},{type:"teleport_randomly",diameter:2.0f},{type:"play_sound",sound:"entity.warden.roar"}]}]`)
	held := mannequinEquipment(t, c, srv, id)
	if got := servertest.EquipEntry(held, protocol.EquipOffHand); got.ItemID != int32(registry.ItemStick) {
		t.Fatalf("offhand = %+v, want the death-protection stick", got)
	}
	c.ChatCommand("damage @e[type=mannequin,limit=1] 100 generic")
	seen := readMannequinHurt(c, srv, id, 5, func(s *mannequinHurtSeen) bool {
		return slices.Contains(s.statuses, protocol.EntityStatusTotem)
	})
	if want := []uint8{protocol.EntityStatusTeleportParticles, protocol.EntityStatusTotem}; !slices.Equal(seen.statuses, want) {
		t.Errorf("entity events = %v, want %v", seen.statuses, want)
	}
	want := []string{"minecraft:entity.warden.heartbeat", "minecraft:item.chorus_fruit.teleport", "minecraft:entity.warden.roar"}
	var sounds []string
	for _, sound := range seen.sounds {
		if slices.Contains(want, sound) {
			sounds = append(sounds, sound)
		}
	}
	if !slices.Equal(sounds, want) {
		t.Errorf("death-protection sounds = %v, want %v in order", sounds, want)
	}
	assertSpentMannequinHand(t, c, srv, id, protocol.EquipOffHand)
	x, z := mannequinHorizontalPosition(t, c, srv)
	if x == 2.5 && z == 2.5 || math.Abs(x-2.5) > 1 || math.Abs(z-2.5) > 1 {
		t.Errorf("teleported to (%v,%v), want a new position within one block of (2.5,2.5)", x, z)
	}
}

// vanilla: LivingEntity.knockback
func TestAMannequinsKnockbackResistanceStopsAPunch(t *testing.T) {
	t.Parallel()
	for _, resist := range []bool{false, true} {
		t.Run(map[bool]string{false: "free", true: "resistant"}[resist], func(t *testing.T) {
			t.Parallel()
			punchWithResistance(t, resist)
		})
	}
}

func punchWithResistance(t *testing.T, resist bool) {
	srv, c := joinMannequinOp(t, "Puncher")
	id := summonPunchable(t, c, srv, "Puncher")
	if resist {
		c.ChatCommand("attribute @e[type=mannequin,limit=1] minecraft:knockback_resistance base set 1")
	}
	x0, z0 := mannequinHorizontalPosition(t, c, srv)
	c.Attack(id)
	seen := readMannequinHurt(c, srv, id, 3, func(s *mannequinHurtSeen) bool { return s.damageEvent })
	if !seen.damageEvent || seen.causeID != c.PlayerEntityID+1 {
		t.Fatalf("punch damage event = %v with cause %d, want the attacker", seen.damageEvent, seen.causeID)
	}
	servertest.RunTicks(t, srv, 10)
	x1, z1 := mannequinHorizontalPosition(t, c, srv)
	moved := math.Abs(x1-x0)+math.Abs(z1-z0) > 1e-6
	if moved == resist {
		t.Errorf("resistance=%v: moved=%v (%v,%v -> %v,%v)", resist, moved, x0, z0, x1, z1)
	}
}

func mannequinHorizontalPosition(t *testing.T, c *servertest.Client, srv *server.Server) (float64, float64) {
	t.Helper()
	x, gotX := mannequinData(t, c, srv, "Pos[0]")
	z, gotZ := mannequinData(t, c, srv, "Pos[2]")
	if !gotX || !gotZ {
		t.Fatalf("mannequin position: read X = %v, read Z = %v", gotX, gotZ)
	}
	return x, z
}
