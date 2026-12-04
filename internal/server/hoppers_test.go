package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func TestHopperItemBoxGrowsInSectionAndRegistrationOrder(t *testing.T) {
	s := &Server{}
	w := new(world.World)
	stack := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
	// SectionPos.asLong orders X as signed, then Z and Y as unsigned.
	positions := [...]struct{ x, y, z float64 }{
		{-0.25, 0.25, 0.25}, {-0.25, -0.25, 0.25},
		{-0.25, 0.25, -0.25}, {-0.25, -0.25, -0.25},
		{0.25, 0.25, 0.25}, {0.25, -0.25, 0.25},
		{0.25, 0.25, -0.25}, {0.25, -0.25, -0.25},
	}
	const drops = 129
	var wantBySection [len(positions)][]*itemEntity
	for i := range drops {
		section := len(positions) - 1 - i%len(positions)
		p := positions[section]
		it := s.spawnItem(w, stack, p.x, p.y, p.z, 0, 0, 0, 0)
		wantBySection[section] = append(wantBySection[section], it)
	}
	var buf [64]*itemEntity
	buf[0] = wantBySection[0][0]
	got := s.itemEntitiesIn(buf[:1], w, -0.5, -0.5, -0.5, 0.5, 0.5, 0.5)
	var want []*itemEntity
	for _, section := range wantBySection {
		want = append(want, section...)
	}
	assertHopperItemOrder(t, got, want...)

	t.Run("swap removal", func(t *testing.T) {
		s := &Server{}
		removed := s.spawnItem(w, stack, 0.5, 16, 0.5, 0, 0, 0, 0)
		first := s.spawnItem(w, stack, 0.5, 16, 0.5, 0, 0, 0, 0)
		last := s.spawnItem(w, stack, 0.5, 16, 0.5, 0, 0, 0, 0)
		// Removing the first slot moves the last registration ahead of first.
		s.itemsMu.Lock()
		itemTracker.unfile(removed)
		s.itemsMu.Unlock()
		got := s.itemEntitiesIn(buf[:0], w, 0, 15, 0, 1, 17, 1)
		assertHopperItemOrder(t, got, first, last)
	})

	t.Run("feet below vertical boundary", func(t *testing.T) {
		s := &Server{}
		above := s.spawnItem(w, stack, 0.5, 16, 0.5, 0, 0, 0, 0)
		// Both centres are above Y=16, but the second drop's feet are below it.
		straddling := s.spawnItem(w, stack, 0.5, 16-1.0/16, 0.5, 0, 0, 0, 0)
		got := s.itemEntitiesIn(buf[:0], w, 0, 15, 0, 1, 17, 1)
		assertHopperItemOrder(t, got, straddling, above)
	})
}

func assertHopperItemOrder(t *testing.T, got []*itemEntity, want ...*itemEntity) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("itemEntitiesIn returned %d items, want %d", len(got), len(want))
	}
	for i, it := range got {
		if it.item.ID != want[i].item.ID {
			t.Fatalf("item at index %d has ID %d, want %d", i, it.item.ID, want[i].item.ID)
		}
	}
}

func TestHopperColumnSeesItemRegisteredDuringPass(t *testing.T) {
	s := &Server{}
	w, err := world.NewWorld(t.TempDir(), world.NewFlatGenerator())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	const y = -16
	over := func(h *world.BlockEntity) bool {
		return s.itemsOverColumn(w, h, hopperBox(h))
	}
	h := &world.BlockEntity{Y: y}
	stack := protocol.ItemStack{ItemID: int32(registry.ItemDirt), Count: 1}
	s.spawnItem(w, stack, 15.95, y+1, 0.5, 0, 0, 0, 0)
	s.indexItemColumns(w)
	left, right, other := &world.BlockEntity{X: 15, Y: y}, &world.BlockEntity{X: 16, Y: y}, &world.BlockEntity{X: 31, Y: y}
	if !over(right) {
		t.Fatal("first query missed the drop straddling the chunk edge")
	}
	if got := s.itemCols.scanned[world.ChunkPos{}]; got != chunkQueried {
		t.Fatalf("chunk state after one query = %d, want queried", got)
	}
	if !over(right) {
		t.Fatal("second query missed the drop straddling the chunk edge")
	}
	if got := s.itemCols.scanned[world.ChunkPos{}]; got != chunkIndexed {
		t.Fatalf("chunk state after two queries = %d, want indexed", got)
	}
	if !over(left) || !over(right) {
		t.Fatal("indexed query missed the drop straddling the chunk edge")
	}
	if over(h) || over(other) {
		t.Fatal("distant hopper matched")
	}

	s.indexItemColumns(w)
	if over(other) {
		t.Fatal("empty hopper column reported an item")
	}
	over(other)
	if got := s.itemCols.scanned[world.ChunkPos{X: 1}]; got != chunkIndexed {
		t.Fatalf("chunk state after two empty queries = %d, want indexed", got)
	}
	s.spawnItem(w, stack, 31.5, y+1, 0.5, 0, 0, 0, 0)
	if !over(other) {
		t.Fatal("drop added after a negative query was missed")
	}
}

