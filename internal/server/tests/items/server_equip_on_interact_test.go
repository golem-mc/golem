package items

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func equipmentUpdates(t *testing.T, srv *server.Server, w *servertest.WindowedClient, id int32, n int, wireSlot uint8) []protocol.ItemStack {
	t.Helper()
	var updates []protocol.ItemStack
	w.ReadTicks(srv, n, func(pid int32, data []byte) bool {
		if pid != protocol.IDPlayEntityEquipment {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != id {
			return false
		}
		for {
			slot := r.ReadU8()
			stack, _ := r.ReadSlot()
			if slot&0x7F == wireSlot {
				updates = append(updates, stack)
			}
			if slot&0x80 == 0 || r.Err() != nil {
				break
			}
		}
		return false
	})
	return updates
}

func TestEquipOnInteractPutsTheHelmetOnAZombie(t *testing.T) {
	t.Parallel()
	srv, w := smallWindowed(t)
	w.MoveToGround(2.5, 64, 5.5, true)
	w.Settle()
	id := srv.SpawnMob("minecraft:zombie", 4.5, 64, 5.5)
	srv.SetMobNoAI(id)
	w.ExpectMobSpawn(protocol.EntityTypeZombie)
	for _, tc := range []struct {
		name, restriction string
		equips            bool
	}{
		{"omitted", "", true},
		{"empty", ",allowed_entities:[]", false},
		{"zombie", `,allowed_entities:["minecraft:zombie"]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv.SetMobWorn(id, protocol.EquipHead-protocol.EquipFeet, protocol.ItemStack{})
			item := `diamond_helmet[equippable={slot:"head",equip_on_interact:true` + tc.restriction + `}]`
			if out := srv.RunRconLine("item replace entity Testificate weapon.mainhand with " + item); len(out) != 1 || out[0].Translate != "commands.item.entity.replace.success.single.known_item" {
				t.Fatalf("giving %s: %v", item, out)
			}
			w.UseOn(id)
			heads := equipmentUpdates(t, srv, w, id, 2, 5)
			worn := srv.MobEquipment(id, "head")
			if !tc.equips {
				if !worn.Empty() {
					t.Errorf("zombie head = %+v, want empty", worn)
				}
				expectSlot(t, srv, player.HotbarSlot, "minecraft:diamond_helmet")
				return
			}
			helmet := servertest.MustItemID(t, "minecraft:diamond_helmet")
			if len(heads) == 0 || heads[len(heads)-1].ItemID != helmet {
				t.Errorf("head updates %+v, want the diamond helmet", heads)
			}
			if worn.ItemID != helmet || worn.Count != 1 {
				t.Errorf("zombie head = %+v, want one diamond helmet", worn)
			}
			expectSlot(t, srv, player.HotbarSlot, "")
		})
	}
}
