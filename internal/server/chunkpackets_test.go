package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
)

func TestSyncPendingPacketsLifecycle(t *testing.T) {
	w, err := world.NewWorld(t.TempDir(), world.NewFlatGenerator())
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	c := &client{loadedWorld: w, radius: 2}
	retained := world.ChunkPos{X: 0, Z: 0}
	dup := world.ChunkPos{X: 1, Z: 0}
	departed := world.ChunkPos{X: 0, Z: 1}
	genInView := world.ChunkPos{X: -1, Z: 0}
	genOutView := world.ChunkPos{X: 10, Z: 10}
	added := world.ChunkPos{X: 0, Z: -1}

	assertPending := func(step string, want ...world.ChunkPos) {
		t.Helper()
		if len(c.pendingPackets) != len(want) {
			t.Fatalf("%s: pendingPackets len = %d, want %d (%v)", step, len(c.pendingPackets), len(want), c.pendingPackets)
		}
		if got := w.RetainedChunkPackets(); got != len(want) {
			t.Fatalf("%s: world retained chunk packets = %d, want %d", step, got, len(want))
		}
		for _, pos := range want {
			mark, ok := c.pendingPackets[pos]
			if !ok {
				t.Fatalf("%s: pendingPackets missing %v", step, pos)
			}
			if mark != c.pendingPacketsMark {
				t.Fatalf("%s: pendingPackets[%v] mark = %v, want %v", step, pos, mark, c.pendingPacketsMark)
			}
			if got := w.ChunkPacketHolds(pos); got != 1 {
				t.Fatalf("%s: world hold count for %v = %d, want 1", step, pos, got)
			}
		}
	}

	assertZeroHolds := func(step string, positions ...world.ChunkPos) {
		t.Helper()
		for _, pos := range positions {
			if got := w.ChunkPacketHolds(pos); got != 0 {
				t.Fatalf("%s: world hold count for %v = %d, want 0", step, pos, got)
			}
		}
	}

	// Sync 1 (mark=true): duplicate queue membership and an out-of-view generating key.
	c.pendingSend = []world.ChunkPos{retained, dup, dup, departed}
	c.pendingGeneration = []world.ChunkPos{dup}
	c.generating = map[world.ChunkPos]*world.ChunkRequest{
		genInView:  nil,
		genOutView: nil,
	}
	c.syncPendingPackets()
	if !c.pendingPacketsMark {
		t.Fatal("sync 1: expected mark to flip to true")
	}
	assertPending("sync 1", retained, dup, departed, genInView)
	assertZeroHolds("sync 1", genOutView, added)

	// Releasing a duplicate key once drops its single hold; repeating is a no-op.
	c.releasePendingPacket(dup)
	assertPending("release dup", retained, departed, genInView)
	assertZeroHolds("release dup", dup)
	c.releasePendingPacket(dup)
	c.releasePendingPacket(genOutView)
	assertPending("repeat release dup", retained, departed, genInView)

	// Sync 2 (mark=false): departed drops out, added joins, retained survives mark=false.
	c.pendingSend = []world.ChunkPos{retained}
	c.pendingGeneration = []world.ChunkPos{added}
	c.generating = map[world.ChunkPos]*world.ChunkRequest{
		genInView:  nil,
		genOutView: nil,
	}
	c.syncPendingPackets()
	if c.pendingPacketsMark {
		t.Fatal("sync 2: expected mark to flip to false")
	}
	assertPending("sync 2", retained, added, genInView)
	assertZeroHolds("sync 2", departed, dup, genOutView)

	// Releasing while mark=false verifies comma-ok membership checks.
	c.releasePendingPacket(added)
	assertPending("release added while mark=false", retained, genInView)
	assertZeroHolds("release added while mark=false", added)

	// Sync 3 (mark=true): retained survives a second mark flip, genInView departs.
	c.pendingSend = []world.ChunkPos{retained}
	c.pendingGeneration = nil
	c.generating = nil
	c.syncPendingPackets()
	if !c.pendingPacketsMark {
		t.Fatal("sync 3: expected mark to flip to true")
	}
	assertPending("sync 3", retained)
	assertZeroHolds("sync 3", genInView, departed, dup, added)

	// Bulk release clears all remaining holds and discards the map allocation.
	c.releasePendingPackets()
	if c.pendingPackets != nil {
		t.Fatalf("after bulk release: pendingPackets = %v, want nil", c.pendingPackets)
	}
	if got := w.RetainedChunkPackets(); got != 0 {
		t.Fatalf("after bulk release: world retained chunk packets = %d, want 0", got)
	}
	assertZeroHolds("after bulk release", retained)

	// Syncing after bulk release reallocates and balances cleanly.
	c.pendingSend = []world.ChunkPos{added}
	c.syncPendingPackets()
	assertPending("sync after bulk release", added)
	c.releasePendingPackets()
	if c.pendingPackets != nil {
		t.Fatalf("after second bulk release: pendingPackets = %v, want nil", c.pendingPackets)
	}
	if got := w.RetainedChunkPackets(); got != 0 {
		t.Fatalf("after second bulk release: world retained chunk packets = %d, want 0", got)
	}
}

