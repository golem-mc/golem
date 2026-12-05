package mobs

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

func TestMobSaddleEquipmentTracking(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig(), servertest.OpsListing(t, "Smith"))
	actor := connect().Join("Smith")
	servertest.FreezeUntilHeld(t, srv)
	actor.ChatCommand(`summon minecraft:horse 4.5 64 7.5 {NoAI:1b,Tame:1b,equipment:{body:{id:"minecraft:iron_horse_armor",count:1},saddle:{id:"minecraft:saddle",count:1}}}`)
	actor.Settle()
	ids := srv.MobIDsOfKind("minecraft:horse")
	if len(ids) != 1 {
		t.Fatalf("summoned horses = %v, want one", ids)
	}
	id := ids[0]
	watcher := connect().JoinKeeping("Watcher")
	servertest.HoldTicks(t, srv)
	servertest.RunTicks(t, srv, 2)

	const saddleSlot = 7
	saddle := servertest.ItemStack(t, "minecraft:saddle", 1)
	check := func(phase string, pairing bool, stack protocol.ItemStack) {
		t.Helper()
		var want protocol.Buffer
		want.PutVarInt(id)
		if pairing {
			want.PutU8(6 | 0x80)
			want.PutSlot(servertest.ItemStack(t, "minecraft:iron_horse_armor", 1))
		}
		want.PutU8(saddleSlot)
		want.PutSlot(stack)
		packets := 0
		watcher.SettleAndCollect(func(packetID int32, data []byte) {
			if packetID != protocol.IDPlayEntityEquipment || protocol.NewReader(data).ReadVarInt() != id {
				return
			}
			packets++
			if !bytes.Equal(data, want.Bytes()) {
				t.Errorf("%s: equipment payload = %x, want %x", phase, data, want.Bytes())
			}
		})
		if packets != 1 {
			t.Errorf("%s: watcher got %d equipment packets, want one", phase, packets)
		}
	}
	check("pairing", true, saddle)

	selector := "@e[type=minecraft:horse,limit=1]"
	actor.ChatCommand("item replace entity " + selector + ` saddle with minecraft:saddle[minecraft:custom_data={marker:1}]`)
	actor.ChatCommand("item replace entity " + selector + " weapon.mainhand with minecraft:stone")
	actor.Settle()
	watcher.Settle() // The immediate hand update leaves the saddle for the next tick.
	servertest.RunTicks(t, srv, 2)
	saddle.SetCustomData(nbt.Compound{"marker": nbt.Int(1)})
	check("replacement", false, saddle)

	actor.ChatCommand("data remove entity " + selector + " equipment.saddle")
	actor.Settle()
	servertest.RunTicks(t, srv, 2)
	check("removal", false, protocol.ItemStack{})
}

