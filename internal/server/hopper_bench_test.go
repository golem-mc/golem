package server

import (
	"fmt"
	"log/slog"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// BenchmarkHopperRing measures a tick of 64 closed, 16-hopper rings.
func BenchmarkHopperRing(b *testing.B) {
	logger := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	b.Cleanup(func() { slog.SetDefault(logger) })
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = b.TempDir()
	cfg.LevelType = TestFlatLevelType
	s, err := newServer(cfg, 1)
	if err != nil {
		b.Fatal(err)
	}
	w := s.world
	var holds []world.ChunkPos
	for x := range int32(2) {
		for z := range int32(2) {
			pos := world.ChunkPos{X: x, Z: z}
			w.Acquire(pos)
			holds = append(holds, pos)
		}
	}
	b.Cleanup(func() {
		// The idle observer has no connection to close during shutdown.
		delete(s.clients, uuid.Nil)
		for _, pos := range holds {
			w.Release(pos)
		}
		s.Shutdown()
	})
	// Exercise notification discovery with a player present and no window open.
	s.clients[uuid.Nil] = &client{}
	// A closed path visiting all 16 cells of a 4x4 square, folding inward
	// because its outer perimeter alone has only 12 cells.
	ring := [16][2]int32{
		{0, 0}, {1, 0}, {2, 0}, {3, 0},
		{3, 1}, {2, 1}, {1, 1}, {1, 2},
		{2, 2}, {3, 2}, {3, 3}, {2, 3},
		{1, 3}, {0, 3}, {0, 2}, {0, 1},
	}
	cobble, ok := registry.ItemID("minecraft:cobblestone")
	if !ok {
		b.Fatal("missing cobblestone")
	}
	var hoppers [64 * 16]*world.BlockEntity
	for r := range 64 {
		for i, pos := range ring {
			next := ring[(i+1)%len(ring)]
			facing := "north"
			switch {
			case next[0] > pos[0]:
				facing = "east"
			case next[0] < pos[0]:
				facing = "west"
			case next[1] > pos[1]:
				facing = "south"
			}
			x, z := int32(r%8)*4+pos[0], int32(r/8)*4+pos[1]
			w.SetBlock(x, 64, z, registry.MustState("minecraft:hopper", map[string]string{"facing": facing, "enabled": "true"}))
			be := w.EnsureBlockEntity(x, 64, z, world.KindHopper)
			be.Put(0, protocol.ItemStack{ItemID: cobble, Count: 1})
			hoppers[r*len(ring)+i] = be
		}
	}
	w.FlushLighting()
	b.ReportAllocs()
	b.ResetTimer()
	for age := range b.N {
		for _, be := range hoppers {
			s.tickHopper(w, be, int64(age))
		}
		s.dimensionOfWorld(w).physics.Tick(int64(age))
	}
	b.StopTimer()
}

// BenchmarkChainedHoppersWithChests measures blocked, empty and transferring
// chains, including the block-entity dispatch and container wake drain.
func BenchmarkChainedHoppersWithChests(b *testing.B) {
	const side = int32(64)
	s, w := newBlockBenchServer(b, side/16)
	for x := range side/16 + 1 {
		for z := range side / 16 {
			b.Cleanup(w.HoldEntityTicking(world.ChunkPos{X: x, Z: z}))
		}
	}
	hopper := registry.MustState("minecraft:hopper", map[string]string{"facing": "east", "enabled": "true"})
	chest := registry.BlockChest.DefaultState()
	cobble := protocol.ItemStack{ItemID: int32(registry.ItemCobblestone), Count: 64}
	fill := func(be *world.BlockEntity) {
		for i := range be.Len() {
			be.Put(i, cobble)
		}
	}
	var sources, sinks []*world.BlockEntity
	for z := range side {
		for x := range side {
			w.SetBlock(x, 64, z, hopper)
			be := w.EnsureBlockEntity(x, 64, z, world.KindHopper)
			switch {
			case z%4 == 0:
				fill(be)
			case z%4 == 1:
				w.SetBlock(x, 65, z, chest)
				w.EnsureBlockEntity(x, 65, z, world.KindChest)
			default:
				// Prime each hopper so the chain transfers before the first
				// item from the source reaches its far end.
				be.Put(0, protocol.ItemStack{ItemID: cobble.ItemID, Count: 1})
				if x == 0 {
					w.SetBlock(x, 65, z, chest)
					source := w.EnsureBlockEntity(x, 65, z, world.KindChest)
					fill(source)
					sources = append(sources, source)
				}
			}
		}
		w.SetBlock(side, 64, z, chest)
		be := w.EnsureBlockEntity(side, 64, z, world.KindChest)
		if z%4 == 0 {
			fill(be)
		} else if z%4 >= 2 {
			sinks = append(sinks, be)
		}
	}
	w.FlushLighting()
	physics := s.dimensionOfWorld(w).physics
	tick := func(age int64) {
		w.TickTime()
		s.tickBlockEntities()
		physics.Tick(age)
	}
	const warmup = 10
	for i := range warmup {
		tick(int64(i + 1))
	}
	for _, sink := range sinks {
		if sink.FilledSlots() == 0 {
			b.Fatal("the chain did not feed its sink during warmup")
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		// Renew the stock before the source or sink runs out of space.
		if i > 0 && i%(512*int(world.HopperMoveInterval)) == 0 {
			b.StopTimer()
			for j, source := range sources {
				fill(source)
				for slot := range sinks[j].Len() {
					sinks[j].Put(slot, protocol.ItemStack{})
				}
			}
			b.StartTimer()
		}
		tick(int64(i + warmup + 1))
	}
}

// BenchmarkHopperCachedFailedPull measures a tick of an enabled, empty hopper whose pull
// from an unchanged empty container above already failed once.
func BenchmarkHopperCachedFailedPull(b *testing.B) {
	hopper := registry.MustState("minecraft:hopper", map[string]string{"facing": "down", "enabled": "true"})
	chest := func(typ string) uint16 {
		return registry.MustState("minecraft:chest", map[string]string{"facing": "north", "type": typ})
	}
	doubleChest := func(w *world.World, x int32) {
		w.SetBlock(x, 65, 1, chest("left"))
		w.SetBlock(x+1, 65, 1, chest("right"))
		w.EnsureBlockEntity(x, 65, 1, world.KindChest)
		w.EnsureBlockEntity(x+1, 65, 1, world.KindChest)
	}
	cases := []struct {
		name  string
		x     int32
		build func(w *world.World, x int32)
		pair  bool
	}{
		{"single_chest", 1, func(w *world.World, x int32) {
			w.SetBlock(x, 65, 1, chest("single"))
			w.EnsureBlockEntity(x, 65, 1, world.KindChest)
		}, false},
		{"double_chest", 1, doubleChest, true},
		{"cross_chunk_double_chest", 15, doubleChest, true},
		{"composter", 1, func(w *world.World, x int32) {
			w.SetBlock(x, 65, 1, registry.MustState("minecraft:composter", map[string]string{"level": "0"}))
		}, false},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			s, w := newBlockBenchServer(b, 1)
			w.SetBlock(c.x, 64, 1, hopper)
			be := w.EnsureBlockEntity(c.x, 64, 1, world.KindHopper)
			c.build(w, c.x)
			w.FlushLighting()
			age := int64(0)
			s.tickHopper(w, be, age)
			if c.pair && be.HopperTargets.Pull.Entities[1] == nil {
				b.Fatal("double chest did not resolve")
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				age++
				s.tickHopper(w, be, age)
			}
		})
	}
}

