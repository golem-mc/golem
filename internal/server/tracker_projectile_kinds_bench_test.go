package server

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func BenchmarkTickEndCrystalsTracked(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	for i := range trackerBenchBodies {
		x, z := trackerBenchSpot(i)
		s.registerEndCrystal(s.newEndCrystalEntity(w, x, float64(world.GroundLevel), z))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickEndCrystals()
	}
}

func BenchmarkTickEndCrystalsMounted(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	dim := s.allDims()[0]
	y := float64(world.GroundLevel)
	for i := range trackerBenchBodies {
		x, z := trackerBenchSpot(i)
		pig := s.standMobArriving(dim, entity.TypePig, x, y, z, 0, nil, false, "", false, nil)
		crystal := s.newEndCrystalEntity(w, x, y, z)
		crystal.portal.Cooldown = 1 << 30
		s.registerEndCrystal(crystal)
		if s.linkBodyRider(crystal, pig.uuid, pig.mob.ID) == nil {
			b.Fatal("mount crystal on pig")
		}
	}
	s.tickSeats()
	b.ReportAllocs()
	for b.Loop() {
		s.tickEndCrystals()
	}
}

func BenchmarkTickEyesTracked(b *testing.B) {
	s, _ := newTrackerBenchServer(b)
	for i := range trackerBenchBodies {
		x, z := trackerBenchSpot(i)
		s.SpawnEyeEntity(x, float64(world.GroundLevel)+5, z, 0, 0, 0)
	}
	rng := rand.New(rand.NewSource(1))
	resignal := func() {
		s.eyesMu.Lock()
		for _, ent := range s.eyes {
			ent.eye.SignalTo(ent.eye.X, ent.eye.Y, ent.eye.Z, rng)
		}
		s.eyesMu.Unlock()
	}
	resignal()
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		if i%64 == 0 {
			b.StopTimer()
			resignal()
			b.StartTimer()
		}
		s.tickEyes()
	}
	b.StopTimer()
	if n := len(s.eyes); n != trackerBenchBodies {
		b.Fatalf("%d eyes after the run, want %d", n, trackerBenchBodies)
	}
}

func BenchmarkTickFireworksTracked(b *testing.B) {
	s, _ := newTrackerBenchServer(b)
	for i := range trackerBenchBodies {
		x, z := trackerBenchSpot(i)
		s.SpawnFireworkEntity(x, float64(world.GroundLevel)+5, z)
	}
	for _, it := range s.fireworks {
		it.rocket.VX, it.rocket.VY, it.rocket.VZ = 0, 0, 0
		it.rocket.Restore(0, 1<<30, true, true)
	}
	for range 40 {
		s.tickFireworks()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickFireworks()
	}
	b.StopTimer()
	if n := len(s.fireworks); n != trackerBenchBodies {
		b.Fatalf("%d rockets after the run, want %d", n, trackerBenchBodies)
	}
}

func BenchmarkRegisterUnseenFirework(b *testing.B) {
	s, w := newBlockBenchServer(b, 0)
	stack := protocol.ItemStack{ItemID: int32(registry.ItemFireworkRocket), Count: 1}
	rocket := s.newFirework(w, stack, 0.5, 70, 0.5, 0, uuid.Nil, 0)
	b.ReportAllocs()
	for b.Loop() {
		fireworkTracker.register(s, rocket)
		fireworkTracker.unfile(rocket)
		s.fireworks = s.fireworks[:0]
	}
}

func BenchmarkWholeTickFireworksFrozen(b *testing.B) {
	for _, count := range []int{0, trackerBenchBodies} {
		b.Run(fmt.Sprintf("%d_rockets", count), func(b *testing.B) {
			s, _ := newIdlePlayersBenchServer(b, trackerBenchWatchers)
			s.tickRate.SetFrozen(true)
			for i := range count {
				x, z := trackerBenchSpot(i)
				s.SpawnFireworkAtAngle(x, float64(world.GroundLevel)+5, z, 1.6, 0, 0, 30)
			}
			for range 20 {
				s.tick()
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				s.tick()
			}
		})
	}
}

func BenchmarkTickBobbersTracked(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	rod, _ := registry.ItemID("minecraft:fishing_rod")
	angler := &player.Player{UUID: uuid.New(), EntityID: s.nextEntity()}
	angler.SetPosition(player.Position{Y: float64(world.GroundLevel)})
	angler.Inventory(func(inv *player.Inventory) {
		inv.Slots[player.HotbarSlot] = protocol.ItemStack{ItemID: rod, Count: 1}
	})
	c := &client{srv: s, player: angler}
	c.dim.Store(s.allDims()[0])
	s.mu.Lock()
	s.assignPlayerSlot(c)
	s.clients[angler.UUID] = c
	s.mu.Unlock()

	water, _ := registry.FindState("minecraft:water", nil)
	for i := range trackerBenchBodies {
		x, z := trackerBenchSpot(i)
		w.SetBlock(int32(x), world.GroundLevel-1, int32(z), water)
		s.SpawnBobberEntity(x, float64(world.GroundLevel), z)
	}
	for _, it := range s.bobbers {
		it.owner = angler.UUID
	}
	for range 40 {
		s.tickBobbers()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickBobbers()
	}
	b.StopTimer()
	if n := len(s.bobbers); n != trackerBenchBodies {
		b.Fatalf("%d bobbers after the run, want %d", n, trackerBenchBodies)
	}
}

func BenchmarkFrozenTrackingProjectileKinds(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	for i := range trackerBenchBodies {
		x, z := trackerBenchSpot(i)
		s.registerEndCrystal(s.newEndCrystalEntity(w, x, float64(world.GroundLevel), z))
		s.SpawnEyeEntity(x, float64(world.GroundLevel)+5, z, 0, 0, 0)
		s.SpawnBobberEntity(x, float64(world.GroundLevel), z)
	}
	watchers := s.trackingWatchers()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		endCrystalTracker.frozenPass(s, watchers)
		eyeTracker.frozenPass(s, watchers)
		bobberTracker.frozenPass(s, watchers)
	}
}
