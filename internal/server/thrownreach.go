package server

import (
	"iter"
	"slices"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

const maxReachChunks = 256

type thrownReach struct {
	whole  bool
	chunks map[*world.World][]world.ChunkPos
}

func thrownReachBox(t *entity.Thrown) [6]float64 {
	box := t.MoveBox()
	grow := 0.0
	if t.Kind == entity.ThrownShulkerBullet {
		grow = 1
	} else if t.Kind.IsPotion() || t.Kind == entity.ThrownDragonFireball {
		grow = 5
	}
	box[0], box[1], box[2], box[3], box[4], box[5] = box[0]-grow, box[1]-grow, box[2]-grow, box[3]+grow, box[4]+grow, box[5]+grow
	return box
}

type reachBuilder struct {
	whole bool
	sets  map[*world.World]map[world.ChunkPos]struct{}
}

func (b *reachBuilder) add(w *world.World, box *[6]float64) {
	if b.whole {
		return
	}
	area, ok := chunkAreaOf(box)
	if !ok || int64(area.maxX-area.minX+1)*int64(area.maxZ-area.minZ+1) > maxReachChunks {
		b.whole = true
		return
	}
	if b.sets == nil {
		b.sets = make(map[*world.World]map[world.ChunkPos]struct{})
	}
	set := b.sets[w]
	if set == nil {
		set = make(map[world.ChunkPos]struct{})
		b.sets[w] = set
	}
	area.each(func(pos world.ChunkPos) bool { set[pos] = struct{}{}; return true })
	if len(set) > maxReachChunks {
		b.whole = true
	}
}

func (b *reachBuilder) reach() *thrownReach {
	if b.whole {
		return &thrownReach{whole: true}
	}
	r := &thrownReach{chunks: make(map[*world.World][]world.ChunkPos, len(b.sets))}
	for w, set := range b.sets {
		cs := make([]world.ChunkPos, 0, len(set))
		for pos := range set {
			cs = append(cs, pos)
		}
		r.chunks[w] = cs
	}
	return r
}

func (it *thrownEntity) flies(gate entityGate) bool {
	return !it.throwable.Dead && gate.ticks(it.w, it.throwable.X, it.throwable.Z)
}

func (s *Server) thrownReachLocked(gate entityGate) *thrownReach {
	var b reachBuilder
	for _, it := range s.thrown {
		if it.flies(gate) {
			box := thrownReachBox(it.throwable)
			b.add(it.w, &box)
		}
	}
	return b.reach()
}

func (r *thrownReach) all() bool { return r == nil || r.whole }

func reachedBodies[E any](r *thrownReach, all []E, ix *entity.ChunkIndex[E], worldOf func(E) *world.World) iter.Seq[E] {
	return func(yield func(E) bool) {
		if r.all() {
			for _, e := range all {
				if !yield(e) {
					return
				}
			}
			return
		}
		for w, cs := range r.chunks {
			for _, pos := range cs {
				if !ix.Visit(pos, func(e E) bool { return worldOf(e) != w || yield(e) }) {
					return
				}
			}
		}
	}
}

// Restore ID order for the nearest-hit tie-break.
func sortReached(r *thrownReach, targets []entity.ArrowTarget) {
	if !r.all() {
		slices.SortFunc(targets, func(a, b entity.ArrowTarget) int { return int(a.EntityID) - int(b.EntityID) })
	}
}

func meetsBox(t *entity.ArrowTarget, box *[6]float64) bool {
	return !(t.MaxX < box[0] || t.MinX > box[3] || t.MaxY < box[1] || t.MinY > box[4] || t.MaxZ < box[2] || t.MinZ > box[5])
}

func sortSlivers(r *thrownReach, byWorld map[*world.World][]entitySliver) {
	if r.all() {
		return
	}
	for _, ss := range byWorld {
		slices.SortFunc(ss, func(a, b entitySliver) int { return int(a.id) - int(b.id) })
	}
}
