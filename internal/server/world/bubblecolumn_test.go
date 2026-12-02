package world

import (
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
	w.Acquire(ChunkPos{})
	p := NewPhysics(w)
	p.bookBubble(0, 64, 0, registry.BlockWater, 20)
	p.bookBubble(1, 64, 0, registry.BlockBubbleColumn, 5)
	p.bookBubble(1, 64, 0, registry.BlockBubbleColumn, 40)
	p.Tick(4)
	count := func(want int) {
		t.Helper()
		if got := len(p.BlockTicksIn(0, 64, 0, 1, 64, 0)); got != want {
			t.Fatalf("pending block ticks = %d, want %d", got, want)
		}
	}
	count(2)
	p.Tick(5)
	count(1)
	p.Tick(19)
	count(1)
	p.Tick(20)
	count(0)
}
