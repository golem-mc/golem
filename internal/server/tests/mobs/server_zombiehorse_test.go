package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestOnlyANaturalZombieHorseCarriesAZombieRider(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.HostileTestConfig(), "Rider")
	c.Settle()
	srv.SetSpawning(false)
	servertest.HoldTicks(t, srv)
	pos := srv.PlayerPosition("Rider")

	natural := srv.SpawnMobNatural("minecraft:zombie_horse", pos.X+6, pos.Y, pos.Z)
	summoned := srv.SpawnMob("minecraft:zombie_horse", pos.X-6, pos.Y, pos.Z)
	servertest.RunTicks(t, srv, 2)

	riders := srv.MobPassengerIDs(natural)
	if len(riders) != 1 {
		t.Fatalf("natural zombie horse has %d riders, want 1", len(riders))
	}
	if got := srv.MobMainHand(riders[0]); got.ItemID != int32(registry.ItemIronSpear) {
		t.Errorf("rider holds item %d, want an iron spear", got.ItemID)
	}
	if got := srv.MobPassengerIDs(summoned); len(got) != 0 {
		t.Errorf("summoned zombie horse has %d riders, want none", len(got))
	}
}

func TestBabyEquineGoldenDandelion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind, sound string
		locked      bool
	}{
		{"zombie_horse", "minecraft:entity.zombie_horse.angry", false},
		{"horse", "minecraft:item.golden_dandelion.use", true},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			const playerName = "Rancher"
			srv, c := servertest.BreedingPlayer(t, "survival", playerName, "minecraft:golden_dandelion", 2,
				servertest.OpsListing(t, playerName))
			c.ChatCommand("summon minecraft:" + tc.kind + ` 1.5 64 2.5 {NoAI:1b,Age:-24000}`)
			spawn := protocol.NewReader(c.ExpectMobPacket(protocol.IDPlaySpawnEntity))
			id := spawn.ReadVarInt()
			c.UseOn(id)
			heard, _, _ := servertest.CollectSoundsSettled(c)
			if got := servertest.CountSounds(heard, tc.sound, protocol.SoundCategoryNeutral) +
				servertest.CountSounds(heard, tc.sound, protocol.SoundCategoryPlayer); got != 1 {
				t.Errorf("%s sounds = %d, want 1", tc.sound, got)
			}
			wantCount := int32(2)
			if tc.locked {
				wantCount = 1
			}
			if held := srv.InventorySlot(playerName, player.HotbarSlot); held.Count != wantCount {
				t.Errorf("dandelions left = %d, want %d", held.Count, wantCount)
			}
			tag, ok := srv.MobSaveTag(id)
			if !ok {
				t.Fatal("missing summoned mob")
			}
			if got := nbt.BoolField(tag, "AgeLocked"); got != tc.locked {
				t.Errorf("AgeLocked = %t, want %t", got, tc.locked)
			}
		})
	}
}
