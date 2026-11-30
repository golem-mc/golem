package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func TestHopperReusesDoubleChestTargetUntilPartnerChanges(t *testing.T) {
	s, w := newBlockBenchServer(t, 0)
	const x, y, z = -1, 65, 1
	w.SetBlock(x, y, z, registry.MustState("minecraft:chest", map[string]string{"facing": "north", "type": "left"}))
	w.SetBlock(x+1, y, z, registry.MustState("minecraft:chest", map[string]string{"facing": "north", "type": "right"}))
	w.EnsureBlockEntity(x, y, z, world.KindChest)
	right := w.EnsureBlockEntity(x+1, y, z, world.KindChest)
	var cache world.HopperTargetCache
	stamp := w.ContainerStamp(x, z)

	hopperRefresh(w, &cache, x, y, z, stamp, 0)
	first := s.hopperTarget(w, &cache, x, y, z)
	if first == nil || first.entity() != right {
		t.Fatal("target did not resolve with the right half first")
	}
	hopperRefresh(w, &cache, x, y, z, stamp, 0)
	if next := s.hopperTarget(w, &cache, x, y, z); next != first {
		t.Fatal("cached lookup built a new target for the same halves")
	}

	w.RemoveBlockEntity(x+1, y, z)
	replacement := w.EnsureBlockEntity(x+1, y, z, world.KindChest)
	hopperRefresh(w, &cache, x, y, z, stamp, 0)
	refreshed := s.hopperTarget(w, &cache, x, y, z)
	if refreshed == nil || refreshed == first || refreshed.entity() != replacement {
		t.Fatal("partner replacement did not resolve a new target")
	}
	if first.entity() != right {
		t.Fatal("refresh changed the target returned before the replacement")
	}
}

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
	if len(got) != drops {
		t.Fatalf("itemEntitiesIn returned %d items, want %d", len(got), drops)
	}
	i := 0
	for _, section := range wantBySection {
		for _, want := range section {
			if got[i] != want {
				t.Fatalf("item at index %d has ID %d, want %d", i, got[i].item.ID, want.item.ID)
			}
			i++
		}
	}
}

func TestHopperColumnSeesItemRegisteredDuringPass(t *testing.T) {
	s := &Server{}
	w := new(world.World)
	s.indexItemColumns(w)
	if s.itemsOverColumn(w, 0, 0) {
		t.Fatal("empty hopper column reported an item")
	}
	if scanned := len(s.itemCols.scanned); scanned != 0 {
		t.Errorf("empty query scanned %d chunks, want 0", scanned)
	}

	stack := protocol.ItemStack{ItemID: int32(registry.ItemDirt), Count: 1}
	s.spawnItem(w, stack, 0.5, 65, 0.5, 0, 0, 0, 0)
	if !s.itemsOverColumn(w, 0, 0) {
		t.Fatal("hopper column missed the drop registered during the pass")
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
				if got := s.itemCount.Load(); got != 0 {
					t.Fatalf("itemCount = %d, want 0", got)
				}
				if s.itemsOverColumn(w, 0, 0) {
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
