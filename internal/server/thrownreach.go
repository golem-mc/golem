package server

import (
	"iter"
	"slices"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

// maxReachChunks is the most chunk columns a world's flights may reach before
// the whole lists are read instead, as smallChunkArea's cap for one box.
const maxReachChunks = 256

// thrownReach is the chunk columns each world's thrown bodies can touch this
// tick. whole is set when a box has no chunk area or a world's set is too
// large: every body then counts.
type thrownReach struct {
	whole  bool
	chunks map[*world.World][]world.ChunkPos
}

// thrownReachBox is the box a body's flight may meet this tick: its move box
// grown by what steers or splashes beyond it. vanilla: ThrownPotion.onHit
// inflate(4.0, 2.0, 4.0)
func thrownReachBox(t *entity.Thrown) [6]float64 {
	box := t.MoveBox()
	// A bullet's steering moves it beyond the box.
	grow := 0.0
	if t.Kind == entity.ThrownShulkerBullet {
		grow = 1
	} else if t.Kind.IsPotion() || t.Kind == entity.ThrownDragonFireball {
		grow = 5
	}
	box[0], box[1], box[2], box[3], box[4], box[5] = box[0]-grow, box[1]-grow, box[2]-grow, box[3]+grow, box[4]+grow, box[5]+grow
	return box
}

// reachBuilder collects the boxes a tick's flights can meet into a thrownReach.
type reachBuilder struct {
	whole bool
	sets  map[*world.World]map[world.ChunkPos]struct{}
}

// add files the chunk columns box touches in w. A box with no chunk area, or
// a set past maxReachChunks, makes the reach whole.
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

// thrownReachLocked reads what the live bodies can reach. The arrow lock is held.
func (s *Server) thrownReachLocked() *thrownReach {
	var b reachBuilder
	for _, it := range s.thrown {
		if !it.throwable.Dead {
			box := thrownReachBox(it.throwable)
			b.add(it.w, &box)
		}
	}
	return b.reach()
}

func (r *thrownReach) all() bool { return r == nil || r.whole }

// reachedBodies yields the bodies a flight can reach: every one of all when r
// is nil or whole, else those the chunk index files in a reachable chunk of
// the world worldOf names. The bodies' lock is held; the order is the
// index's, so a caller sorts what it keeps.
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

// sortReached puts targets kept through the index back in ID order, the list
// order the nearest-hit tie-break reads.
func sortReached(r *thrownReach, targets []entity.ArrowTarget) {
	if !r.all() {
		slices.SortFunc(targets, func(a, b entity.ArrowTarget) int { return int(a.EntityID) - int(b.EntityID) })
	}
}

// meetsBox reports whether the target's box overlaps box.
func meetsBox(t *entity.ArrowTarget, box *[6]float64) bool {
	return !(t.MaxX < box[0] || t.MinX > box[3] || t.MaxY < box[1] || t.MinY > box[4] || t.MaxZ < box[2] || t.MinZ > box[5])
}

// sortSlivers is sortReached for slivers.
func sortSlivers(r *thrownReach, byWorld map[*world.World][]entitySliver) {
	if r.all() {
		return
	}
	for _, ss := range byWorld {
		slices.SortFunc(ss, func(a, b entitySliver) int { return int(a.id) - int(b.id) })
	}
}