// BenchmarkHopperPullFromDoubleChest measures a successful pull from a double chest above.
func BenchmarkHopperPullFromDoubleChest(b *testing.B) {
	hopper := registry.MustState("minecraft:hopper", map[string]string{"facing": "down", "enabled": "true"})
	chest := func(typ string) uint16 {
		return registry.MustState("minecraft:chest", map[string]string{"facing": "north", "type": typ})
	}
	s, w := newBlockBenchServer(b, 1)
	w.SetBlock(1, 64, 1, hopper)
	be := w.EnsureBlockEntity(1, 64, 1, world.KindHopper)
	w.SetBlock(1, 65, 1, chest("left"))
	w.SetBlock(2, 65, 1, chest("right"))
	left := w.EnsureBlockEntity(1, 65, 1, world.KindChest)
	w.EnsureBlockEntity(2, 65, 1, world.KindChest)
	w.FlushLighting()
	stone := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
	age := int64(0)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		be.Put(0, protocol.ItemStack{})
		be.Cooldown = 0
		left.Put(0, stone)
		age++
		s.tickHopper(w, be, age)
		if be.FilledSlots() != 1 {
			b.Fatal("the hopper did not pull the item")
		}
		if be.HopperTargets.Pull.Entities[1] == nil {
			b.Fatal("double chest did not resolve")
		}
	}
}

