package server

import (
	"math"
	"testing"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func spawnBenchItems(b *testing.B, s *Server, w *world.World) {
	stone, ok := registry.ItemID("minecraft:stone")
	if !ok {
		b.Fatal("no stone")
	}
	for i := range trackerBenchBodies {
		x, z := trackerBenchSpot(i)
		it := s.spawnItem(w, protocol.ItemStack{ItemID: stone + int32(i), Count: 1},
			x, float64(world.GroundLevel), z, 0, 0, 0, -1)
		it.item.Age = -1 << 30
	}
}

func spawnBenchStands(s *Server, w *world.World) {
	for i := range trackerBenchBodies {
		x, z := trackerBenchSpot(i)
		standTracker.register(s, s.newArmorStandEntity(w, x, float64(world.GroundLevel), z))
	}
}

func addBenchWatchers(s *Server, n int) {
	dim := s.allDims()[0]
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range n {
		p := &player.Player{UUID: uuid.New(), EntityID: s.nextEntity()}
		p.SetPosition(player.Position{X: float64(i%7)*8 - 28, Y: float64(world.GroundLevel), Z: float64(i/7)*9 - 28})
		c := &client{srv: s, player: p}
		c.dim.Store(dim)
		c.worldScope = worldScope{srv: s, in: c.dimension, by: c.Profile}
		s.assignPlayerSlot(c)
		s.clients[p.UUID] = c
	}
}

func BenchmarkTickItemsTracked(b *testing.B) {
	benchTickItemsTracked(b, false, 0)
}

func BenchmarkTickItemsTrackedTicketed(b *testing.B) {
	benchTickItemsTracked(b, true, 0)
}

func BenchmarkTickItemsTrackedCrowd(b *testing.B) {
	benchTickItemsTracked(b, false, 42)
}

func benchTickItemsTracked(b *testing.B, ticketed bool, extra int) {
	s, w := newTrackerBenchServer(b)
	addBenchWatchers(s, extra)
	if ticketed {
		w.AddTicket(world.ChunkPos{}, 2)
		b.Cleanup(func() { w.RemoveTicket(world.ChunkPos{}, 2) })
	}
	spawnBenchItems(b, s, w)
	for range 40 {
		s.tickItems()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickItems()
	}
	b.StopTimer()
	if n := len(s.items); n != trackerBenchBodies {
		b.Fatalf("%d items after the run, want %d", n, trackerBenchBodies)
	}
}

func BenchmarkTickItemsDestroyed(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	lava := registry.MustState("minecraft:lava", nil)
	box, _ := registry.ItemID("minecraft:shulker_box")
	ingot, _ := registry.ItemID("minecraft:netherite_ingot")
	contents := []protocol.ItemStack{{ItemID: ingot, Count: 1}, {ItemID: ingot + 1, Count: 1}, {ItemID: ingot + 2, Count: 1}}
	for i := range trackerBenchBodies {
		x, z := trackerBenchSpot(i)
		if !w.SetBlock(int32(math.Floor(x)), world.GroundLevel, int32(math.Floor(z)), lava) {
			b.Fatal("the world did not take the lava")
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		b.StopTimer()
		s.items = s.items[:0]
		for i := range trackerBenchBodies {
			x, z := trackerBenchSpot(i)
			it := s.spawnItem(w, protocol.ItemStack{ItemID: box, Count: 1, Container: contents},
				x, float64(world.GroundLevel)+0.5, z, 0, 0, 0, -1)
			it.item.Health = 1
		}
		b.StartTimer()
		s.tickItems()
		b.StopTimer()
		if n := len(s.items); n != trackerBenchBodies*len(contents) {
			b.Fatalf("%d items after the tick, want %d spilled stacks", n, trackerBenchBodies*len(contents))
		}
		b.StartTimer()
	}
}

func BenchmarkTickArmorStandsTracked(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	spawnBenchStands(s, w)
	for range 40 {
		s.tickArmorStands()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickArmorStands()
	}
	b.StopTimer()
	if n := len(s.armorStands); n != trackerBenchBodies {
		b.Fatalf("%d armor stands after the run, want %d", n, trackerBenchBodies)
	}
}

func BenchmarkTickArmorStandsMarkerFire(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	spawnBenchStands(s, w)
	for _, ent := range s.armorStands {
		ent.stand.Marker = true
		ent.stand.FireTicks = 1 << 30
	}
	for range 40 {
		s.tickArmorStands()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickArmorStands()
	}
	b.StopTimer()
	for _, ent := range s.armorStands {
		if ent.stand.FireTicks <= 0 {
			b.Fatal("fire timer expired during the run")
		}
	}
}

func BenchmarkTickArmorStandsMoving(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	spawnBenchStands(s, w)
	for range 40 {
		s.tickArmorStands()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		for _, ent := range s.armorStands {
			ent.stand.Y = float64(world.GroundLevel) + float64(i%2)
		}
		s.tickArmorStands()
	}
}

func BenchmarkTickArmorStandsMovingDirty(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	spawnBenchStands(s, w)
	for range 40 {
		s.tickArmorStands()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		for _, ent := range s.armorStands {
			ent.stand.Y = float64(world.GroundLevel) + float64(i%2)
			ent.stand.Invisible = i%2 == 1
		}
		s.tickArmorStands()
	}
}

func BenchmarkFrozenTrackingItems(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	spawnBenchItems(b, s, w)
	watchers := s.trackingWatchers()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		frozenItemsPass(s, watchers)
	}
}

func BenchmarkFrozenTrackingArmorStands(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	spawnBenchStands(s, w)
	watchers := s.trackingWatchers()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		frozenStandsPass(s, watchers)
	}
}

