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
			if got := q.pop(); got != last || len(q) != 0 {
				t.Fatalf("pop singleton = %+v, len = %d", got, len(q))
			}
		})
	}
}

func TestScheduledTickQueuesDispatchInOrder(t *testing.T) {
	repeater := scheduledTick{pos: blockKey{1, 0, 0}, block: registry.BlockRepeater, due: 4, seq: 4}
	p := &Physics{
		now:         4,
		liveDue:     make(map[blockBook]int64),
		blockBooked: map[blockBook]bool{{repeater.pos, repeater.block}: true},
	}
	newFluid := scheduledTick{pos: blockKey{17, 0, 0}, due: 4, seq: 10, fluid: lavaFluidType}
	newBlock := scheduledTick{pos: blockKey{18, 0, 0}, due: 4, seq: 11}
	want := []scheduledTick{
		{due: 4, seq: -1},
		repeater,
		{due: 3, seq: 3, fluid: lavaFluidType},
		{due: 4, seq: 2, priority: tickPriorityHigh, fluid: lavaFluidType},
		{due: 4, seq: 1, fluid: lavaFluidType},
		newFluid,
		{pos: blockKey{3, 0, 0}, due: 2, priority: tickPriorityEvent, seq: 7, event: 1},
		{pos: blockKey{4, 0, 0}, due: 1, priority: tickPriorityFinalize, seq: 8},
	}
	for _, i := range []int{6, 2, 3, 7, 1, 0, 4} {
		p.pushTick(want[i])
	}
	p.pushTick(scheduledTick{pos: blockKey{2, 0, 0}, due: 5, seq: 5})
	p.pushTick(scheduledTick{due: 5, seq: 6, fluid: lavaFluidType})
	var got []scheduledTick
	for visit := range p.dueVisits {
		if len(got) == 0 {
			if p.blockBooked[blockBook{repeater.pos, repeater.block}] || !p.hasTickDueAt(repeater.pos, repeater.block, p.now) {
				t.Fatal("collected repeater should be unbooked and visible to willTickThisTick")
			}
			p.pushTick(newBlock)
			p.pushTick(newFluid)
		}
		got = append(got, visit.scheduledTick)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("due visits = %+v, want %+v", got, want)
	}
	if p.queues[blockTickKind][0] != newBlock {
		t.Fatal("block tick booked during dispatch should wait for the next turn")
	}
}

func TestHasTickDueAtMatchesLinearScan(t *testing.T) {
	const due = 100
	const block = registry.BlockObserver
	pos := blockKey{1, 64, 1}
	overdue := scheduledTick{pos: pos, block: block, due: due - 1}
	future := scheduledTick{pos: pos, block: block, due: due + 1}
	current := scheduledTick{pos: pos, block: block, due: due}
	predecessor := scheduledTick{pos: pos, block: registry.BlockComposter, due: due}
	water := fluidTypeOf(fluidHolding(waterByLevel[0]))
	fluid := scheduledTick{pos: pos, due: due, fluid: water, seq: 2}
	event := scheduledTick{pos: pos, block: block, due: due, event: 1}
	cancelled := scheduledTick{pos: pos, due: due, priority: tickPriorityFinalize, seq: 3}
	other := scheduledTick{pos: blockKey{1, 65, 1}, block: block, due: due, seq: 1}

	for _, tc := range []struct {
		name  string
		queue tickQueue
	}{
		{"parked only", nil},
		{"overdue only", tickQueue{overdue}},
		{"future only", tickQueue{future}},
		{"same due at a different position", tickQueue{other}},
		{"same due for predecessor", tickQueue{predecessor}},
		{"cancelled only", tickQueue{cancelled}},
		{"event due now", tickQueue{event}},
		{"fluid under an overdue parent", tickQueue{overdue, other, fluid}},
		{"current and predecessor", tickQueue{current, predecessor}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &Physics{liveDue: make(map[blockBook]int64), cancelled: map[int64]struct{}{cancelled.seq: {}}}
			for _, tick := range tc.queue {
				p.pushTick(tick)
			}
			p.park(current)
			want := slices.ContainsFunc(p.queues[blockTickKind], func(tick scheduledTick) bool {
				return tick.pos == pos && tick.block == block && tick.due == due && tick.ordinaryBlockTick()
			})
			if got := p.hasTickDueAt(pos, block, due); got != want {
				t.Errorf("hasTickDueAt(%v, %d) = %t, linear scan = %t", pos, due, got, want)
			}
		})
	}
}

// BenchmarkHasTickDueAt checks that the lookup does not grow with the queue.
func BenchmarkHasTickDueAt(b *testing.B) {
	for _, n := range []int{100, 100000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			p := &Physics{liveDue: make(map[blockBook]int64)}
			for i := range n {
				p.pushTick(scheduledTick{pos: blockKey{int32(i), 64, 0}, due: 10, seq: int64(i)})
			}
			pos := blockKey{int32(n / 2), 64, 0}
			b.ResetTimer()
			for range b.N {
				if !p.hasTickDueAt(pos, registry.BlockAir, 10) || p.hasTickDueAt(pos, registry.BlockAir, 11) {
					b.Fatal("wrong answer")
				}
			}
		})
	}
}

// A finalize visit that is popped, parked, cancelled and released leaves the
// other visit at its position and due tick intact.
func TestHasTickDueAtAfterParkedFinalizeCancel(t *testing.T) {
	const due = 100
	pos := blockKey{1, 64, 1}
	p := &Physics{cancelled: map[int64]struct{}{}, finalizeSeq: map[blockKey]int64{}, liveDue: make(map[blockBook]int64)}
	fin := scheduledTick{pos: pos, block: registry.BlockMovingPiston, due: due, priority: tickPriorityFinalize, seq: 1}
	other := scheduledTick{pos: pos, block: registry.BlockObserver, due: due, seq: 2}
	p.finalizeSeq[pos] = fin.seq
	p.pushTick(fin)
	p.park(p.popTick(pistonLandingKind))
	p.pushTick(other)
	p.cancelPistonFinalize(pos.x, pos.y, pos.z)
	if got := p.hasTickDueAt(pos, other.block, due); !got {
		t.Fatalf("hasTickDueAt = %t with the other visit still queued", got)
	}
	p.releaseParked()
	if !p.hasTickDueAt(pos, other.block, due) || p.hasTickDueAt(pos, fin.block, due) {
		t.Errorf("queue after releasing cancelled landing = %v, want only the observer tick indexed", p.queues[blockTickKind])
	}
}