// BenchmarkHopperCopperChestLookup measures the lookup on a hopper's target cache miss.
func BenchmarkHopperCopperChestLookup(b *testing.B) {
	_, w := newBlockBenchServer(b, 1)
	w.SetBlock(1, 65, 1, registry.MustState("minecraft:copper_chest", map[string]string{"facing": "north", "type": "left"}))
	w.EnsureBlockEntity(1, 65, 1, world.KindChest)
	for _, partner := range []registry.Block{registry.BlockCopperChest, registry.BlockExposedCopperChest} {
		b.Run(partner.Name(), func(b *testing.B) {
			w.SetBlock(2, 65, 1, registry.MustState(partner.Name(), map[string]string{"facing": "north", "type": "right"}))
			w.EnsureBlockEntity(2, 65, 1, world.KindChest)
			b.ReportAllocs()
			for b.Loop() {
				if blockContainerAt(w, 1, 65, 1) == nil {
					b.Fatal("the chest did not resolve")
				}
			}
		})
	}
}

// BenchmarkHopperRefreshMiss measures resolving a block after invalidating the hopper's target cache.
func BenchmarkHopperRefreshMiss(b *testing.B) {
	air := registry.BlockAir.DefaultState()
	left := registry.MustState("minecraft:copper_chest", map[string]string{"facing": "north", "type": "left"})
	right := registry.MustState("minecraft:copper_chest", map[string]string{"facing": "north", "type": "right"})
	exposedRight := registry.MustState("minecraft:exposed_copper_chest", map[string]string{"facing": "north", "type": "right"})
	for _, tc := range []struct {
		name    string
		target  uint16
		kind    world.BlockEntityKind
		partner uint16
		paired  bool
	}{
		{"air", air, world.KindNone, air, false},
		{"barrel", registry.BlockBarrel.DefaultState(), world.KindBarrel, air, false},
		{"single_copper_chest", registry.BlockCopperChest.DefaultState(), world.KindChest, air, false},
		{"matching_pair", left, world.KindChest, right, true},
		{"mismatched_pair", left, world.KindChest, exposedRight, false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			_, w := newBlockBenchServer(b, 1)
			w.SetBlock(1, 65, 1, tc.target)
			var target, partner *world.BlockEntity
			if tc.kind != world.KindNone {
				target = w.EnsureBlockEntity(1, 65, 1, tc.kind)
			}
			if tc.partner != air {
				w.SetBlock(2, 65, 1, tc.partner)
				partner = w.EnsureBlockEntity(2, 65, 1, world.KindChest)
			}

			stamp := w.ContainerStamp(1, 1)
			var cache world.HopperTargetCache
			hopperRefresh(w, &cache, 1, 65, 1, stamp, 0)
			want := [2]*world.BlockEntity{target, nil}
			if tc.paired {
				want = [2]*world.BlockEntity{partner, target}
			}
			if cache.Entities != want {
				b.Fatalf("cached entities = %v, want %v", cache.Entities, want)
			}

			b.ReportAllocs()
			for b.Loop() {
				cache.Known = false
				hopperRefresh(w, &cache, 1, 65, 1, stamp, 0)
			}
		})
	}
}

