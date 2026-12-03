package server

import (
	"slices"
	"testing"
)

func TestTrackingAreaScratchReuse(t *testing.T) {
	_, clients := trackingAreaFixture(12, 0, true)
	view := func(cs []*client) []trackingWatcher {
		out := make([]trackingWatcher, len(cs))
		for i, c := range cs {
			p := c.player.Position()
			out[i] = trackingWatcher{c: c, x: p.X, z: p.Z, chunkRadius: 10}
		}
		return out
	}
	body := func(c *client, x, z float64, old ...*client) *trackedBody[struct{}, struct{}] {
		v := &trackedBody[struct{}, struct{}]{p: bodyPose{x: x, z: z}, t: &bodyTrack[struct{}]{}}
		for _, o := range old {
			v.t.tracked.set(o, &toldBody[struct{}]{})
		}
		return v
	}
	nearOwn := func(c *client) (float64, float64) { p := c.player.Position(); return p.X, p.Z }

	// Full population: only the body's own region, in snapshot order.
	x, z := nearOwn(clients[3])
	n := nearbyTracking(view(clients))
	got := slices.Clone(body(clients[3], x, z).watchers(n))
	if !slices.Equal(got, []int{3}) {
		t.Fatalf("full: got %v", got)
	}
	// A previous watcher outside the region still gets its departure.
	got = slices.Clone(body(clients[3], x, z, clients[9]).watchers(n))
	if !slices.Equal(got, []int{3, 9}) {
		t.Fatalf("departure: got %v", got)
	}
	area := n.area

	// The same area, reused for a smaller population in a new order.
	rev := slices.Clone(clients[:10])
	slices.Reverse(rev)
	n = nearbyTracking(view(rev))
	n.area = area
	n.update()
	got = slices.Clone(body(clients[3], x, z, clients[9]).watchers(n))
	// rev index of clients[3] is 6, of clients[9] is 0.
	if !slices.Equal(got, []int{0, 6}) {
		t.Fatalf("shrunk: got %v", got)
	}
	// Absent slots are excluded.
	got = slices.Clone(body(clients[3], x, z, clients[11]).watchers(n))
	if !slices.Equal(got, []int{6}) {
		t.Fatalf("absent: got %v", got)
	}
	// A dropped player whose slot is below surviving slots is excluded.
	lower := slices.DeleteFunc(slices.Clone(clients[:10]), func(c *client) bool { return c == clients[2] })
	n.n, n.view = len(lower), func(i int) trackingWatcher { return view(lower)[i] }
	n.update()
	got = slices.Clone(body(clients[3], x, z, clients[2]).watchers(n))
	if !slices.Equal(got, []int{2}) {
		t.Fatalf("dropped lower slot: got %v", got)
	}
	n.release()

	// A slot reused with a new generation is not the old watcher.
	old := clients[9]
	fresh := *old
	srv := old.srv
	srv.assignPlayerSlot(&fresh) // takes a new slot
	fresh.slot, fresh.slotGeneration = old.slot, old.slotGeneration+100
	cs := slices.Clone(clients[:10])
	cs[9] = &fresh
	n = nearbyTracking(view(cs))
	got = slices.Clone(body(clients[3], x, z, old).watchers(n))
	if !slices.Equal(got, []int{3}) {
		t.Fatalf("stale generation: got %v", got)
	}
	n.release()

	// Short lists are the identity prefix.
	n = nearbyTracking(view(clients[:5]))
	if got := body(clients[0], 0, 0).watchers(n); !slices.Equal(got, []int{0, 1, 2, 3, 4}) {
		t.Fatalf("short: got %v", got)
	}
}
