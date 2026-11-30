package world

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/registry"
)

// bubbleWorld lays a water column of the given height over a base block at
// (0, GroundLevel-1, 0), with the engine's visits not yet run.
func bubbleWorld(t *testing.T, base uint16, height int32) (*World, *Physics, *int64) {
	w, p := newPhysicsWorld(t)
	clock := new(int64)
	setBlock(t, w, p, 0, GroundLevel-1, 0, base)
	for y := range height {
		setBlock(t, w, p, 0, GroundLevel+y, 0, waterByLevel[0])
	}
	return w, p, clock
}

func runTicks(p *Physics, clock *int64, n int) {
	for range n {
		*clock++
		p.Tick(*clock)
	}
}

func TestSoulSandGrowsALiftingColumn(t *testing.T) {
	w, p, clock := bubbleWorld(t, registry.BlockStates["minecraft:soul_sand"], 4)
	runTicks(p, clock, 19)
	if got := w.BlockAt(0, GroundLevel, 0); got == bubbleUpState {
		t.Fatal("the column grew before its 20-tick check")
	}
	runTicks(p, clock, 1)
	for y := range int32(4) {
		if got := w.BlockAt(0, GroundLevel+y, 0); got != bubbleUpState {
			t.Errorf("block %d above the soul sand = %d, want a lifting column (%d)", y, got, bubbleUpState)
		}
	}
	if got := w.BlockAt(0, GroundLevel+4, 0); got != 0 {
		t.Errorf("the cell above the water = %d, want air", got)
	}
}

func TestMagmaBlockGrowsADraggingColumn(t *testing.T) {
	w, p, clock := bubbleWorld(t, registry.BlockStates["minecraft:magma_block"], 3)
	runTicks(p, clock, 22)
	for y := range int32(3) {
		if got := w.BlockAt(0, GroundLevel+y, 0); got != bubbleDownState {
			t.Errorf("block %d above the magma = %d, want a dragging column (%d)", y, got, bubbleDownState)
		}
	}
}

func TestBreakingTheBaseRemovesTheColumn(t *testing.T) {
	w, p, clock := bubbleWorld(t, registry.BlockStates["minecraft:soul_sand"], 3)
	runTicks(p, clock, 22)
	setBlock(t, w, p, 0, GroundLevel-1, 0, registry.BlockStates["minecraft:cobblestone"])
	runTicks(p, clock, 7)
	for y := range int32(3) {
		if got := w.BlockAt(0, GroundLevel+y, 0); got != waterByLevel[0] {
			t.Errorf("block %d above the stone = %d, want still water", y, got)
		}
	}
}

func TestBubbleChecksKeepEarliestDeadline(t *testing.T) {
	w := newTestWorld(t, NewFlatGenerator())
	t.Cleanup(func() { w.Close() })
	p := NewPhysics(w)
	p.now = 0
	p.bookBubble(0, 64, 0, registry.BlockWater, 20)
	p.bookBubble(1, 64, 0, registry.BlockBubbleColumn, 5) // earlier insertion lowers the minimum
	p.now = 3
	p.bookBubble(1, 64, 0, registry.BlockBubbleColumn, 40) // duplicate keeps its deadline
	if p.bubbleNext != 5 || p.bubbleDue[blockBook{blockKey{1, 64, 0}, registry.BlockBubbleColumn}] != 5 {
		t.Fatalf("next = %d, due = %v, want 5", p.bubbleNext, p.bubbleDue)
	}
	var changes []BlockChange
	p.now = 4
	p.bubbleTicks(&changes)
	if len(p.bubbleDue) != 2 {
		t.Fatal("a check ran before its deadline")
	}
	p.now = 5
	p.bubbleTicks(&changes)
	if len(p.bubbleDue) != 1 || p.bubbleNext != 20 {
		t.Fatalf("after first batch: due = %v, next = %d, want one entry, 20", p.bubbleDue, p.bubbleNext)
	}
	p.now = 19
	p.bubbleTicks(&changes)
	if len(p.bubbleDue) != 1 {
		t.Fatal("the later check ran early")
	}
	p.now = 20
	p.bubbleTicks(&changes)
	if len(p.bubbleDue) != 0 {
		t.Fatal("the later batch did not run")
	}
}

func BenchmarkBubbleChecksPending(b *testing.B) {
	for _, n := range []int{0, 256, 4096} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { w.Close() })
			p := NewPhysics(w)
			p.now = 0
			for i := range n {
				p.bookBubble(int32(i%64), 64, int32(i/64), registry.BlockWater, 20)
			}
			p.now = 1
			var changes []BlockChange
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				p.bubbleTicks(&changes)
			}
			if len(p.bubbleDue) != n {
				b.Fatalf("%d bookings remain, want %d", len(p.bubbleDue), n)
			}
		})
	}
}