// BenchmarkFullBlockedHopper measures a tick of an enabled, full hopper pointing
// into a full barrel, after its push failed once.
func BenchmarkFullBlockedHopper(b *testing.B) {
	hopper := registry.MustState("minecraft:hopper", map[string]string{"facing": "down", "enabled": "true"})
	barrel := registry.MustState("minecraft:barrel", map[string]string{"facing": "up", "open": "false"})
	for _, c := range []struct {
		name string
		max  int32
	}{{"default", 0}, {"max16", 16}} {
		b.Run(c.name, func(b *testing.B) {
			s, w := newBlockBenchServer(b, 1)
			w.SetBlock(1, 64, 1, barrel)
			bar := w.EnsureBlockEntity(1, 64, 1, world.KindBarrel)
			w.SetBlock(1, 65, 1, hopper)
			be := w.EnsureBlockEntity(1, 65, 1, world.KindHopper)
			stack := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 64}
			if c.max > 0 {
				stack.SetMaxStackSize(c.max)
				stack.Count = c.max
			}
			for i := range bar.Len() {
				bar.Put(i, stack)
			}
			for i := range be.Len() {
				be.Put(i, stack)
			}
			w.FlushLighting()
			age := int64(1)
			s.tickHopper(w, be, age)
			if !be.HopperTargets.Push.Failed {
				b.Fatal("push did not fail")
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				age++
				s.tickHopper(w, be, age)
			}
		})
	}
}

// BenchmarkHopperUnwatchedRemainders measures a hopper retrying incompatible drops.
func BenchmarkHopperUnwatchedRemainders(b *testing.B) {
	stone := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 63}
	dirt := protocol.ItemStack{ItemID: int32(registry.ItemDirt), Count: 64}
	for _, n := range []int{0, 1, 16, 64} {
		b.Run(fmt.Sprintf("N=%d", n), func(b *testing.B) {
			s, w := newBlockBenchServer(b, 0)
			w.SetBlock(4, 64, 4, registry.BlockHopper.DefaultState())
			be := w.EnsureBlockEntity(4, 64, 4, world.KindHopper)
			for slot := range be.Len() {
				be.Put(slot, stone)
			}
			for range n {
				s.spawnItem(w, dirt, 4.5, 65, 4.5, 0, 0, 0, 0)
			}
			s.indexItemColumns(w)
			b.Cleanup(s.dropItemColumns)

			age := int64(0)
			s.tickHopper(w, be, age)
			b.ReportAllocs()
			for b.Loop() {
				age++
				s.tickHopper(w, be, age)
			}
		})
	}
}

// BenchmarkHopperDistantItems measures the block-entity pass with one hopper
// and N drops outside its pickup area.
func BenchmarkHopperDistantItems(b *testing.B) {
	stone := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
	for _, n := range []int{0, 1024, 8192} {
		b.Run(fmt.Sprintf("N=%d", n), func(b *testing.B) {
			s, w := newBlockBenchServer(b, 0)
			b.Cleanup(w.HoldEntityTicking(world.ChunkPos{X: 0, Z: 0}))
			w.SetBlock(4, 64, 4, registry.BlockHopper.DefaultState())
			w.EnsureBlockEntity(4, 64, 4, world.KindHopper)
			for i := range n {
				s.spawnItem(w, stone, float64(100+i%64), 65, 2, 0, 0, 0, 0)
			}
			s.tickBlockEntities()
			b.ReportAllocs()
			for b.Loop() {
				s.tickBlockEntities()
			}
		})
	}
}

