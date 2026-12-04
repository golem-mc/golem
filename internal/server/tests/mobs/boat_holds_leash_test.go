package mobs

import (
	"fmt"
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestABoatSwingsOnItsLeash(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		distance          int
		yaw4, yaw5, yaw80 float64
		x80               float64
	}{
		{distance: 7, yaw4: 35.3, yaw5: 38.8, yaw80: 43.1, x80: 6.689},
		{distance: 11, yaw80: 119.1, x80: 6.647},
	} {
		t.Run(fmt.Sprint(tc.distance), func(t *testing.T) {
			srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder")
			c.MoveToGround(2.5, 64, 5.5, true)
			c.Settle()
			servertest.HoldTicks(t, srv)
			srv.RunLine(`fill 0 63 0 13 63 4 minecraft:grass_block`)
			srv.RunLine(`setblock 1 64 1 minecraft:oak_fence`)
			srv.RunLine(fmt.Sprintf(`summon minecraft:oak_boat %d.5 64 1.5 {Rotation:[0f,0f],leash:[I;1,64,1]}`, 1+tc.distance))
			ids := srv.BoatIDs()
			if len(ids) != 1 {
				t.Fatalf("boats = %v, want one", ids)
			}
			if tc.yaw4 != 0 {
				servertest.RunTicks(t, srv, 4)
				_, _, _, yaw, _, ok := srv.BoatState(ids[0])
				if !ok || math.Abs(yaw-tc.yaw4) > 0.5 {
					t.Errorf("after 4 ticks yaw = %.3f (found %v), want %.1f", yaw, ok, tc.yaw4)
				}
				servertest.RunTicks(t, srv, 1)
				_, _, _, yaw, _, ok = srv.BoatState(ids[0])
				if !ok || math.Abs(yaw-tc.yaw5) > 0.5 {
					t.Errorf("after 5 ticks yaw = %.3f (found %v), want %.1f", yaw, ok, tc.yaw5)
				}
				servertest.RunTicks(t, srv, 75)
			} else {
				servertest.RunTicks(t, srv, 80)
			}
			x, _, _, yaw, _, ok := srv.BoatState(ids[0])
			if !ok || math.Abs(yaw-tc.yaw80) > 0.5 || math.Abs(x-1-tc.x80) > 0.01 {
				t.Errorf("after 80 ticks yaw = %.3f and x from fence = %.3f (found %v), want %.1f and %.3f", yaw, x-1, ok, tc.yaw80, tc.x80)
			}
		})
	}
}

func TestAHappyGhastPullsABoatByFourPoints(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		noAI int
		x    float64
	}{
		{name: "moving", x: 8.2811},
		{name: "no_ai", noAI: 1, x: 8.2481},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder")
			c.MoveToGround(2.5, 64, 5.5, true)
			c.Settle()
			servertest.HoldTicks(t, srv)
			srv.RunLine(`summon minecraft:oak_boat 8.5 64 1.5 {Rotation:[0f,0f],leash:{UUID:[I;1,2,3,4]}}`)
			srv.RunLine(fmt.Sprintf(`summon minecraft:happy_ghast 1.5 64 1.5 {UUID:[I;1,2,3,4],Rotation:[90f,0f],NoAI:%db,Motion:[0.5d,0d,0d]}`, tc.noAI))
			ids := srv.BoatIDs()
			if len(ids) != 1 {
				t.Fatalf("boats = %v, want one", ids)
			}
			servertest.RunTicks(t, srv, 1)
			x, _, _, yaw, _, ok := srv.BoatState(ids[0])
			if !ok || math.Abs(x-tc.x) > 0.001 || math.Abs(yaw-13.2315) > 0.01 {
				t.Errorf("after 1 tick x = %.4f and yaw = %.4f (found %v), want %.4f and 13.2315", x, yaw, ok, tc.x)
			}
		})
	}
}

// TestABoatPullsABoatLeashedToIt summons a boat and, eight blocks east, one
// whose lead names the first by UUID, and finds the second drawn in.
// vanilla: Leashable.restoreLeashFromSave, Leashable.tickLeash
func TestABoatPullsABoatLeashedToIt(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	// Blue ice leaves the hulls the slip a lead's pull needs to reach them.
	srv.RunLine(`fill -2 63 -2 12 63 3 minecraft:blue_ice`)
	srv.RunLine(`summon minecraft:oak_boat 0.5 64 0.5 {UUID:[I;1,2,3,4]}`)
	srv.RunLine(`summon minecraft:oak_boat 8.5 64 0.5 {leash:{UUID:[I;1,2,3,4]}}`)
	ids := srv.BoatIDs()
	if len(ids) != 2 {
		t.Fatalf("boats = %v, want two", ids)
	}
	// The hull slides on past the one that holds it and shoves it, so the
	// pull shows as the closest the two come, not where they rest.
	closest := math.Inf(1)
	for range 8 {
		servertest.RunTicks(t, srv, 5)
		x0, _, z0, _, _, _ := srv.BoatState(ids[0])
		x1, _, z1, _, _, _ := srv.BoatState(ids[1])
		closest = math.Min(closest, math.Hypot(x1-x0, z1-z0))
	}
	if closest > 2 {
		t.Errorf("the led boat came no nearer than %.2f blocks to its holder, want within 2", closest)
	}
}

// TestASneakingClickOnABoatTiesTheLedMobToIt leads a pig, sneak-uses a boat
// and finds the pig's lead held by the boat.
// vanilla: Entity.interact, Leashable.leashableInArea
func TestASneakingClickOnABoatTiesTheLedMobToIt(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()
	srv.StopTick()
	giveLead(t, srv, "Herder", 1)
	pig := srv.SpawnMob("minecraft:pig", 5.5, 64, 5.5)
	boat := srv.SpawnBoat(3.5, 64, 7.5, "minecraft:oak_boat")
	c.ExpectMobSpawn(protocol.EntityTypePig)
	servertest.AwaitBoatSpawn(c, protocol.EntityTypeOakBoat)
	c.UseOn(pig)
	c.ExpectLinkPacket()
	c.UseOnSneaking(boat)
	if attached, holding := c.ExpectLinkPacket(); attached != pig || holding != boat {
		t.Fatalf("the sneaking click links (%d, %d), want (%d, %d)", attached, holding, pig, boat)
	}
	if holder, _ := srv.MobLeashHolder(pig); holder != boat {
		t.Errorf("the pig's holder = %d, want the boat %d", holder, boat)
	}
	srv.TickMobs(5)
	if holder, _ := srv.MobLeashHolder(pig); holder != boat {
		t.Errorf("after ticks the pig's holder = %d, want the boat %d", holder, boat)
	}
}
