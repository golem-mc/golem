package mobs

import (
	"github.com/golem-mc/golem/internal/server/servertest"

	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const fullMoonMidnight = 64*24000 + 18000

func spawnGroup(c *servertest.Client, wantType int32) (int32, []servertest.EquipmentEntry) {
	c.T.Helper()
	spawn := protocol.NewReader(c.ExpectMobPacket(protocol.IDPlaySpawnEntity))
	id := spawn.ReadVarInt()
	spawn.ReadUUID()
	if got := spawn.ReadVarInt(); got != wantType {
		c.T.Errorf("spawned entity type = %d, want %d", got, wantType)
	}
	if err := spawn.Err(); err != nil {
		c.T.Fatalf("spawn entity: %v", err)
	}
	c.ExpectMobPacket(protocol.IDPlayEntityMetadata)

	var entries []servertest.EquipmentEntry
	for gotID, data := range c.Stream() {
		c.T.Helper()
		switch gotID {
		case protocol.IDPlayEntityEquipment:
			r := protocol.NewReader(data)
			if got := r.ReadVarInt(); got != id {
				c.T.Fatalf("equipment for entity %d while reading the spawn of %d", got, id)
			}
			for {
				raw := r.ReadU8()
				stack, _ := r.ReadSlot()
				entries = append(entries, servertest.EquipmentEntry{Slot: raw & 0x7F, Stack: stack})
				if raw&0x80 == 0 {
					break
				}
			}
			if err := r.Err(); err != nil {
				c.T.Fatalf("spawn equipment: %v", err)
			}
		case protocol.IDPlayUpdateAttributes:
			if got := protocol.NewReader(data).ReadVarInt(); got != id {
				c.T.Fatalf("attributes for entity %d while reading the spawn of %d", got, id)
			}
			return id, entries
		}
		if servertest.HostileSkip(gotID) {
			continue
		}
		c.T.Fatalf("unexpected packet 0x%02X in the spawn grouping of %d", gotID, id)
	}
	c.T.Fatalf("the spawn grouping of %d never finished", id)
	return 0, nil
}

func helmetItemIDs(t *testing.T) map[int32]bool {
	t.Helper()
	helmets := map[int32]bool{}
	for _, name := range []string{
		"minecraft:leather_helmet", "minecraft:copper_helmet", "minecraft:golden_helmet",
		"minecraft:chainmail_helmet", "minecraft:iron_helmet", "minecraft:diamond_helmet",
	} {
		helmets[servertest.MustItemID(t, name)] = true
	}
	return helmets
}

func zombieToolItemIDs(t *testing.T) map[int32]bool {
	t.Helper()
	tools := map[int32]bool{}
	for _, name := range []string{"minecraft:iron_sword", "minecraft:iron_spear", "minecraft:iron_shovel"} {
		tools[servertest.MustItemID(t, name)] = true
	}
	return tools
}

func slotsAbove(slot uint8) []uint8 {
	switch slot {
	case protocol.EquipFeet:
		return []uint8{protocol.EquipLegs, protocol.EquipChest, protocol.EquipHead}
	case protocol.EquipLegs:
		return []uint8{protocol.EquipChest, protocol.EquipHead}
	case protocol.EquipChest:
		return []uint8{protocol.EquipHead}
	}
	return nil
}

func TestSpawnedZombiesArriveWearingArmour(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig()
	srv, connect := servertest.Start(t, cfg)
	srv.SetDifficulty(rules.DifficultyHard)
	srv.SetDayTime(fullMoonMidnight)
	c := connect().Join("Quartermaster")
	c.Settle()

	srv.StopTick()

	helmets := helmetItemIDs(t)
	tools := zombieToolItemIDs(t)
	const spawns = 60
	var armoured, tooled int
	for i := range spawns {
		srv.SpawnMob("minecraft:zombie", 4.5+float64(i%10), 64, 8.5+float64(i/10))
		id, entries := spawnGroup(c, protocol.EntityTypeZombie)
		if id == 0 {
			t.Fatal("a spawned zombie carries no entity ID")
		}
		if head := servertest.EquipEntry(entries, protocol.EquipHead); !head.Empty() {
			if !helmets[head.ItemID] {
				name, _ := registry.ItemName(head.ItemID)
				t.Errorf("a spawned zombie wears %s on its head, want one of the six helmets", name)
			}
			armoured++
			for _, slot := range []uint8{protocol.EquipFeet, protocol.EquipLegs, protocol.EquipChest} {
				if piece := servertest.EquipEntry(entries, slot); !piece.Empty() {
					for _, above := range slotsAbove(slot) {
						if servertest.EquipEntry(entries, above).Empty() {
							t.Errorf("a spawned zombie wears a piece at slot %d with the slot %d above it bare", slot, above)
						}
					}
				}
			}
		} else {
			for _, piece := range entries {
				if piece.Slot != protocol.EquipMainHand {
					t.Errorf("a spawned zombie with no helmet carries slot %d, want no armour below a bare head", piece.Slot)
				}
			}
		}
		if held := servertest.EquipEntry(entries, protocol.EquipMainHand); !held.Empty() {
			if !tools[held.ItemID] {
				name, _ := registry.ItemName(held.ItemID)
				t.Errorf("a spawned zombie holds %s, want the iron sword, spear or shovel", name)
			}
			tooled++
		}
	}
	if armoured == 0 {
		t.Errorf("none of %d spawned zombies wore armour, want some dressed by the hard moonlit roll", spawns)
	}
	if tooled == 0 {
		t.Errorf("none of %d spawned zombies held an iron tool, want some armed by the hard roll", spawns)
	}
}