// BenchmarkHopperHeight measures a block-entity pass over hoppers sharing a
// column with unreachable drops.
func BenchmarkHopperHeight(b *testing.B) {
	stone := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
	for _, n := range []int{0, 16, 256} {
		b.Run(fmt.Sprintf("N=%d", n), func(b *testing.B) {
			s, w := newBlockBenchServer(b, 0)
			b.Cleanup(w.HoldEntityTicking(world.ChunkPos{X: 0, Z: 0}))
			for i := range int32(64) {
				y := -48 + 3*i
				w.SetBlock(4, y, 4, registry.BlockHopper.DefaultState())
				w.SetBlock(4, y+1, 4, registry.BlockAir.DefaultState())
				w.EnsureBlockEntity(4, y, 4, world.KindHopper)
			}
			for range n {
				s.spawnItem(w, stone, 4.5, 192, 4.5, 0, 0, 0, 0)
			}
			w.FlushLighting()
			s.tickBlockEntities()
			b.ReportAllocs()
			for b.Loop() {
				s.tickBlockEntities()
			}
		})
	}
}

// BenchmarkHopperCartDistantVehicles measures an empty hopper cart's pull
// with N container vehicles outside its pickup area.
func BenchmarkHopperCartDistantVehicles(b *testing.B) {
	for _, n := range []int{0, 256, 2048} {
		b.Run(fmt.Sprintf("N=%d", n), func(b *testing.B) {
			s, w := newBlockBenchServer(b, 0)
			cart := s.spawnMinecart(w, "minecraft:hopper_minecart", 4.5, 64, 4.5)
			for i := range n {
				s.spawnMinecart(w, "minecraft:hopper_minecart", float64(64+i%16), 64, 80)
			}
			b.ReportAllocs()
			for b.Loop() {
				s.hopperCartSuck(cart)
			}
		})
	}
}

// BenchmarkHopperCartCompetingContainers is BenchmarkHopperCartDistantVehicles
// with two empty chest carts sharing the hopper cart's pickup box.
func BenchmarkHopperCartCompetingContainers(b *testing.B) {
	for _, n := range []int{0, 256, 2048} {
		b.Run(fmt.Sprintf("N=%d", n), func(b *testing.B) {
			s, w := newBlockBenchServer(b, 0)
			cart := s.spawnMinecart(w, "minecraft:hopper_minecart", 4.5, 64, 4.5)
			s.spawnMinecart(w, "minecraft:chest_minecart", 4.5, 65, 4.5)
			s.spawnMinecart(w, "minecraft:chest_minecart", 4.5, 65, 4.5)
			for i := range n {
				s.spawnMinecart(w, "minecraft:hopper_minecart", float64(64+i%16), 64, 80)
			}
			b.ReportAllocs()
			for b.Loop() {
				s.hopperCartSuck(cart)
			}
		})
	}
}

func BenchmarkHopperVehicleChoice(b *testing.B) {
	for _, n := range []int{1, 2, 16, 64} {
		for _, indexed := range []bool{false, true} {
			b.Run(fmt.Sprintf("N=%d/indexed=%t", n, indexed), func(b *testing.B) {
				s, w := newBlockBenchServer(b, 0)
				for range n {
					s.spawnMinecart(w, "minecraft:chest_minecart", 4.5, 65, 4.5)
				}
				if indexed {
					s.indexCartColumns(w)
					defer s.dropCartColumns()
				}
				b.ReportAllocs()
				for b.Loop() {
					if s.entityContainerAt(w, 4.5, 65.5, 4.5, nil) == nil {
						b.Fatal("no container chosen")
					}
				}
			})
		}
	}
}