func TestSyncPendingPacketsReclaimsAfterDrain(t *testing.T) {
	w, err := world.NewWorld(t.TempDir(), world.NewFlatGenerator())
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	const radius int32 = 32
	var fullView []world.ChunkPos
	for x := -radius - 2; x <= radius+2; x++ {
		for z := -radius - 2; z <= radius+2; z++ {
			pos := world.ChunkPos{X: x, Z: z}
			if world.InSendView(pos, world.ChunkPos{}, radius) {
				fullView = append(fullView, pos)
			}
		}
	}

	c := &client{loadedWorld: w, radius: radius}
	defer c.releasePendingPackets()

	// Fill a full radius-32 view, then drain every hold via sends.
	c.pendingGeneration = fullView
	c.syncPendingPackets()
	if got := w.RetainedChunkPackets(); got != len(fullView) {
		t.Fatalf("full view retained = %d, want %d", got, len(fullView))
	}
	if c.pendingPacketsPeak != len(fullView) {
		t.Fatalf("full view peak = %d, want %d", c.pendingPacketsPeak, len(fullView))
	}
	for _, pos := range fullView {
		c.releasePendingPacket(pos)
	}
	if got := w.RetainedChunkPackets(); got != 0 {
		t.Fatalf("after drain retained = %d, want 0", got)
	}

	// Next settled move inserts a narrow strip and reclaims the oversized map.
	strip := fullView[:67]
	c.pendingGeneration = nil
	c.pendingSend = strip
	c.syncPendingPackets()
	if c.pendingPacketsPeak != len(strip) {
		t.Fatalf("after settled move peak = %d, want %d", c.pendingPacketsPeak, len(strip))
	}
	if got := w.RetainedChunkPackets(); got != len(strip) {
		t.Fatalf("after settled move retained = %d, want %d", got, len(strip))
	}
	for _, pos := range strip {
		if got := w.ChunkPacketHolds(pos); got != 1 {
			t.Fatalf("strip hold count for %v = %d, want 1", pos, got)
		}
	}

	// Refill and shrink in a single sweep (hadHolds == true) down to a small strip.
	c.pendingSend = nil
	c.pendingGeneration = fullView
	c.syncPendingPackets()
	if got := w.RetainedChunkPackets(); got != len(fullView) {
		t.Fatalf("refill retained = %d, want %d", got, len(fullView))
	}
	small := fullView[:20]
	c.pendingGeneration = small
	c.syncPendingPackets()
	if c.pendingPacketsPeak != len(small) {
		t.Fatalf("after sweep shrink peak = %d, want %d", c.pendingPacketsPeak, len(small))
	}
	if got := w.RetainedChunkPackets(); got != len(small) {
		t.Fatalf("after sweep shrink retained = %d, want %d", got, len(small))
	}
	for _, pos := range small {
		if got := w.ChunkPacketHolds(pos); got != 1 {
			t.Fatalf("surviving hold count for %v = %d, want 1", pos, got)
		}
	}
	if got := w.ChunkPacketHolds(fullView[len(small)]); got != 0 {
		t.Fatalf("departed hold count = %d, want 0", got)
	}

	// Refill and sweep down to empty: map and peak are reclaimed.
	c.pendingGeneration = fullView
	c.syncPendingPackets()
	c.pendingGeneration = nil
	c.syncPendingPackets()
	if c.pendingPackets != nil || c.pendingPacketsPeak != 0 {
		t.Fatalf("after empty sweep: map=%v peak=%d, want nil and 0", c.pendingPackets, c.pendingPacketsPeak)
	}
	if got := w.RetainedChunkPackets(); got != 0 {
		t.Fatalf("after empty sweep retained = %d, want 0", got)
	}
}
