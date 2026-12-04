package server

import (
	"slices"
	"strconv"
	"testing"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func addPickupBenchClient(s *Server, dim *dimension, x, z float64) *client {
	p := &player.Player{UUID: uuid.New(), EntityID: s.nextEntity()}
	p.SetPosition(player.Position{X: x, Y: 64, Z: z})
	c := &client{srv: s, player: p}
	c.dim.Store(dim)
	s.assignPlayerSlot(c)
	s.mu.Lock()
	s.clients[p.UUID] = c
	s.mu.Unlock()
	return c
}

func pickupTestClient(dim *dimension, x, z float64) *client {
	p := &player.Player{UUID: uuid.New()}
	p.SetPosition(player.Position{X: x, Y: 64, Z: z})
	c := &client{player: p}
	c.dim.Store(dim)
	return c
}

func TestPlayerItemPickupIndexOrder(t *testing.T) {
	w, other := &world.World{}, &world.World{}
	dim, otherDim := &dimension{w: w}, &dimension{w: other}
	var clients []*client
	for i := range 12 {
		clients = append(clients, pickupTestClient(dim, 13+float64(i)*0.7, 3))
	}
	clients = append(clients, pickupTestClient(dim, 100, 100))
	foreign := pickupTestClient(otherDim, 16, 3)
	clients = append(clients, foreign)

	reach := make([]entity.AABB, len(clients))
	for i, c := range clients {
		pos := c.player.Position()
		reach[i] = entity.PlayerTouchBox(pos.X, pos.Y, pos.Z, 0.6, 1.8, entity.AABB{})
	}
	reach[12] = entity.PlayerTouchBox(100, 64, 100, 0.6, 1.8, entity.NewAABB(12, 64, 2, 101, 65, 101))

	ix := &pickupIndex{reach: reach, eligible: allTrue(len(reach))}
	ix.build()
	if !ix.indexed {
		t.Fatal("index not used")
	}
	direct := func(it *itemEntity) *client {
		for i, c := range clients {
			if c.theWorld() == it.w && canPickUp(c) && it.item.AllowsPickup(c.player.UUID) && reach[i].Crosses(entity.NewAABB(it.item.BlastBox())) {
				return c
			}
		}
		return nil
	}
	stack := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
	newItem := func(w *world.World, x, z float64) *itemEntity {
		return &itemEntity{item: entity.NewItem(1, stack, x, 64, z, 0, 0, 0, 0, 0), w: w}
	}
	owner := clients[5].player.UUID
	var names []int
	for i := range 80 {
		x := 11 + float64(i)*0.2
		it := newItem(w, x, 3)
		if i%3 == 0 {
			it.item.Target = &owner
		}
		want := direct(it)
		got := ix.candidate(it, clients, 0)
		if (got == nil) != (want == nil) || got != nil && got.collector != want {
			t.Fatalf("item %d at x=%v: index %v, direct %v", i, x, got, want)
		}
		if want != nil {
			names = append(names, slices.Index(clients, want))
		}
	}
	if got := ix.candidate(newItem(w, 100, 100), clients, 0); got == nil || got.collector != clients[12] {
		t.Fatalf("far item: %v", got)
	}
	if first := ix.candidate(newItem(w, 100, 100), clients, 0); first != nil {
		if got := ix.candidate(first.entity, clients, first.next); got != nil {
			t.Fatalf("follow-up after the only toucher: %v", got.collector)
		}
	}
	if got := ix.candidate(newItem(other, 16, 3), clients, 0); got == nil || got.collector != foreign {
		t.Fatalf("other-dimension item: %v", got)
	}
	reach[12] = entity.PlayerTouchBox(100, 64, 100, 0.6, 1.8, entity.NewAABB(12, 64, 2, 301, 65, 101))
	ix.build()
	if ix.indexed {
		t.Fatal("index used for a box spanning more than eight cells")
	}
	if len(names) < 20 || slices.Max(names) == 0 {
		t.Fatalf("test covers too little: %v", names)
	}
}

func BenchmarkDistantPlayerItemPickups(b *testing.B) {
	for _, n := range []int{1, 20, 100} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			s, w := newTrackerBenchServer(b)
			s.mu.Lock()
			clear(s.clients)
			s.mu.Unlock()
			dim := s.allDims()[0]
			for i := range n {
				addPickupBenchClient(s, dim, float64(4*(i%10)), float64(4*(i/10)))
			}
			stack := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
			for i := range 2000 {
				s.spawnItem(w, stack, 500+float64(i%64), 64, float64(i/64), 0, 0, 0, 0)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				s.tickItemPickups()
			}
			b.StopTimer()
			for _, it := range s.items {
				if it.item.Dead {
					b.Fatal("an item was picked up")
				}
			}
		})
	}
}

func BenchmarkClusteredPickupCandidate(b *testing.B) {
	for _, n := range []int{20, 100} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			w := &world.World{}
			dim := &dimension{w: w}
			clients := make([]*client, n)
			reach := make([]entity.AABB, n)
			for i := range clients {
				clients[i] = pickupTestClient(dim, 15.8+float64(i%4)*0.1, 3)
				pos := clients[i].player.Position()
				reach[i] = entity.PlayerTouchBox(pos.X, pos.Y, pos.Z, 0.6, 1.8, entity.AABB{})
			}
			ix := &pickupIndex{reach: reach, eligible: allTrue(len(reach))}
			ix.build()
			stack := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
			it := &itemEntity{item: entity.NewItem(1, stack, 16, 64, 3, 0, 0, 0, 0, 0), w: w}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if ix.candidate(it, clients, 0) == nil {
					b.Fatal("no candidate")
				}
			}
		})
	}
}

func allTrue(n int) []bool {
	b := make([]bool, n)
	for i := range b {
		b[i] = true
	}
	return b
}