// BenchmarkHopperItemBox measures hopper item-box queries with N unrelated
// items in distant chunks.
func BenchmarkHopperItemBox(b *testing.B) {
	stone := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
	for _, n := range []int{0, 1024, 8192} {
		b.Run(fmt.Sprintf("N=%d", n), func(b *testing.B) {
			s, w := newBlockBenchServer(b, 1)
			s.spawnItem(w, stone, 2, 65, 2, 0, 0, 0, 0)
			for i := range n {
				s.spawnItem(w, stone, float64(100+i%64), 65, 2, 0, 0, 0, 0)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				var buf [64]*itemEntity
				got := s.itemEntitiesIn(buf[:0], w, 1.5, 64.5, 1.5, 2.5, 66, 2.5)
				if len(got) != 1 {
					b.Fatalf("itemEntitiesIn returned %d items, want 1", len(got))
				}
			}
			b.StopTimer()
		})
	}
}

// BenchmarkHopperItemBoxMany measures a hopper item-box query that finds N
// items in section order across a chunk border.
func BenchmarkHopperItemBoxMany(b *testing.B) {
	stone := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
	for _, n := range []int{2, 16, 64} {
		b.Run(fmt.Sprintf("N=%d", n), func(b *testing.B) {
			s, w := newBlockBenchServer(b, 1)
			for i := range n {
				// Alternate sides of the x=0 chunk border inside the box.
				x := 0.2 + 0.5*float64(i%2)
				if i%2 == 0 {
					x = -x
				}
				s.spawnItem(w, stone, x, 65, 0.5, 0, 0, 0, 0)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				var buf [64]*itemEntity
				got := s.itemEntitiesIn(buf[:0], w, -1, 64.5, 0, 1, 66, 1)
				if len(got) != n {
					b.Fatalf("itemEntitiesIn returned %d items, want %d", len(got), n)
				}
			}
			b.StopTimer()
		})
	}
}

func BenchmarkEmptyHopperCartPickup(b *testing.B) {
	s, w := newBlockBenchServer(b, 0)
	cart := s.spawnMinecart(w, "minecraft:hopper_minecart", 4.5, 64, 4.5)
	b.ReportAllocs()
	for b.Loop() {
		s.hopperCartSuck(cart)
	}
}

// BenchmarkCartMouthPickup measures a hopper cart taking the item in its
// mouth while N other items touch only its body.
func BenchmarkCartMouthPickup(b *testing.B) {
	stone := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
	for _, n := range []int{0, 16, 128} {
		b.Run(fmt.Sprintf("N=%d", n), func(b *testing.B) {
			s, w := newBlockBenchServer(b, 0)
			cart := s.spawnMinecart(w, "minecraft:hopper_minecart", 4.5, 64, 4.5)
			mouth := s.spawnItem(w, stone, 4.5, 65.25, 4.5, 0, 0, 0, 0)
			body := make([]*itemEntity, n)
			for i := range n {
				body[i] = s.spawnItem(w, stone, 4.5, 64.1, 4.5, 0, 0, 0, 0)
			}
			b.ReportAllocs()
			for b.Loop() {
				mouth.item.Dead = false
				mouth.item.Stack = stone
				s.minecartsMu.Lock()
				cart.cargo.slots[0] = protocol.ItemStack{}
				s.minecartsMu.Unlock()
				s.destroyedMu.Lock()
				s.destroyed = s.destroyed[:0]
				s.destroyedMu.Unlock()
				s.hopperCartSuck(cart)
				if !mouth.item.Dead {
					b.Fatal("mouth item not taken")
				}
				for _, e := range body {
					if e.item.Dead {
						b.Fatal("body item taken")
					}
				}
			}
		})
	}
}

