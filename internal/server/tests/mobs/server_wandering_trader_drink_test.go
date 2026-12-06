package mobs

import (
	"slices"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

const (
	traderKind        = "minecraft:wandering_trader"
	traderDisappeared = "minecraft:entity.wandering_trader.disappeared"
	traderReappeared  = "minecraft:entity.wandering_trader.reappeared"
)

type traderWire struct {
	hand    protocol.ItemStack
	flags   uint8
	hands   uint8
	sounds  []string
	handHad []protocol.ItemStack
}

func (w *traderWire) read(c *servertest.Client, id int32, packetID int32, data []byte) {
	r := protocol.NewReader(data)
	switch packetID {
	case protocol.IDPlayEntityMetadata:
		if r.ReadVarInt() != id {
			return
		}
		m, _ := servertest.ReadMetadata(r)
		if e := servertest.MetaOf(m, protocol.MetadataIndexEntityFlags); e != nil && e.Typ == protocol.MetadataByte {
			w.flags = e.ByteVal
		}
		if e := servertest.MetaOf(m, protocol.MetadataIndexHandState); e != nil && e.Typ == protocol.MetadataByte {
			w.hands = e.ByteVal
		}
	case protocol.IDPlayEntityEquipment:
		if r.ReadVarInt() != id {
			return
		}
		for {
			raw := r.ReadU8()
			stack, _ := r.ReadSlot()
			if raw&0x7F == protocol.EquipMainHand {
				w.hand = stack
				w.handHad = append(w.handHad, stack)
			}
			if raw&0x80 == 0 {
				break
			}
		}
	case protocol.IDPlaySoundEffect:
		name, _, _, _, _, _, _ := servertest.ReadAmbient(c.T, data)
		w.sounds = append(w.sounds, name)
	}
}

func (w *traderWire) heard(name string) bool {
	return slices.Contains(w.sounds, name)
}

func (w *traderWire) held(item int32) bool {
	for _, s := range w.handHad {
		if s.ItemID == item {
			return true
		}
	}
	return false
}

func TestAWanderingTraderDrinksInvisibilityAtNightAndMilkByDay(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.HostileTestConfig(), "Trader")
	srv.SetDayTime(18000)
	servertest.HoldTicks(t, srv)
	id := srv.SpawnMob(traderKind, 4.5, 64, 4.5)
	potion := servertest.MustItemID(t, "minecraft:potion")
	milk := servertest.MustItemID(t, "minecraft:milk_bucket")

	var interacts []string
	srv.ObserveGameEvents(func(event string, _, _, _ float64) {
		if strings.HasPrefix(event, "minecraft:item_interact_") {
			interacts = append(interacts, event)
		}
	})
	var w traderWire
	var activeWithPotion bool
	read := func(pid int32, data []byte) bool {
		w.read(c, id, pid, data)
		if w.hand.ItemID == potion && w.hands&protocol.EntityFlagHandActive != 0 {
			activeWithPotion = true
		}
		return false
	}
	c.ReadTicks(srv, 150, read)
	if !w.held(potion) || !activeWithPotion {
		t.Errorf("no potion in the main hand with the hand-active bit (held %v, active %v)", w.held(potion), activeWithPotion)
	}
	if want := []string{"minecraft:item_interact_start", "minecraft:item_interact_finish"}; !slices.Equal(interacts, want) {
		t.Errorf("game events after the invisibility drink = %v, want %v", interacts, want)
	}
	if !w.heard(traderDisappeared) {
		t.Errorf("no %s sound at night; heard %v", traderDisappeared, w.sounds)
	}
	if w.flags&protocol.EntityFlagInvisible == 0 {
		t.Errorf("shared flags %#x at night after the drink, want the invisible bit", w.flags)
	}
	if w.hand.ItemID != 0 || w.hands&protocol.EntityFlagHandActive != 0 {
		t.Errorf("after the drink the hand holds item %d with hand state %#x, want it empty and idle", w.hand.ItemID, w.hands)
	}

	srv.SetDayTime(1000)
	c.ReadTicks(srv, 150, read)
	if !w.held(milk) {
		t.Error("no milk in the main hand by day")
	}
	if !w.heard(traderReappeared) {
		t.Errorf("no %s sound by day; heard %v", traderReappeared, w.sounds)
	}
	if w.flags&protocol.EntityFlagInvisible != 0 {
		t.Errorf("shared flags %#x by day after the milk, want the invisible bit cleared", w.flags)
	}
}
