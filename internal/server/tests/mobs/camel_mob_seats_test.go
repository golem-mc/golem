package mobs

import (
	"math"
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// Mobs on a camel sit by their own index, and an animal sits 0.2 further
// along when the camel carries two, all scaled by the camel's scale.
// vanilla: Camel.getPassengerAttachmentPoint
func TestCamelMobPassengerSeats(t *testing.T) {
	t.Parallel()
	const floor, camelZ = 64, 12.5
	cases := []struct {
		name            string
		first, second   string // passenger kinds in list order
		scale           float64
		firstZ, secondZ float64 // offsets from the camel
	}{
		{"mobs", "zombie", "skeleton", 1, 0.5, -0.7},
		{"animal behind", "zombie", "cow", 1, 0.5, -0.5},
		{"animal ahead", "cow", "zombie", 1, 0.7, -0.7},
		{"scaled animal behind", "zombie", "cow", 1.5, 0.75, -0.75},
	}
	cfg := servertest.HostileTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Watcher")
	servertest.HoldTicks(t, srv)
	c.MoveToGround(0.5, floor, 0.5, true)
	for _, tc := range cases {
		srv.RunLine(`summon camel 0.5 64 12.5 {NoAI:1b,NoGravity:1b,Rotation:[0f,0f],attributes:[{id:"scale",base:` +
			ftoa(tc.scale) + `d}],Passengers:[{id:"` + tc.first + `",NoAI:1b},{id:"` + tc.second + `",NoAI:1b}]}`)
		servertest.RunTicks(t, srv, 1)
		for i, kind := range []string{tc.first, tc.second} {
			ids := srv.MobIDsOfKind("minecraft:" + kind)
			if len(ids) != 1 {
				t.Fatalf("%s: %s mobs = %v", tc.name, kind, ids)
			}
			_, _, z, ok := srv.MobPos(ids[0])
			if !ok {
				t.Fatalf("%s: no %s position", tc.name, kind)
			}
			want := camelZ + []float64{tc.firstZ, tc.secondZ}[i]
			if math.Abs(z-want) > 1e-4 {
				t.Errorf("%s: %s z = %v, want %v", tc.name, kind, z, want)
			}
		}
		srv.RunLine(`kill @e[type=!player]`)
	}
}

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// Two mobs on a happy ghast sit at its first two seats: ahead, then to the
// side.
// vanilla: Entity.positionRider, EntityTypes.HAPPY_GHAST passengerAttachments
func TestHappyGhastMobPassengerSeats(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Watcher")
	servertest.HoldTicks(t, srv)
	c.MoveToGround(0.5, 64, 0.5, true)
	srv.RunLine(`summon happy_ghast 0.5 64 12.5 {NoAI:1b,NoGravity:1b,Rotation:[0f,0f],Passengers:[{id:"zombie",NoAI:1b},{id:"skeleton",NoAI:1b}]}`)
	servertest.RunTicks(t, srv, 1)
	for _, want := range []struct {
		kind    string
		x, y, z float64
	}{{"zombie", 0.5, 67.3, 14.2}, {"skeleton", -1.2, 67.3, 12.5}} {
		ids := srv.MobIDsOfKind("minecraft:" + want.kind)
		if len(ids) != 1 {
			t.Fatalf("%s mobs = %v", want.kind, ids)
		}
		x, y, z, _ := srv.MobPos(ids[0])
		if math.Abs(x-want.x) > 1e-4 || math.Abs(y-want.y) > 1e-4 || math.Abs(z-want.z) > 1e-4 {
			t.Errorf("%s at (%v, %v, %v), want (%v, %v, %v)", want.kind, x, y, z, want.x, want.y, want.z)
		}
	}
}
