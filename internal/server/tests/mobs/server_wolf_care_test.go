package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func giveHand(t *testing.T, srv *server.Server, name, item string, count int32) {
	t.Helper()
	srv.GiveSlot(name, player.HotbarSlot, protocol.ItemStack{ItemID: servertest.MustItemID(t, item), Count: count})
}

func wolfState(t *testing.T, srv *server.Server, id int32) server.TestWolf {
	t.Helper()
	st, ok := srv.WolfState(id)
	if !ok {
		t.Fatal("the wolf is not in the herd")
	}
	return st
}

func TestMeatHealsAHurtTameWolfByTwiceItsNutrition(t *testing.T) {
	t.Parallel()
	srv, c := wolfScene(t, "Owner")
	id := srv.SpawnMob(wolfType, 1.5, 64, 0.5)
	srv.SetMobNoAI(id)
	srv.TameMobFor(id, "Owner")
	srv.SetMobHealth(id, 10)
	giveHand(t, srv, "Owner", "minecraft:cooked_beef", 8) // nutrition 8

	c.UseOn(id)
	c.Settle()
	if hp, _ := srv.MobHealth(id); hp != 26 {
		t.Errorf("health after a steak = %v, want 26", hp)
	}
	if left := srv.InventorySlot("Owner", player.HotbarSlot).Count; left != 7 {
		t.Errorf("steaks left = %d, want 7", left)
	}
	if tamable(t, srv, id).OrderedToSit {
		t.Error("feeding toggled the sitting")
	}
	srv.SetMobHealth(id, 35)
	c.UseOn(id)
	c.Settle()
	if hp, _ := srv.MobHealth(id); hp != 40 {
		t.Errorf("health after the last steak = %v, want the 40 maximum", hp)
	}
	c.UseOn(id)
	c.Settle()
	if left := srv.InventorySlot("Owner", player.HotbarSlot).Count; left != 5 {
		t.Errorf("steaks left = %d, want 5 after a heal and a love feeding", left)
	}
	var loving int
	for _, m := range srv.Mobs() {
		if m.ID == id {
			loving = m.InLove
		}
	}
	if loving <= 0 {
		t.Error("a full-health tame wolf fed meat is not in love")
	}
}

func TestTwoFedTameWolvesBreedATamePup(t *testing.T) {
	t.Parallel()
	srv, c := wolfScene(t, "Owner")
	a := srv.SpawnMob(wolfType, 1.5, 64, 2.5)
	b := srv.SpawnMob(wolfType, 2.5, 64, 2.5)
	srv.SetWolfVariant(a, "minecraft:ashen", "red")
	srv.SetWolfVariant(b, "minecraft:rusty", "yellow")
	srv.TameMobFor(a, "Owner")
	srv.TameMobFor(b, "Owner")
	srv.SetMobHealth(a, 40)
	srv.SetMobHealth(b, 40)
	giveHand(t, srv, "Owner", "minecraft:beef", 8)
	c.UseOn(a)
	c.UseOn(b)
	c.Settle()

	var pup server.TestMob
	servertest.UntilTicks(t, srv, 400, "a pup", func() bool {
		for _, m := range srv.Mobs() {
			if m.Kind == wolfType && m.ID != a && m.ID != b {
				pup = m
				return true
			}
		}
		return false
	})
	if !pup.Baby {
		t.Error("the pup is not a baby")
	}
	if pup.Variant != "minecraft:ashen" && pup.Variant != "minecraft:rusty" {
		t.Errorf("pup variant = %q, want a parent's", pup.Variant)
	}
	st := tamable(t, srv, pup.ID)
	if !st.Tame || st.Owner != protocol.OfflineUUID("Owner").String() {
		t.Errorf("pup tame state = %+v, want tame and owned by the parents' owner", st)
	}
	if got := wolfState(t, srv, pup.ID).Collar; got != "orange" {
		t.Errorf("pup collar = %q, want red and yellow mixed to orange", got)
	}
	if hp := wolfState(t, srv, pup.ID).Health; hp != 40 {
		t.Errorf("pup health = %v, want a tame wolf's 40", hp)
	}
}