func TestHopperSeesMidTickVehiclesAndItems(t *testing.T) {
	dirt := protocol.ItemStack{ItemID: int32(registry.ItemDirt), Count: 1}
	hopperState := registry.MustState("minecraft:hopper", map[string]string{"facing": "down", "enabled": "true"})

	cases := []struct {
		name  string
		spawn func(t *testing.T, s *Server, w *world.World)
	}{
		{
			name: "chest_minecart",
			spawn: func(t *testing.T, s *Server, w *world.World) {
				if got := s.cartColsEmptyWorld.Load(); got != w {
					t.Fatalf("cartColsEmptyWorld = %p, want %p", got, w)
				}
				if got := s.entityContainerAt(w, 0.5, 65.5, 0.5, nil); got != nil {
					t.Fatalf("entityContainerAt before spawn = %v, want nil", got)
				}
				// A non-container cart must not drop the empty fast path.
				s.spawnMinecart(w, "minecraft:minecart", 0.5, 65, 0.5)
				if got := s.cartColsEmptyWorld.Load(); got != w {
					t.Fatalf("cartColsEmptyWorld after plain cart = %p, want %p", got, w)
				}
				cart := s.spawnMinecart(w, "minecraft:chest_minecart", 0.5, 65, 0.5)
				s.minecartsMu.Lock()
				cart.cargo.slots[0] = dirt
				s.minecartsMu.Unlock()
			},
		},
		{
			name: "chest_boat",
			spawn: func(t *testing.T, s *Server, w *world.World) {
				if got := s.cartColsEmptyWorld.Load(); got != w {
					t.Fatalf("cartColsEmptyWorld = %p, want %p", got, w)
				}
				if got := s.entityContainerAt(w, 0.5, 65.5, 0.5, nil); got != nil {
					t.Fatalf("entityContainerAt before spawn = %v, want nil", got)
				}
				// A non-chest boat must not drop the empty fast path.
				s.spawnBoat(w, "minecraft:oak_boat", 0.5, 65, 0.5, 0, customName{})
				if got := s.cartColsEmptyWorld.Load(); got != w {
					t.Fatalf("cartColsEmptyWorld after plain boat = %p, want %p", got, w)
				}
				boat := s.spawnBoat(w, "minecraft:oak_chest_boat", 0.5, 65, 0.5, 0, customName{})
				s.boatsMu.Lock()
				boat.cargo[0] = dirt
				s.boatsMu.Unlock()
			},
		},
		{
			name: "dropped_item",
			spawn: func(t *testing.T, s *Server, w *world.World) {
				if s.itemCols == nil {
					t.Fatal("item column index is inactive before spawn")
				}
				if got := s.itemCount.Load(); got != 0 {
					t.Fatalf("itemCount = %d, want 0", got)
				}
				h := &world.BlockEntity{Y: 64}
				if s.itemsOverColumn(w, h, hopperBox(h)) {
					t.Fatal("itemsOverColumn before spawn = true, want false")
				}
				s.spawnItem(w, dirt, 0.5, 65, 0.5, 0, 0, 0, 0)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Default()
			cfg.OnlineMode = false
			cfg.LevelName = t.TempDir()
			cfg.LevelType = TestFlatLevelType
			s, err := newServer(cfg, 1)
			if err != nil {
				t.Fatal(err)
			}
			s.SetSpawning(false)
			t.Cleanup(s.Shutdown)

			w := s.world
			pos := world.ChunkPos{X: 0, Z: 0}
			w.Acquire(pos)
			t.Cleanup(func() { w.Release(pos) })
			t.Cleanup(w.HoldEntityTicking(pos))

			// The first hopper builds the indexes before the spawn at the second hopper's turn.
			w.SetBlock(8, 64, 0, hopperState)
			w.EnsureBlockEntity(8, 64, 0, world.KindHopper)
			w.SetBlock(0, 64, 0, hopperState)
			be := w.EnsureBlockEntity(0, 64, 0, world.KindHopper)
			w.TickTime()

			s.blockEntityTickSeam = func(cur *world.BlockEntity) {
				if cur == be {
					tc.spawn(t, s, w)
				}
			}
			s.tickBlockEntities()
			s.blockEntityTickSeam = nil

			if got := be.Slots[0]; got.ItemID != dirt.ItemID || got.Count != 1 {
				t.Fatalf("hopper slot 0 after same-tick spawn = %+v, want %+v", got, dirt)
			}
		})
	}
}

func TestColumnKeyDistinct(t *testing.T) {
	xs := []int32{-30_000_000, -1, 0, 1, 30_000_000}
	ys := []int32{-2048, -64, -1, 0, 1, 319, 2047}
	zs := []int32{-30_000_000, -1, 0, 1, 30_000_000}
	seen := make(map[int64][3]int32, len(xs)*len(ys)*len(zs))
	for _, x := range xs {
		for _, y := range ys {
			for _, z := range zs {
				k := entity.PackBlockPos(x, y, z)
				if prev, dup := seen[k]; dup {
					t.Fatalf("PackBlockPos(%d,%d,%d) collided with %v (%#x)", x, y, z, prev, k)
				}
				seen[k] = [3]int32{x, y, z}
			}
		}
	}
}

func hopperBox(h *world.BlockEntity) entity.AABB {
	x0, y0, z0, x1, y1, z1 := h.HopperSuckBox()
	return entity.NewAABB(x0, y0, z0, x1, y1, z1)
}
