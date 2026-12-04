package server

import (
	"log/slog"
	"math"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkTickBurningVehiclesTracked(b *testing.B) {
	benchTickBurningVehiclesTracked(b, registry.BlockLava.DefaultState())
}

func BenchmarkTickVehiclesInFireTracked(b *testing.B) {
	benchTickBurningVehiclesTracked(b, registry.BlockFire.DefaultState())
}

func benchTickBurningVehiclesTracked(b *testing.B, state uint16) {
	for _, name := range []string{"boat", "minecart", "boat-frozen", "minecart-frozen"} {
		kind, frozen := strings.CutSuffix(name, "-frozen")
		b.Run(name, func(b *testing.B) {
			s, w := newTrackerBenchServer(b)
			var listener *client
			for _, c := range s.clients {
				listener = c
				break
			}
			listener.player.SetPosition(player.Position{X: 0, Y: float64(world.GroundLevel), Z: 0})
			conn := &playerTrackingBenchConn{sentinel: make(chan struct{}, 1), done: make(chan struct{})}
			listener.conn = protocol.NewConn(conn)
			listener.log = slog.New(slog.DiscardHandler)
			listener.out = listener.startMailbox()
			listener.out.release()
			b.Cleanup(func() {
				conn.Close()
				listener.out.stop()
			})
			resets := make([]func(), 0, trackerBenchBodies)
			for i := range trackerBenchBodies {
				x, z := trackerBenchSpot(i)
				w.SetBlock(int32(math.Floor(x)), world.GroundLevel, int32(math.Floor(z)), state)
				if kind == "boat" {
					it := s.spawnBoat(w, "minecraft:oak_boat", x, float64(world.GroundLevel), z, float32(i*7), customName{})
					resets = append(resets, func() {
						it.boat.X, it.boat.Y, it.boat.Z = x, float64(world.GroundLevel), z
						it.boat.VX, it.boat.VY, it.boat.VZ = 0, 0, 0
						it.boat.HurtDamage = -100
						if frozen {
							it.boat.TicksFrozen = 40
						}
					})
				} else {
					it := s.spawnMinecart(w, entity.MinecartPlain, x, float64(world.GroundLevel), z)
					resets = append(resets, func() {
						it.cart.X, it.cart.Y, it.cart.Z = x, float64(world.GroundLevel), z
						it.cart.VX, it.cart.VY, it.cart.VZ = 0, 0, 0
						it.cart.HurtDamage = -100
						if frozen {
							it.cart.TicksFrozen = 40
						}
					})
				}
			}
			// Leave room below the break threshold for repeated block-effect hurts:
			// every measured tick must still land hurt and collect its effects.
			// No main loop runs in this fixture, so resets need no body locks.
			tick := func() {
				for _, reset := range resets {
					reset()
				}
				if kind == "boat" {
					s.tickBoats()
				} else {
					s.tickMinecartTracking()
					s.tickMinecarts()
				}
				var marker protocol.Buffer
				marker.PutI64(0x3321332133213321)
				listener.send(protocol.IDPlayPong, marker.Bytes())
				<-conn.sentinel
			}
			for range 40 {
				tick()
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				tick()
			}
			b.StopTimer()
			n := len(s.boats) + len(s.minecarts)
			if n != trackerBenchBodies {
				b.Fatalf("%d vehicles after the run, want %d", n, trackerBenchBodies)
			}
		})
	}
}
