package entities

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestMobRidesBoatAtItsVehicleAttachment: a NoAI mob aboard a boat or raft
// has its feet at the hull's seat less the mob's own vehicle attachment.
// The wanted heights were measured on vanilla 26.3.
// vanilla: Entity.positionRider, AbstractBoat.getPassengerAttachmentPoint
func TestMobRidesBoatAtItsVehicleAttachment(t *testing.T) {
	t.Parallel()
	srv, _, _ := servertest.BoatPlayer(t, "creative", "Seater", 0)
	servertest.HoldTicks(t, srv)
	const y = 70.0
	for i, tc := range []struct {
		boat, mob string
		drop      float64
	}{
		{"minecraft:oak_boat", "minecraft:zombie", 0.5125},
		{"minecraft:oak_boat", "minecraft:skeleton", 0.5125},
		{"minecraft:bamboo_raft", "minecraft:zombie", 0.2},
	} {
		x := 20.5 + float64(4*i)
		boat := srv.SpawnBoat(x, y, 20.5, tc.boat)
		mob := srv.SpawnMob(tc.mob, x, y+5, 20.5)
		if boat == 0 || mob == 0 {
			t.Fatalf("%s/%s: spawn came to nothing", tc.boat, tc.mob)
		}
		srv.SetMobNoAI(mob)
		if !srv.MountMobOnBoat(mob, boat) {
			t.Fatalf("%s/%s: mount refused", tc.boat, tc.mob)
		}
		servertest.RunTicks(t, srv, 3)
		_, by, _, _, _, _ := srv.BoatState(boat)
		_, my, _, ok := srv.MobPos(mob)
		if !ok {
			t.Fatalf("%s/%s: mob gone", tc.boat, tc.mob)
		}
		if math.Abs(my-(by-tc.drop)) > 1e-4 {
			t.Errorf("%s in %s: feet at y=%v, want boat y %v - %v", tc.mob, tc.boat, my, by, tc.drop)
		}
	}
}
