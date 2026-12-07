package mobs

import (
	"github.com/golem-mc/golem/internal/server/servertest"

	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
)

func overworldHoldsItem(srv *server.Server, id int32) bool {
	for _, it := range srv.ItemsInDimension("minecraft:overworld") {
		if it.ID == id {
			return true
		}
	}
	return false
}

var lootSkip = servertest.Background.Or(servertest.BlockChanges).Or(servertest.ChunkStream).Or(servertest.EntityMoves).With(
	protocol.IDPlaySoundEffect, protocol.IDPlayWorldEvent, protocol.IDPlaySetEntityMotion,
	protocol.IDPlaySystemChat, protocol.IDPlayEntityMetadata, protocol.IDPlayUpdateAttributes,
	protocol.IDPlayEntityAnimation).Has

func equipmentOf(data []byte) (int32, []servertest.EquipmentEntry) {
	r := protocol.NewReader(data)
	entityID := r.ReadVarInt()
	var entries []servertest.EquipmentEntry
	for {
		raw := r.ReadU8()
		stack, _ := r.ReadSlot()
		entries = append(entries, servertest.EquipmentEntry{Slot: raw & 0x7F, Stack: stack})
		if raw&0x80 == 0 {
			return entityID, entries
		}
	}
}

func waitForLootTaken(t *testing.T, srv *server.Server, c *servertest.Client, mob, item int32, slot uint8, want int32) {
	t.Helper()
	var pickup, removed, dressed bool
	pumpTicks(c, srv, 400, lootSkip, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayPickupItem:
			r := protocol.NewReader(data)
			got, collector, count := r.ReadVarInt(), r.ReadVarInt(), r.ReadVarInt()
			if got != item || collector != mob || count != 1 {
				t.Errorf("the pickup packet was item %d collector %d count %d, want the one item %d flying to %d",
					got, collector, count, item, mob)
			}
			pickup = true
		case protocol.IDPlayRemoveEntities:
			r := protocol.NewReader(data)
			for n := r.ReadVarInt(); n > 0; n-- {
				if r.ReadVarInt() == item {
					removed = true
				}
			}
		case protocol.IDPlayEntityEquipment:
			if entity, entries := equipmentOf(data); entity == mob {
				if got := servertest.EquipEntry(entries, slot); got.ItemID != want || got.Count != 1 {
					t.Errorf("the slot %d tells of %+v, want the item %d the mob took", slot, got, want)
				}
				dressed = true
			}
		}
		return pickup && removed && dressed
	})
	if !pickup {
		t.Errorf("the item %d never flew to the mob, want the Pickup Item packet", item)
	}
	if !removed {
		t.Errorf("the item %d never left the world, want the Remove Entities packet", item)
	}
	if !dressed {
		t.Errorf("the mob %d was never shown the item %d in slot %d, want the Set Equipment packet", mob, want, slot)
	}
	servertest.UntilTicks(t, srv, 100, "condition", func() bool { return !overworldHoldsItem(srv, item) })
}

func TestALootPickingZombieWearsTheHelmetItFinds(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig(), servertest.OpsListing(t, "Looter"))
	srv.SetDayTime(18000) // midnight, so the bare zombie burns nowhere near
	c := connect().Join("Looter")

	c.ChatCommand(`summon minecraft:zombie 8.5 64 8.5 {CanPickUpLoot:1b,NoAI:1b}`)
	zombie := c.ExpectMobSpawn(protocol.EntityTypeZombie)
	item := srv.SpawnItemEntity(8.5, 64.3, 8.5, "minecraft:iron_helmet", 1)
	if item == 0 {
		t.Fatal("the iron helmet could not be laid down")
	}
	waitForLootTaken(t, srv, c, zombie.EntityID, item, protocol.EquipHead, servertest.MustItemID(t, "minecraft:iron_helmet"))
}

func TestALootPickingZombieOutsideSimulationDistanceLeavesTheItem(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = 8, 2
	srv, c := servertest.Join(t, cfg, "Looter", servertest.OpsListing(t, "Looter"))
	srv.SetDayTime(18000)
	servertest.HoldTicks(t, srv)
	c.Settle()
	srv.RunLine(`summon minecraft:zombie 88.5 64 8.5 {CanPickUpLoot:1b,NoAI:1b,PersistenceRequired:1b}`)
	item := srv.SpawnItemEntityDelay(88.5, 64.3, 8.5, "minecraft:iron_helmet", 1, 0)
	servertest.RunTicks(t, srv, 40)
	if !overworldHoldsItem(srv, item) {
		t.Fatal("a zombie outside simulation distance took the item")
	}
	srv.RunLine("tp Looter 86.5 64 8.5")
	servertest.UntilTicks(t, srv, 40, "the zombie takes the item", func() bool { return !overworldHoldsItem(srv, item) })
}
