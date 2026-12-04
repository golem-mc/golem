package server

import (
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/google/uuid"
)

type uuidScan struct {
	into  map[uuid.UUID]bool
	want  uuid.UUID
	found bool
}

func (sc *uuidScan) stop(id uuid.UUID) bool {
	if sc.into != nil {
		sc.into[id] = true
		return false
	}
	sc.found = id == sc.want
	return sc.found
}

func restoreSaved[B, S any](s *Server, k *trackedKind[B, S], body B) {
	mu := k.lock(s)
	mu.Lock()
	k.appendLocked(s, body)
	k.file(s, body)
	mu.Unlock()
}

// keep runs under the kind's lock; the list header is replaced under it too.
func sweepSaved[E any](list []E, keep func(E) bool, drop func(E)) []E {
	alive := list[:0]
	for _, body := range list {
		if keep(body) {
			alive = append(alive, body)
		} else {
			drop(body)
		}
	}
	clear(list[len(alive):])
	return alive
}

// The caller holds the index's lock.
func anyInUnloaded[B any](ix *entity.ChunkIndex[B], worldOf func(B) *world.World) bool {
	var last *world.World
	var lastPos world.ChunkPos
	loaded := true
	return ix.AnyBody(func(pos world.ChunkPos, b B) bool {
		if w := worldOf(b); w != last || pos != lastPos {
			last, lastPos, loaded = w, pos, w.ChunkLoaded(pos)
		}
		return !loaded
	})
}

func sweepKind[B, S any](k *trackedKind[B, S]) func(*Server, func(*world.World) bool) {
	return func(s *Server, keep func(*world.World) bool) {
		m := k.lock(s)
		m.Lock()
		defer m.Unlock()
		l := k.list(s)
		*l = sweepSaved(*l, func(b B) bool { return keep(k.world(b)) }, k.unfile)
	}
}

var entitySweeps = []func(*Server, func(*world.World) bool){
	func(s *Server, keep func(*world.World) bool) {
		s.itemsMu.Lock()
		defer s.itemsMu.Unlock()
		s.setItemsLocked(sweepSaved(s.items, func(it *itemEntity) bool { return keep(it.w) }, itemTracker.unfile))
	},
	sweepKind(&arrowTracker),
	sweepKind(&thrownTracker),
	sweepKind(&cloudTracker),
	sweepKind(&fireworkTracker),
	sweepKind(&eyeTracker),
	sweepKind(&orbTracker),
	sweepKind(&tntTracker),
	sweepKind(&fallingTracker),
	sweepKind(&paintingTracker),
	sweepKind(&frameTracker),
	sweepKind(&boatTracker),
	sweepKind(&minecartTracker),
	sweepKind(&standTracker),
	sweepKind(&endCrystalTracker),
	sweepKind(&mannequinTracker),
	sweepKind(&fixtureTracker),
	sweepKind(&fangsTracker),
	sweepKind(&boltTracker),
	sweepKind(&bobberTracker),
	sweepKind(&knotTracker),
}
