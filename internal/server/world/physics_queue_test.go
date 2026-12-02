package world

import (
	"cmp"
	"fmt"
	"math/rand"
	"slices"
	"testing"

	"github.com/golem-mc/golem/registry"
)

func TestScheduledTickQueueOrder(t *testing.T) {
	for _, initialize := range []bool{false, true} {
		t.Run(map[bool]string{false: "push", true: "init"}[initialize], func(t *testing.T) {
			rng := rand.New(rand.NewSource(3422))
			var q tickQueue
			var want []scheduledTick
			for seq := range int64(2000) {
				tick := scheduledTick{due: rng.Int63n(20), priority: rng.Intn(7) - 3, seq: seq}
				want = append(want, tick)
				if initialize {
					q = append(q, tick)
				} else {
					q.push(tick)
				}
			}
			if initialize {
				q.init()
				q.init() // Heap initialization is idempotent.
			}
			for range 200 {
				i := rng.Intn(len(q))
				removed := q[i]
				if got := q.remove(i); got != removed {
					t.Fatalf("remove(%d) = %+v, want %+v", i, got, removed)
				}
				want = slices.DeleteFunc(want, func(tick scheduledTick) bool { return tick.seq == removed.seq })
			}
			if len(q) != len(want) {
				t.Fatalf("queue length = %d, want %d", len(q), len(want))
			}
			slices.SortFunc(want, func(a, b scheduledTick) int {
				if order := cmp.Compare(a.due, b.due); order != 0 {
					return order
				}
				if order := cmp.Compare(a.priority, b.priority); order != 0 {
					return order
				}
				return cmp.Compare(a.seq, b.seq)
			})
			for i, tick := range want {
				if got := q.pop(); got != tick {
					t.Fatalf("pop %d = %+v, want %+v", i, got, tick)
				}
			}
			q.init()
			last := scheduledTick{seq: 2000}
			q.push(last)
			if got := q.remove(0); got != last || len(q) != 0 {
				t.Fatalf("remove singleton = %+v, len = %d", got, len(q))
			}
		})
	}
}

func TestScheduledTickCollectionReleasesOnlySelectedBookings(t *testing.T) {
	w, p := newOneChunkPhysics(t)
	p.now = 4
	first := scheduledTick{pos: blockKey{1, 64, 1}, block: registry.BlockRedstoneLamp, due: 4, priority: tickPriorityHigh}
	survival := blockKey{2, 64, 1}
	overflow := scheduledTick{pos: blockKey{3, 64, 1}, block: registry.BlockStone, due: 4}
	parked := scheduledTick{pos: blockKey{16, 64, 1}, block: registry.BlockStone, due: 3}
	future := scheduledTick{pos: blockKey{4, 64, 1}, block: registry.BlockStone, due: 5}
	fluid := scheduledTick{pos: survival, fluid: lavaFluidType, due: 3}
	for _, tick := range []scheduledTick{first, overflow, parked, future, fluid} {
		if !p.insertTick(tick) {
			t.Fatalf("setup: failed to book %+v", tick)
		}
	}
	w.SetBlock(survival.x, survival.y, survival.z, registry.BlockPointedDripstone.DefaultState())
	p.scheduleSurvival(survival.x, survival.y, survival.z, 3)
	p.fallBooked[survival] = true
	p.schedulePistonEvent(5, 64, 1, dirEast, 0)
	p.tickFilter = func(cp ChunkPos) bool { return cp.X == 0 }

	p.collectDueTicks(blockTickKind, 2)
	if len(p.collected) != 2 || p.collected[0].pos != survival || !p.collected[0].fall || p.collected[1].pos != first.pos {
		t.Fatalf("collected blocks = %+v, want the fall followed by the lamp", p.collected)
	}
	if p.survivalBooked[survival] || p.fallBooked[survival] {
		t.Fatal("collected survival tick still holds a booking")
	}
	p.scheduleSurvival(survival.x, survival.y, survival.z, 8)
	if !p.survivalBooked[survival] {
		t.Fatal("could not replace the collected survival tick")
	}
	if !p.insertTick(first) {
		t.Fatal("could not replace the collected lamp tick")
	}
	for _, tick := range []scheduledTick{overflow, parked, future, fluid} {
		if p.insertTick(tick) {
			t.Fatalf("released an uncollected booking %+v", tick)
		}
	}
	if len(p.queues[pistonTickKind]) != 1 || len(p.pendingEvent) != 1 {
		t.Fatal("block collection changed the piston event queue")
	}

	p.collected = p.collected[:0]
	p.collectDueTicks(fluidTickKind, 1)
	if len(p.collected) != 1 || p.collected[0].pos != fluid.pos || p.collected[0].fluid != fluid.fluid {
		t.Fatalf("collected fluids = %+v, want the lava visit", p.collected)
	}
	if !p.insertTick(fluid) {
		t.Fatal("could not replace the collected lava tick")
	}
}

