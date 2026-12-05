package world

import (
	"reflect"
	"slices"
	"testing"

	"github.com/golem-mc/golem/registry"
)

// TestEveryRandomlyTickingStateHasAVisit checks that each state a die can
// land on names a random tick, so no landed die is spent on a block the
// dispatch does not know.
func TestEveryRandomlyTickingStateHasAVisit(t *testing.T) {
	for s := range uint16(registry.StateCount) {
		if randomlyTicking(s) && randomTickKinds[registry.BlockOf(s)] == rtNone {
			t.Errorf("%s (state %d) random-ticks with no visit", registry.BlockOf(s).Name(), s)
		}
	}
}

// The random tick pass, order-side: the server gathers the chunks from a map,
// whose iteration order Go randomizes, and the dice are one stream shared by
// every chunk. The engine therefore has to throw them in an order of its own,
// or the same world and the same seed do not replay.

// physicsWorldForOrder builds a flat world with the chunks around the origin
// held, the newPhysicsWorld layout without its one t.Parallel per test.
func physicsWorldForOrder(t *testing.T) (*World, *Physics) {
	t.Helper()
	w := newTestWorld(t, NewFlatGenerator())
	t.Cleanup(func() { w.Close() })
	for cx := int32(-1); cx <= 2; cx++ {
		for cz := int32(-1); cz <= 2; cz++ {
			w.Acquire(ChunkPos{X: cx, Z: cz})
		}
	}
	return w, NewPhysics(w)
}

// TestRandomTickThrowsItsDiceInAFixedChunkOrder checks the engine's replay
// promise: two worlds of the same leaves, seeded alike and ticked once,
// produce the same changes whichever order the caller hands the two chunks
// in. The same order twice is not enough - the caller's list is the one that
// varies.
func TestRandomTickThrowsItsDiceInAFixedChunkOrder(t *testing.T) {
	t.Parallel()
	w1, p1 := physicsWorldForOrder(t)
	w2, p2 := physicsWorldForOrder(t)
	leaf := leafState(t, map[string]string{"persistent": "false", "distance": "7"})

	// A full section of leaves in each of two chunks, so every die lands on
	// a leaf and the sampled cell, which the order decides, is the change.
	for x := range int32(32) {
		for y := int32(GroundLevel); y < GroundLevel+16; y++ {
			for z := range int32(16) {
				setBlock(t, w1, p1, x, y, z, leaf)
				setBlock(t, w2, p2, x, y, z, leaf)
			}
		}
	}

	for seed := range int64(4) {
		p1.SetSeed(seed)
		c1, _ := p1.RandomTick(1, []ChunkPos{{X: 0, Z: 0}, {X: 1, Z: 0}}, 1, 1)
		p2.SetSeed(seed)
		c2, _ := p2.RandomTick(1, []ChunkPos{{X: 1, Z: 0}, {X: 0, Z: 0}}, 1, 1)
		if !reflect.DeepEqual(c1, c2) {
			t.Fatalf("seed %d: the chunks in one order changed %v, the reverse %v", seed, c1, c2)
		}
	}
}

func TestDisabledRandomTickAdvancesTimeWithoutVisitingSections(t *testing.T) {
	t.Parallel()
	pos := ChunkPos{}
	const y = 96
	leaf := leafState(t, map[string]string{"persistent": "false", "distance": "7"})
	setup := func() (*Physics, *section) {
		w := newTestWorld(t, NewFlatGenerator())
		t.Cleanup(func() { w.Close() })
		c, _ := w.Acquire(pos)
		w.mu.Lock()
		sec := &c.sections[(y-worldMinY)/sectionSize]
		sec.setAll(leaf)
		// A mixed section builds its tick mask when the pass first reads it.
		sec.set(0, registry.BlockStone.DefaultState(), false)
		c.rebuildRandomTickSections()
		w.mu.Unlock()
		p := NewPhysics(w)
		p.SetSeed(123)
		return p, sec
	}
	p, sec := setup()
	control, _ := setup()
	chunks := []ChunkPos{pos}
	changes, decays := p.RandomTick(10, chunks, 0, 1)
	if p.now != 10 {
		t.Errorf("disabled tick advanced time to %d, want 10", p.now)
	}
	if changes != nil || decays != nil {
		t.Errorf("disabled tick returned changes=%v and decays=%v, want nil for both", changes, decays)
	}
	if sec.tickMask.Load() != nil {
		t.Error("disabled tick read a ticking section")
	}

	changes, decays = p.RandomTick(11, chunks, 8, 1)
	wantChanges, wantDecays := control.RandomTick(11, chunks, 8, 1)
	if len(wantChanges) == 0 || len(wantDecays) == 0 {
		t.Fatal("control tick did not decay leaves")
	}
	if !reflect.DeepEqual(changes, wantChanges) || !reflect.DeepEqual(decays, wantDecays) {
		t.Errorf("enabled tick returned changes=%v and decays=%v, want changes=%v and decays=%v", changes, decays, wantChanges, wantDecays)
	}
	if got, want := p.rng.Int63(), control.rng.Int63(); got != want {
		t.Errorf("next RNG draw is %d, want %d", got, want)
	}
}