func TestMobEquipmentTickUpdatesEveryWatcher(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig(), servertest.OpsListing(t, "Smith"))
	actor := connect().Join("Smith")
	watcher := connect().Join("Watcher")
	servertest.HoldTicks(t, srv)
	id := srv.SpawnMob("minecraft:cow", 4.5, 64, 7.5)
	if !srv.SetMobNoAI(id) {
		t.Fatal("cow did not spawn")
	}
	actor.Settle()
	watcher.Settle()
	uuid, _ := srv.MobUUID(id)
	check := func(name string, command string, want map[uint8]protocol.ItemStack) {
		t.Helper()
		if command != "" {
			actor.ChatCommand(command)
			actor.Settle()
		}
		servertest.RunTicks(t, srv, 2)
		for i, c := range []*servertest.Client{actor, watcher} {
			packets := 0
			c.SettleAndCollect(func(packetID int32, data []byte) {
				if packetID != protocol.IDPlayEntityEquipment {
					return
				}
				r := protocol.NewReader(data)
				if r.ReadVarInt() != id {
					return
				}
				packets++
				key := fmt.Sprintf("%s/watcher%d", name, i)
				got := map[uint8]protocol.ItemStack{}
				for {
					slot := r.ReadU8()
					stack, ok := r.ReadSlot()
					if !ok {
						t.Fatal("invalid equipment stack")
					}
					got[slot&0x7f] = stack
					if slot&0x80 == 0 {
						break
					}
				}
				if r.Err() != nil || r.Remaining() != 0 {
					t.Fatalf("%s: invalid equipment packet: %v, %d trailing bytes", key, r.Err(), r.Remaining())
				}
				if len(got) != len(want) {
					t.Fatalf("%s: got %d slots, want %d", key, len(got), len(want))
				}
				for slot, stack := range want {
					if actual, ok := got[slot]; !ok || !actual.Equal(stack) {
						t.Errorf("%s: slot %d = %+v, want %+v", key, slot, actual, stack)
					}
				}
			})
			if want == nil && packets != 0 || want != nil && packets != 1 {
				t.Errorf("%s: watcher %d got %d equipment packets", name, i, packets)
			}
		}
	}
	check("bare", "", nil)
	names := []string{"stone", "dirt", "diamond_boots", "diamond_leggings", "diamond_chestplate", "diamond_helmet", "iron_horse_armor"}
	slots := []string{"mainhand", "offhand", "feet", "legs", "chest", "head", "body"}
	want := map[uint8]protocol.ItemStack{}
	equipment := ""
	for i, name := range names {
		if i > 0 {
			equipment += ","
		}
		equipment += fmt.Sprintf(`%s:{id:"minecraft:%s",count:1}`, slots[i], name)
		want[uint8(i)] = servertest.ItemStack(t, "minecraft:"+name, 1)
	}
	check("equipped", "data merge entity "+uuid+" {equipment:{"+equipment+"}}", want)
	check("unchanged", "", nil)
	worn := want[protocol.EquipFeet]
	worn.Damage = 1
	counted := want[protocol.EquipOffHand]
	counted.Count = 2
	check("wear-and-count", `data merge entity `+uuid+` {equipment:{feet:{components:{"minecraft:damage":1}},offhand:{count:2}}}`,
		map[uint8]protocol.ItemStack{protocol.EquipFeet: worn, protocol.EquipOffHand: counted})
	check("unchanged-after-wear", "", nil)
	empty := map[uint8]protocol.ItemStack{}
	for i := range names {
		empty[uint8(i)] = protocol.ItemStack{}
	}
	check("removed", "data modify entity "+uuid+" equipment set value {}", empty)
	check("still-bare", "", nil)
}

func TestFunctionKitSendsPlayerEquipmentOnce(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.LevelName = servertest.PackEnchantments(t, map[string]string{
		"data/kit/function/give.mcfunction": "item replace entity Actor armor.head with diamond_helmet\n" +
			"item replace entity Actor armor.chest with diamond_chestplate\n" +
			"item replace entity Actor weapon.mainhand with stone\n",
	})
	srv, connect := servertest.Start(t, cfg)
	_, watcher, id := servertest.PaintingWatchers(t, connect)
	servertest.HoldTicks(t, srv)
	watcher.Settle()
	srv.RunLine("function kit:give")

	packets := 0
	got := map[uint8]protocol.ItemStack{}
	watcher.ReadTicks(srv, 2, func(packetID int32, data []byte) bool {
		if packetID != protocol.IDPlayEntityEquipment {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != id {
			return false
		}
		packets++
		for {
			slot := r.ReadU8()
			stack, ok := r.ReadSlot()
			if !ok {
				t.Fatal("invalid equipment stack")
			}
			got[slot&0x7f] = stack
			if slot&0x80 == 0 {
				break
			}
		}
		return false
	})
	held := 0
	for _, stack := range got {
		if !stack.Empty() {
			held++
		}
	}
	if packets != 1 || held != 3 {
		t.Fatalf("watcher got %d equipment packets with %d items, want 1 with 3", packets, held)
	}
}