func TestWillBlockTickTracksRemainingCollectedVisits(t *testing.T) {
	_, p := newOneChunkPhysics(t)
	p.now = 4
	pos := blockKey{1, 64, 1}
	other := blockKey{2, 64, 1}
	observer := registry.BlockObserver
	p.insertTick(scheduledTick{pos: pos, block: observer, due: 3})
	p.insertTick(scheduledTick{pos: other, block: observer, due: 4})
	p.insertTick(scheduledTick{pos: pos, block: registry.BlockRepeater, due: 5})
	if p.willBlockTick(pos, observer) {
		t.Fatal("a queued tick should become visible only after collection")
	}
	p.collectDueTicks(blockTickKind, maxBlockTicksPerTick)
	if !p.willBlockTick(pos, observer) || !p.willBlockTick(other, observer) || p.willBlockTick(pos, registry.BlockRepeater) {
		t.Fatal("lookup should find both collected observers, including the overdue one")
	}
	p.insertTick(scheduledTick{pos: pos, block: observer, due: 8})
	p.ClearTicksIn(1, 64, 1, 1, 64, 1)
	if p.willBlockTick(pos, observer) || !p.willBlockTick(other, observer) {
		t.Fatal("clear should remove only the collected observer inside the box")
	}
}

// BenchmarkWillBlockTick checks that repeated lookups do not scan the batch.
func BenchmarkWillBlockTick(b *testing.B) {
	for _, n := range []int{100, 65536} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			p := &Physics{}
			for i := range n {
				p.collected = append(p.collected, scheduledTick{pos: blockKey{int32(i), 64, 0}})
			}
			pos := blockKey{int32(n / 2), 64, 0}
			if !p.willBlockTick(pos, registry.BlockAir) {
				b.Fatal("missing visit")
			}
			for b.Loop() {
				if !p.willBlockTick(pos, registry.BlockAir) || p.willBlockTick(pos, registry.BlockObserver) {
					b.Fatal("wrong answer")
				}
			}
		})
	}
}

func TestCollectAfterParkedFinalizeCancel(t *testing.T) {
	_, p := newOneChunkPhysics(t)
	p.now = 4
	pos := blockKey{1, 64, 1}
	p.schedulePistonFinalize(pos.x, pos.y, pos.z, 4)
	p.tickFilter = func(ChunkPos) bool { return false }
	if _, ok := p.popDueTick(pistonTickKind); ok || len(p.parked[ChunkPos{}]) != 1 {
		t.Fatal("the landing should be parked")
	}
	p.cancelPistonFinalize(pos.x, pos.y, pos.z)
	p.insertTick(scheduledTick{pos: pos, block: registry.BlockObserver, due: 4})
	p.tickFilter = nil
	p.releaseParked()
	if _, ok := p.popDueTick(pistonTickKind); ok || len(p.cancelled) != 0 {
		t.Fatal("the cancelled landing should have been skipped")
	}
	p.collectDueTicks(blockTickKind, maxBlockTicksPerTick)
	if !p.willBlockTick(pos, registry.BlockObserver) {
		t.Fatal("cancelling the landing lost the observer tick")
	}
}
