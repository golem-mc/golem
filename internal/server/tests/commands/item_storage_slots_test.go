package commands

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: ContainerEntity.getChestVehicleSlot, AbstractChestedHorse.getSlot,
// AbstractHorse.getSlot, AbstractVillager.getSlot
func TestItemStorageSlots(t *testing.T) {
	t.Parallel()
	srv, _ := dialItem(t, "Testificate")
	servertest.HoldTicks(t, srv)
	item := func(want, cmd string) {
		t.Helper()
		replies := srv.RunLine(cmd)
		if len(replies) == 0 {
			t.Fatalf("%s: no reply", cmd)
		}
		got := replies[0]
		if len(got.Extra) > 0 { // an error wraps its message
			got = got.Extra[0]
		}
		if !strings.HasPrefix(got.Translate, want) {
			t.Fatalf("%s = %+v, want %s", cmd, replies, want)
		}
	}
	query := func(target, path, want string) {
		t.Helper()
		if got := plainQuery(t, srv, "data get entity "+target+" "+path, "commands.data.entity.query"); !strings.Contains(got, want) {
			t.Fatalf("data get %s = %q, want %s", path, got, want)
		}
	}
	const set, none, refused = "commands.item.entity.replace.success", "commands.item.target.no_such_slot", "commands.item.target.failed.known_item"

	srv.RunLine("summon chest_minecart 3.5 64 3.5 {NoAI:1b,Tags:[\"cart\"]}")
	srv.RunLine("summon mule 5.5 64 3.5 {NoAI:1b,Tame:1b,Tags:[\"mule\"]}")
	srv.RunLine("summon villager 7.5 64 3.5 {NoAI:1b,Tags:[\"vil\"]}")
	cart, mule, villager := "@e[tag=cart,limit=1]", "@e[tag=mule,limit=1]", "@e[tag=vil,limit=1]"

	item(set, "item replace entity "+cart+" container.5 with stone")
	item(none, "item replace entity "+cart+" container.27 with stone")
	query(cart, "Items", "stone")

	item(none, "item replace entity "+mule+" horse.3 with stone")
	item(refused, "item replace entity "+mule+" horse.chest with dirt")
	item(set, "item replace entity "+mule+" horse.chest with chest")
	item(set, "item replace entity "+mule+" horse.3 with stone")
	query(mule, "ChestedHorse", "1b")
	query(mule, "Items", "stone")
	item(set, "item replace entity "+mule+" horse.chest with air")
	query(mule, "ChestedHorse", "0b")
	item(none, "item replace entity "+mule+" horse.3 with stone")

	item(set, "item replace entity "+villager+" mob.inventory.7 with stone")
	query(villager, "Inventory", "stone")
}
