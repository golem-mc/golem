package mobs

import (
	"math"
	"strconv"
	"testing"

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
	srv, c := servertest.Join(t, servertest.HostileTestConfig(), "Watcher")
	servertest.HoldTicks(t, srv)
	c.MoveToGround(0.5, floor, 0.5, true)
	for _, tc := range cases {
		srv.RunLine(`summon camel 30.5 64 12.5 {NoAI:1b,NoGravity:1b,Rotation:[0f,0f],attributes:[{id:"scale",base:` +
			ftoa(tc.scale) + `d}],Passengers:[{id:"` + tc.first + `",NoAI:1b},{id:"` + tc.second + `",NoAI:1b}]}`)
		servertest.RunTicks(t, srv, 3)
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
