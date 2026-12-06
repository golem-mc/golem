package mobs

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

func TestTheKillerBunnyIsNamedAndBites(t *testing.T) {
	t.Parallel()
	const name = "Hunter"
	srv, c := servertest.BreedingPlayer(t, "survival", name, "", 0, servertest.OpsListing(t, name))
	c.ChatCommand("summon minecraft:rabbit 3.5 64 0.5 {RabbitType:99}")
	killer := c.ExpectMobSpawn(protocol.EntityTypeRabbit)
	if killer.RabbitType != 99 {
		t.Fatalf("variant %d, want 99", killer.RabbitType)
	}
	if name, ok := killer.Name.(nbt.Compound); !ok || name["translate"] != nbt.String("entity.minecraft.killer_bunny") {
		t.Errorf("name %v, want the entity.minecraft.killer_bunny translation", killer.Name)
	}
	var bit, hurt bool
	c.ReadTicks(srv, 300, func(packetID int32, data []byte) bool {
		if packetID == protocol.IDPlayDamageEvent {
			hurt = true
		}
		if packetID != protocol.IDPlaySoundEffect {
			return false
		}
		sound, category, _, _, _, _, _ := servertest.ReadAmbient(t, data)
		if sound == "minecraft:entity.rabbit.attack" {
			bit = true
			if !hurt {
				t.Error("the attack sound played before the bite's damage event")
			}
			if category != protocol.SoundCategoryHostile {
				t.Errorf("the attack sound played in category %d, want hostile", category)
			}
		}
		return bit
	})
	if !bit {
		t.Error("the killer bunny never bit the player within 300 ticks")
	}
}

func TestRabbitHurtSoundCategoryFollowsTheVariant(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		variant  int
		category int32
	}{
		{99, protocol.SoundCategoryHostile},
		{1, protocol.SoundCategoryNeutral},
	} {
		t.Run(fmt.Sprint(tc.variant), func(t *testing.T) {
			t.Parallel()
			const name = "Hunter"
			srv, c := servertest.BreedingPlayer(t, "survival", name, "", 0, servertest.OpsListing(t, name))
			c.ChatCommand(fmt.Sprintf("summon minecraft:rabbit 3.5 64 0.5 {RabbitType:%d,NoAI:1b}", tc.variant))
			c.ExpectMobSpawn(protocol.EntityTypeRabbit)
			c.ChatCommand("damage @e[type=minecraft:rabbit,limit=1,sort=nearest] 1")
			got := int32(-1)
			c.ReadTicks(srv, 20, func(packetID int32, data []byte) bool {
				if packetID != protocol.IDPlaySoundEffect {
					return false
				}
				sound, category, _, _, _, _, _ := servertest.ReadAmbient(t, data)
				if sound == "minecraft:entity.rabbit.hurt" {
					got = category
				}
				return got >= 0
			})
			if got != tc.category {
				t.Errorf("hurt sound category %d, want %d", got, tc.category)
			}
		})
	}
}
