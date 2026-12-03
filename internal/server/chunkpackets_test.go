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
		for _, pos := range want {
			mark, ok := c.pendingPackets[pos]
			if !ok {
				t.Fatalf("%s: pendingPackets missing %v", step, pos)
			}
			if mark != c.pendingPacketsMark {
				t.Fatalf("%s: pendingPackets[%v] mark = %v, want %v", step, pos, mark, c.pendingPacketsMark)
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

	// Releasing a duplicate key once drops its single hold; repeating is a no-op.
	c.releasePendingPacket(dup)
	assertPending("release dup", retained, departed, genInView)
	c.releasePendingPacket(dup)
	c.releasePendingPacket(genOutView)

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

	// Releasing while mark=false verifies comma-ok membership checks.
	c.releasePendingPacket(added)
	assertPending("release added while mark=false", retained, genInView)

	// Sync 3 (mark=true): retained survives a second mark flip, genInView departs.
	c.pendingSend = []world.ChunkPos{retained}
	c.pendingGeneration = nil
	c.generating = nil
	c.syncPendingPackets()
	if !c.pendingPacketsMark {
		t.Fatal("sync 3: expected mark to flip to true")
	}
	assertPending("sync 3", retained)

	// Bulk release clears all remaining holds and discards the map allocation.
	c.releasePendingPackets()
	if c.pendingPackets != nil {
		t.Fatalf("after bulk release: pendingPackets = %v, want nil", c.pendingPackets)
	}

	// Syncing after bulk release reallocates and balances cleanly.
	c.pendingSend = []world.ChunkPos{added}
	c.syncPendingPackets()
	assertPending("sync after bulk release", added)
	c.releasePendingPackets()
	if c.pendingPackets != nil {
		t.Fatalf("after second bulk release: pendingPackets = %v, want nil", c.pendingPackets)
	}
}
