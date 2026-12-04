package server

import (
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/server/world"
)

// viewerKey is a block container position; the same coordinates in another
// world are another container.
type viewerKey struct {
	w       *world.World
	x, y, z int32
}

type vehicleViewerKey struct {
	cart *minecartEntity
	boat *boatEntity
}

// containerViewer is a client and the window it had open when booked.
type containerViewer struct {
	c      *client
	window *openWindow
}

// containerViewerIndex maps block positions and vehicles to the windows showing
// them, both halves of a double chest included. Its lock is a leaf, taken under
// a client's container lock; readers copy out and recheck the window.
type containerViewerIndex struct {
	mu        sync.Mutex
	byAt      map[viewerKey][]containerViewer
	byVehicle map[vehicleViewerKey][]containerViewer
}

// move books c's window change from old to now; either may be nil.
func (i *containerViewerIndex) move(c *client, old, now *openWindow) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if old != nil {
		if k := (vehicleViewerKey{old.cart, old.boat}); k != (vehicleViewerKey{}) {
			removeViewer(i.byVehicle, k, c)
		} else if old.shows() {
			for _, h := range old.halves() {
				removeViewer(i.byAt, viewerKey{old.w, h[0], h[1], h[2]}, c)
			}
		}
	}
	if now == nil {
		return
	}
	if k := (vehicleViewerKey{now.cart, now.boat}); k != (vehicleViewerKey{}) {
		if i.byVehicle == nil {
			i.byVehicle = map[vehicleViewerKey][]containerViewer{}
		}
		i.byVehicle[k] = append(i.byVehicle[k], containerViewer{c, now})
	} else if now.shows() {
		if i.byAt == nil {
			i.byAt = map[viewerKey][]containerViewer{}
		}
		for _, h := range now.halves() {
			k := viewerKey{now.w, h[0], h[1], h[2]}
			i.byAt[k] = append(i.byAt[k], containerViewer{c, now})
		}
	}
}

func removeViewer[K comparable](byKey map[K][]containerViewer, k K, c *client) {
	list := byKey[k]
	for n, v := range list {
		if v.c == c {
			list = slices.Delete(list, n, n+1)
			break
		}
	}
	if len(list) == 0 {
		delete(byKey, k)
	} else {
		byKey[k] = list
	}
}

// at appends the windows showing the container at the position to dst.
func (i *containerViewerIndex) at(dst []containerViewer, w *world.World, x, y, z int32) []containerViewer {
	i.mu.Lock()
	defer i.mu.Unlock()
	return append(dst, i.byAt[viewerKey{w, x, y, z}]...)
}

func (i *containerViewerIndex) vehicle(dst []containerViewer, k vehicleViewerKey) []containerViewer {
	i.mu.Lock()
	defer i.mu.Unlock()
	return append(dst, i.byVehicle[k]...)
}

// validContainerViewers compacts a copied list after rechecking registration
// and window identity. The index lock must be released before taking s.mu.
func (s *Server) validContainerViewers(candidates []containerViewer, except *client) []containerViewer {
	if len(candidates) == 0 {
		return candidates
	}
	recipients := candidates[:0]
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, v := range candidates {
		if v.c != except && s.clients[v.c.player.UUID] == v.c && v.c.openContainerWindow() == v.window {
			recipients = append(recipients, v)
		}
	}
	return recipients
}
