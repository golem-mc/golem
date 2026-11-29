package world

import "testing"

// TestParkedTicksWaitForFilterChange checks that parked visits are re-tested
// only when SetTickFilter reports a change, and run once the filter accepts.
func TestParkedTicksWaitForFilterChange(t *testing.T) {
	w := newTestWorld(t, NewFlatGenerator())
	t.Cleanup(func() { w.Close() })
	cp := ChunkPos{X: 0, Z: 0}
	w.Acquire(cp)
	w.FlushLighting()
	p := NewPhysics(w)
	calls := 0
	p.SetTickFilter(func(c ChunkPos) bool { calls++; return c != cp }, true)
	p.mu.Lock()
	p.schedule(3, GroundLevel-2, 3, 1)
	p.mu.Unlock()
	var now int64 = 1
	p.Tick(now)
	if len(p.parked[cp]) == 0 {
		t.Fatal("visit in the refused chunk was not parked")
	}
	// Same refusing filter, unchanged: parked visits are not re-tested.
	refuse := func(c ChunkPos) bool { calls++; return c != cp }
	for range 3 {
		now++
		p.SetTickFilter(refuse, false)
		before := calls
		p.Tick(now)
		if calls != before {
			t.Fatalf("filter called %d times on an unchanged tick", calls-before)
		}
		if len(p.parked[cp]) == 0 {
			t.Fatal("parked visit left while the filter was unchanged")
		}
	}
	now++
	p.SetTickFilter(func(ChunkPos) bool { return true }, true)
	p.Tick(now)
	if len(p.parked) != 0 {
		t.Fatalf("visit still parked after the filter accepted: %v", p.parked)
	}
}