func frozenItemsPass(s *Server, watchers []trackingWatcher) { itemTracker.frozenPass(s, watchers) }

func frozenStandsPass(s *Server, watchers []trackingWatcher) { s.tickArmorStandTracking(watchers) }

func BenchmarkItemPairing(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	spawnBenchItems(b, s, w)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, it := range s.items {
			itemPairing(it)
		}
	}
}

func BenchmarkTickItemsMoving(b *testing.B) {
	const n, row = 2000, 45
	s, w := newTrackerBenchServer(b)
	spot := func(i int) (x, z float64) { return float64(i%row)*2 - row + 0.9, float64(i/row)*2 - row + 0.5 }
	for i := range n {
		x, z := spot(i)
		it := s.spawnItem(w, protocol.ItemStack{ItemID: int32(registry.ItemStone) + int32(i%50), Count: 1},
			x, float64(world.GroundLevel)+entity.ItemHalfSize, z, 0, 0, 0, -1)
		it.item.Age = -1 << 30
	}
	push := func() {
		for i, it := range s.items {
			it.item.X, _ = spot(i)
			it.item.VX = 0.3
		}
	}
	for range 4 {
		push()
		s.tickItems()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		push()
		s.tickItems()
	}
	b.StopTimer()
	if got := len(s.items); got != n {
		b.Fatalf("%d items after the run, want %d", got, n)
	}
}

func BenchmarkTickItemsRiding(b *testing.B) {
	benchTickItemsRiding(b, 2000, 0)
}

func BenchmarkTickItemRidingBesideHerd(b *testing.B) {
	benchTickItemsRiding(b, 1, 2000)
}

func benchTickItemsRiding(b *testing.B, n, herdSize int) {
	const row = 45
	s, w := newTrackerBenchServer(b)
	dim := s.dimensionOfWorld(w)
	for i := range herdSize {
		kind := entity.TypeCow
		if i%2 == 0 {
			kind = entity.TypeShulker
		}
		x, z := float64(i%row)*2-row+0.5, float64(i/row)*2-row+0.5
		s.spawnMobInDim(dim, kind, x, float64(world.GroundLevel), z, int64(i), nil)
	}
	feetY := float64(world.GroundLevel) + 3.01
	for i := range n {
		x, z := float64(i%row)*2-row+0.5, float64(i/row)*2-row+0.5
		raft := s.newBoat(w, "minecraft:bamboo_raft", x, feetY-0.5, z, 0)
		s.registerBoat(raft)
		it := s.spawnItem(w, protocol.ItemStack{ItemID: int32(registry.ItemStone) + int32(i%50), Count: 1},
			x, feetY, z, 0, 0, 0, -1)
		it.item.Age = -1 << 30
		if s.linkBodyRider(it, raft.uuid, raft.boat.ID) == nil {
			b.Fatal("could not mount item on raft")
		}
	}
	step := func() {
		for _, it := range s.items {
			it.item.Y = feetY + entity.ItemHalfSize
		}
		s.tickItems()
	}
	for range 4 {
		step()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		step()
	}
	b.StopTimer()
	if got := len(s.items); got != n {
		b.Fatalf("%d items after the run, want %d", got, n)
	}
}

func BenchmarkTickMobsBesideItems(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	spawnBenchItems(b, s, w)
	dim := s.allDims()[0]
	for i := range 10 {
		id := s.spawnMobInDim(dim, entity.TypeCow, float64(4+i*2), float64(world.GroundLevel), 0, int64(i), nil)
		s.mobsMu.Lock()
		ent := s.mobByEntityIDLocked(w, id)
		ent.mob.NoAI = true
		ent.mob.Persistence = true
		s.mobsMu.Unlock()
	}
	for range 5 {
		s.tickMobs()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickMobs()
	}
}
