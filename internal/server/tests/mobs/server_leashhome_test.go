package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	server "github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func aHomeCowTiedToTheHolder(t *testing.T, srv *server.Server, c *servertest.Client) int32 {
	t.Helper()
	giveLead(t, srv, "Herder", 1)
	cowID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	if !srv.RestrictMob(cowID, 5, 64, 5, 4) {
		t.Fatal("the cow was not found to restrict")
	}
	if _, _, _, _, set, ok := srv.MobHome(cowID); !ok || !set {
		t.Fatalf("the restricted cow's home is set %t (mob found %t), want one", set, ok)
	}
	c.UseOn(cowID)
	if _, holding := c.ExpectLinkPacket(); holding != c.PlayerEntityID {
		t.Fatalf("the tie holds entity %d, want the holder", holding)
	}
	return cowID
}

func homeGone(srv *server.Server, cowID int32) bool {
	_, _, _, _, set, ok := srv.MobHome(cowID)
	return ok && !set
}

func TestALeadComingOffClearsTheLeashedMobsHome(t *testing.T) {
	for _, tc := range []struct {
		name string
		boat bool
		off  func(srv *server.Server, c *servertest.Client, boatID int32)
	}{
		{"a snapped lead", false, func(srv *server.Server, c *servertest.Client, _ int32) {
			c.MoveToGround(-7.5, 64, 5.5, true)
			c.Settle()
			srv.TickMobs(2)
		}},
		{"a killed holder", false, func(srv *server.Server, c *servertest.Client, _ int32) {
			srv.Hurt("Herder", 1000)
			srv.TickMobs(2)
		}},
		{"a boarding mob", true, func(srv *server.Server, c *servertest.Client, _ int32) {
			srv.TickBoats(1)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder")
			c.MoveToGround(2.5, 64, 5.5, true)
			c.Settle()
			srv.StopTick()

			var boatID int32
			if tc.boat {
				boatID = srv.SpawnBoat(5.5, 64, 5.5, "minecraft:oak_boat")
				if boatID == 0 {
					t.Fatal("SpawnBoat came to nothing")
				}
				srv.TickBoats(1)
				servertest.AwaitBoatSpawn(c, protocol.EntityTypeOakBoat)
			}

			cowID := aHomeCowTiedToTheHolder(t, srv, c)
			tc.off(srv, c, boatID)

			if tc.boat {
				if got := srv.BoatPassengerIDs(boatID); len(got) != 1 || got[0] != cowID {
					t.Fatalf("the boat's passengers = %v, want the cow %d pushed aboard", got, cowID)
				}
			}
			drop := c.ExpectLeashDrop()
			if drop.Stack.ItemID != servertest.ItemIDOrDie(t, "minecraft:lead") || drop.Stack.Count != 1 {
				t.Errorf("the dropped lead = %+v, want one lead", drop.Stack)
			}
			if attached, holding := c.ExpectLinkPacket(); attached != cowID || holding != 0 {
				t.Errorf("the detach links (%d, %d), want the cow %d held by none", attached, holding, cowID)
			}
			if !homeGone(srv, cowID) {
				t.Error("the cow kept its home after its lead came off")
			}
		})
	}
}