func TestRandomTickSectionWriteTransitions(t *testing.T) {
	t.Parallel()
	w := newTestWorld(t, NewFlatGenerator())
	t.Cleanup(func() { w.Close() })
	pos := ChunkPos{}
	c, _ := w.Acquire(pos)
	p, dice := randomTickSectionTest(t, w)
	const baseY = 96
	x, y, z := dice.blockRandomPos(0, baseY, 0)
	stone, vine := registry.BlockStone.DefaultState(), registry.BlockVine.DefaultState()

	visits := 0
	p.SetVineSpreadRule(func() bool { visits++; return false })
	check := func(wantVisits int) {
		t.Helper()
		p.SetSeed(randomTickSectionSeed)
		visits = 0
		p.RandomTick(1, []ChunkPos{pos}, 1, 1)
		if visits != wantVisits {
			t.Errorf("landed visits = %d, want %d", visits, wantVisits)
		}
		dice.SetSeed(randomTickSectionSeed)
		dice.rng.Intn(precipitationDie)
		for i := range wantVisits {
			dice.blockRandomPos(0, baseY+int32(i)*sectionSize, 0)
		}
		if got, want := p.rng.Int63(), dice.rng.Int63(); got != want {
			t.Errorf("next RNG draw = %d, want %d", got, want)
		}
	}
	w.SwapBlock(x, y, z, vine)
	check(1)
	w.SwapBlock(x, y, z, stone)
	check(0)
	w.SetBlocks([]BlockChange{{X: x, Y: y, Z: z, State: vine}})
	check(1)
	w.SetBlocks([]BlockChange{{X: x, Y: y, Z: z, State: stone}})
	check(0)
	w.mu.Lock()
	c.Fill(baseY, baseY+2*sectionSize, vine)
	w.mu.Unlock()
	check(2)
	w.mu.Lock()
	c.Fill(baseY, baseY+2*sectionSize, stone)
	w.mu.Unlock()
	check(0)
}

func TestRandomTickSectionsAreReadyAfterGenerationAndReload(t *testing.T) {
	t.Parallel()
	const baseY = 96
	vine := registry.BlockVine.DefaultState()
	w := newTestWorld(t, newFlatGenerator("minecraft:plains", []flatLayer{
		{state: stoneState, height: baseY - worldMinY},
		{state: vine, height: sectionSize},
	}))
	t.Cleanup(func() { w.Close() })
	pos := ChunkPos{}
	w.Acquire(pos)
	p, dice := randomTickSectionTest(t, w)
	visits := 0
	p.SetVineSpreadRule(func() bool { visits++; return false })
	p.RandomTick(1, []ChunkPos{pos}, 1, 1)
	if visits != 1 {
		t.Fatalf("generated chunk had %d landed visits, want 1", visits)
	}
	// Make the saved section nonuniform without changing the sampled block.
	x, y, z := dice.blockRandomPos(0, baseY, 0)
	w.SwapBlock(x^1, y, z, stoneState)
	w.Release(pos)
	w.FlushSaves()
	if w.ChunkLoaded(pos) || w.AcquireSaved(pos) == nil {
		t.Fatal("chunk did not unload and reload from disk")
	}
	visits = 0
	p.SetSeed(randomTickSectionSeed)
	p.RandomTick(2, []ChunkPos{pos}, 1, 1)
	if visits != 1 {
		t.Errorf("reloaded chunk had %d landed visits, want 1", visits)
	}
}

func TestRandomTickKeepsSectionSnapshotAcrossAVisit(t *testing.T) {
	t.Parallel()
	w := newTestWorld(t, NewFlatGenerator())
	t.Cleanup(func() { w.Close() })
	pos := ChunkPos{}
	w.Acquire(pos)
	p, dice := randomTickSectionTest(t, w)
	vine := registry.BlockVine.DefaultState()
	leaf := leafState(t, map[string]string{"persistent": "false", "distance": "7"})
	x, y, z := dice.blockRandomPos(0, 96, 0)
	w.SwapBlock(x, y, z, vine)
	rx, ry, rz := dice.blockRandomPos(0, 112, 0)
	w.SwapBlock(rx, ry, rz, leaf)
	lx, ly, lz := dice.blockRandomPos(0, 144, 0)
	w.SwapBlock(lx, ly, lz, leaf)
	// The callback clears a selected section and activates a skipped one.
	// The former still consumes its die and the latter waits for the next pass.
	p.SetVineSpreadRule(func() bool {
		w.SwapBlock(rx, ry, rz, airState)
		w.SwapBlock(rx, ry+sectionSize, rz, leaf)
		return false
	})
	_, decays := p.RandomTick(1, []ChunkPos{pos}, 1, 1)
	if want := []Decay{{X: lx, Y: ly, Z: lz, State: leaf}}; !slices.Equal(decays, want) {
		t.Errorf("decays = %v, want %v", decays, want)
	}
	if got, want := p.rng.Int63(), dice.rng.Int63(); got != want {
		t.Errorf("next RNG draw = %d, want %d", got, want)
	}
}

const randomTickSectionSeed = 6532

func randomTickSectionTest(t *testing.T, w *World) (physics, dice *Physics) {
	t.Helper()
	physics, dice = NewPhysics(w), NewPhysics(w)
	physics.SetSeed(randomTickSectionSeed)
	dice.SetSeed(randomTickSectionSeed)
	if dice.rng.Intn(precipitationDie) == 0 {
		t.Fatal("seed must skip precipitation at speed one")
	}
	return physics, dice
}
