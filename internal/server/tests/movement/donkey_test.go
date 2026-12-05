package movement

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func equineSummon(t *testing.T, kind, tag string) (rider *servertest.Client, id int32, srv *server.Server) {
	t.Helper()
	s, connect := servertest.Start(t, servertest.MobTestConfig(), servertest.OpsListing(t, "Rider"))
	rider = connect()
	rider.Join("Rider")
	rider.MoveToGround(2.5, 64, 5.5, true)
	rider.Settle()
	s.StopTick()
	rider.ChatCommand("summon " + kind + " 5.5 64 5.5 " + tag)
	want, ok := registry.EntityTypeID(kind)
	if !ok {
		t.Fatalf("the entity registry has no %s", kind)
	}
	for pid, data := range rider.Packets(servertest.ExpectTimeout) {
		if pid != protocol.IDPlaySpawnEntity {
			continue
		}
		r := protocol.NewReader(data)
		entityID := r.ReadVarInt()
		r.ReadUUID()
		if r.ReadVarInt() == want {
			return rider, entityID, s
		}
	}
	t.Fatalf("no %s spawned", kind)
	return nil, 0, nil
}

func chestFlag(data []byte) int {
	r := protocol.NewReader(data)
	r.ReadVarInt()
	m, _ := servertest.ReadMetadata(r)
	if e := servertest.MetaOf(m, protocol.MetadataIndexChestedHorseChest); e != nil && e.Typ == protocol.MetadataBoolean {
		if e.FlagVal {
			return 1
		}
		return 0
	}
	return -1
}

func giveEquineItem(srv *server.Server, rider *servertest.Client, name string) {
	id, _ := registry.ItemID(name)
	srv.GiveSlot("Rider", player.HotbarSlot, protocol.ItemStack{ItemID: id, Count: 1})
	rider.Settle()
}

func TestDonkeyAndMuleSpawnCarryingTheirChest(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"minecraft:donkey", "minecraft:mule"} {
		rider, _, _ := equineSummon(t, kind, "{Tame:1b,ChestedHorse:1b}")
		chest := -1
		for id, data := range rider.Packets(servertest.ExpectTimeout) {
			if id == protocol.IDPlayEntityMetadata {
				if chest = chestFlag(data); chest >= 0 {
					break
				}
			}
		}
		if chest != 1 {
			t.Errorf("%s spawned with chest flag %d, want 1", kind, chest)
		}
	}
}

func TestAChestOnATameDonkeyIsFittedAndSpent(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"minecraft:donkey", "minecraft:mule"} {
		rider, id, srv := equineSummon(t, kind, "{Tame:1b}")
		giveEquineItem(srv, rider, "minecraft:chest")
		rider.UseOn(id)
		chest := -1
		record := func(pid int32, data []byte) {
			if pid == protocol.IDPlayEntityMetadata {
				if c := chestFlag(data); c >= 0 {
					chest = c
				}
			}
		}
		rider.SettleAndCollect(record)
		srv.TickMobs(1)
		rider.SettleAndCollect(record)
		if chest != 1 {
			t.Errorf("%s: chest flag after the click %d, want 1", kind, chest)
		}
		if got := srv.InventorySlot("Rider", player.HotbarSlot); got.Count != 0 {
			t.Errorf("%s: hand holds %d chests after fitting one, want 0", kind, got.Count)
		}
	}
}
