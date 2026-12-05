package server

import (
	"slices"

	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
	"github.com/google/uuid"
)

type hangingRemover struct {
	entity plugin.Entity
	cause  plugin.HangingBreakCause
}

func removedByEntity(id uuid.UUID) hangingRemover {
	if id == uuid.Nil {
		return hangingRemover{cause: plugin.HangingBreakEntity}
	}
	return hangingRemover{entity: pluginEntity{id: id}, cause: plugin.HangingBreakEntity}
}

func removedByBlast(b blast) hangingRemover {
	r := hangingRemover{cause: plugin.HangingBreakExplosion}
	if b.causeUUID != uuid.Nil && (b.causeID == 0 || b.causeID != b.directID) {
		r.entity = pluginEntity{id: b.causeUUID}
	} else if b.directUUID != uuid.Nil {
		r.entity = (&removedBody{id: b.directUUID, typ: blastEntityType(b)}).handle()
	}
	return r
}

func (s *Server) askHangingBreak(id uuid.UUID, by hangingRemover) bool {
	if s.plugins == nil || !s.plugins.Has(pluginruntime.HangingBreak) {
		return true
	}
	e := &plugin.HangingBreakEvent{Entity: pluginHangingHandle(id), Remover: by.entity, Cause: by.cause}
	s.firePluginEvent(e)
	return !e.Cancelled()
}

func (s *Server) hangingBreakListened() bool {
	return s.plugins != nil && s.plugins.Has(pluginruntime.HangingBreak)
}

type hangingCheck struct {
	checkInterval int
	neighboursGen uint64
}

type hangingKind[B comparable, S any] struct {
	k        *trackedKind[B, S]
	check    func(B) *hangingCheck
	box      func(B) (w *world.World, minX, minZ, maxX, maxZ float64)
	survives func(b B, paintings []*paintingEntity, frames []*frameEntity) bool
	tail     func(s *Server, b B) func()
}

var (
	paintingHanging = hangingKind[*paintingEntity, struct{}]{
		k:     &paintingTracker,
		check: func(p *paintingEntity) *hangingCheck { return &p.hangingCheck },
		box: func(p *paintingEntity) (*world.World, float64, float64, float64, float64) {
			return p.w, p.minX, p.minZ, p.maxX, p.maxZ
		},
		survives: func(p *paintingEntity, paintings []*paintingEntity, frames []*frameEntity) bool {
			paintings = slices.DeleteFunc(paintings, func(o *paintingEntity) bool { return o == p })
			return paintingSurvives(p.w, p.x, p.y, p.z, p.dir, p.width, p.height, paintings, frames)
		},
		tail: func(s *Server, p *paintingEntity) func() {
			tell := paintingTellOf(p)
			return func() { s.breakPaintingTail(tell, false) }
		},
	}
	frameHanging = hangingKind[*frameEntity, struct{}]{
		k:     &frameTracker,
		check: func(f *frameEntity) *hangingCheck { return &f.hangingCheck },
		box: func(f *frameEntity) (*world.World, float64, float64, float64, float64) {
			return f.w, f.minX, f.minZ, f.maxX, f.maxZ
		},
		survives: func(f *frameEntity, paintings []*paintingEntity, frames []*frameEntity) bool {
			frames = slices.DeleteFunc(frames, func(o *frameEntity) bool { return o == f })
			return frameSurvives(f.w, f.x, f.y, f.z, f.dir, f.fixed, paintings, frames)
		},
		tail: func(s *Server, f *frameEntity) func() {
			tell := frameTellOf(f)
			return func() { s.breakFrameTail(tell, false) }
		},
	}
)

func pollHanging[B comparable, S any](s *Server, h *hangingKind[B, S]) {
	s.lockTick(&s.paintingsMu)
	s.lockTick(&s.framesMu)
	var doomed []B
	var tails []func()
	for _, b := range *h.k.list(s) {
		c := h.check(b)
		c.checkInterval++
		if c.checkInterval <= 100 {
			continue
		}
		c.checkInterval = 0
		var paintings []*paintingEntity
		var frames []*frameEntity
		gen := hangingGen.Load()
		if c.neighboursGen != gen {
			w, minX, minZ, maxX, maxZ := h.box(b)
			paintings, frames = s.hangingNear(w, minX, minZ, maxX, maxZ)
		}
		if h.survives(b, paintings, frames) {
			c.neighboursGen = gen
		} else {
			doomed = append(doomed, b)
			tails = append(tails, h.tail(s, b))
		}
	}
	s.unlockTick(&s.framesMu)
	s.unlockTick(&s.paintingsMu)
	for i, b := range doomed {
		h.k.lock(s).Lock()
		if removeHangingAsked(s, h.k, b, hangingRemover{}) {
			tails[i]()
		}
	}
}

// Hold the kind's lock; it is released on return.
func removeHangingAsked[B comparable, S any](s *Server, k *trackedKind[B, S], b B, by hangingRemover) bool {
	mu := k.lock(s)
	if !s.hangingBreakListened() {
		listed := k.byIDLocked(s, k.world(b), k.id(b)) == b
		if listed {
			k.removeLocked(s, b)
		}
		mu.Unlock()
		return listed
	}
	mu.Unlock()
	allowed := s.askHangingBreak(k.uuid(b), by)
	mu.Lock()
	defer mu.Unlock()
	if !allowed || k.byIDLocked(s, k.world(b), k.id(b)) != b {
		return false
	}
	k.removeLocked(s, b)
	return true
}