// BenchmarkCartRejectedPickup measures a failed mouth search followed by a
// failed body search with disjoint drops.
func BenchmarkCartRejectedPickup(b *testing.B) {
	stone := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 63}
	dirt := protocol.ItemStack{ItemID: int32(registry.ItemDirt), Count: 64}
	for _, n := range []int{16, 128, 1024, 4096} {
		b.Run(fmt.Sprintf("N=%d", n), func(b *testing.B) {
			s, w := newBlockBenchServer(b, 0)
			cart := s.spawnMinecart(w, "minecraft:hopper_minecart", 4.5, 64, 4.5)
			for slot := range cart.cargo.slots {
				cart.cargo.slots[slot] = stone
			}
			drops := make([]*itemEntity, 0, 2*n)
			for range n {
				drops = append(drops,
					s.spawnItem(w, dirt, 4.5, 65.25, 4.5, 0, 0, 0, 0),
					s.spawnItem(w, dirt, 4.5, 64.1, 4.5, 0, 0, 0, 0),
				)
			}

			b.ReportAllocs()
			for b.Loop() {
				s.hopperCartSuck(cart)
			}
			for slot, got := range cart.cargo.slots {
				if got.ItemID != stone.ItemID || got.Count != stone.Count {
					b.Fatalf("slot %d holds %+v, want 63 stone", slot, got)
				}
			}
			for _, drop := range drops {
				if got := drop.item.Stack; drop.item.Dead || got.ItemID != dirt.ItemID || got.Count != dirt.Count {
					b.Fatalf("drop %d holds %+v, dead=%t, want 64 dirt", drop.item.ID, got, drop.item.Dead)
				}
			}
		})
	}
}

// BenchmarkHopperItemColumns measures rebuilding the per-pass item-column index
// across 32 chunks containing 2,000 items at hopper height with one hopper per chunk.
func BenchmarkHopperItemColumns(b *testing.B) {
	const (
		numChunks = 32
		numItems  = 2000
	)
	s, w := newBlockBenchServer(b, 5)
	hopperState := registry.BlockHopper.DefaultState()
	var hoppers [numChunks][2]int32
	for i := range int32(numChunks) {
		cx, cz := i%6, i/6
		b.Cleanup(w.HoldEntityTicking(world.ChunkPos{X: cx, Z: cz}))
		hx, hz := cx*16+4, cz*16+4
		w.SetBlock(hx, 64, hz, hopperState)
		w.EnsureBlockEntity(hx, 64, hz, world.KindHopper)
		hoppers[i] = [2]int32{hx, hz}
	}
	stone := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
	for i := range numItems {
		c := int32(i % numChunks)
		cx, cz := c%6, c/6
		x := float64(cx*16) + float64((i/numChunks)%14+1) + 0.05*float64(i%20)
		z := float64(cz*16) + float64((i/(numChunks*14))%14+1) + 0.05*float64((i*7)%20)
		y := 65.0 + 0.05*float64(i%5)
		s.spawnItem(w, stone, x, y, z, 0, 0, 0, 0)
	}
	w.FlushLighting()
	b.Cleanup(s.dropItemColumns)

	// Warm the map storage once so the loop measures steady-state clear and refill.
	s.indexItemColumns(w)
	for _, h := range hoppers {
		s.itemsOverColumn(w, h[0], 64, h[1])
	}

	b.ReportAllocs()
	for b.Loop() {
		s.indexItemColumns(w)
		for _, h := range hoppers {
			s.itemsOverColumn(w, h[0], 64, h[1])
		}
	}
}

func BenchmarkCartBelowPotChunk(b *testing.B) {
	s, w := newBlockBenchServer(b, 0)
	pos := world.ChunkPos{}
	c, _ := w.Acquire(pos)
	b.Cleanup(func() { w.Release(pos) })
	cart := s.spawnMinecart(w, "minecraft:hopper_minecart", 4.5, 64, 4.5)
	w.SetBlock(4, 65, 4, registry.BlockDecoratedPot.DefaultState())
	w.EnsureBlockEntity(4, 65, 4, world.KindDecoratedPot)
	w.FlushLighting()
	warm := w.CachedChunkPacket(c)
	b.ReportAllocs()
	for b.Loop() {
		s.hopperCartSuck(cart)
		if w.CachedChunkPacket(c) != warm {
			b.Fatal("a failed pull rebuilt the chunk packet")
		}
	}
}
