package server

import (
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/server/world"
)

type viewerKey struct {
	w       *world.World
	x, y, z int32
}

type vehicleViewerKey struct {
	cart *minecartEntity
	boat *boatEntity
}

type containerViewer struct {
	c      *client
	window *openWindow
}

// The viewer index lock is a leaf under the client container lock.
type containerViewerIndex struct {
	mu        sync.Mutex
	byAt      map[viewerKey][]containerViewer
	byVehicle map[vehicleViewerKey][]containerViewer
}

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

// Release the viewer index lock before taking s.mu.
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
