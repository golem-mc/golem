package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

type projectileTargetSnapshots struct {
	paintings   paintingSnapshot
	frames      map[*world.World][]entitySliver
	projectiles map[*world.World][]entity.ArrowTarget
	crystals    map[*world.World][]entity.ArrowTarget
	cushions    map[*world.World][]entity.ArrowTarget
	blocklike   map[*world.World][]entity.ArrowTarget
	mannequins  mannequinTargetSnapshot
	stands      map[*world.World][]entity.ArrowTarget
	knots       map[*world.World][]entitySliver
}

func (s *Server) readProjectileTargetSnapshots(reach *thrownReach) projectileTargetSnapshots {
	in := projectileTargetSnapshots{
		crystals:   s.endCrystalSnapshots(reach),
		cushions:   s.cushionSnapshots(reach),
		blocklike:  s.blocklikeSnapshots(reach),
		stands:     s.armorStandSnapshots(reach),
		mannequins: s.mannequinTargets(reach),
	}
	s.lockTick(&s.paintingsMu)
	in.paintings = s.snapshotPaintingsLocked(reach)
	s.unlockTick(&s.paintingsMu)
	s.lockTick(&s.framesMu)
	in.frames = s.snapshotFramesLocked(reach)
	s.unlockTick(&s.framesMu)
	s.lockTick(&s.knotsMu)
	in.knots = make(map[*world.World][]entitySliver)
	for k := range reachedBodies(reach, s.knots, &s.knotChunks, func(e *knotEntity) *world.World { return e.w }) {
		in.knots[k.w] = append(in.knots[k.w], knotSliverOf(k))
	}
	sortSlivers(reach, in.knots)
	s.unlockTick(&s.knotsMu)
	s.lockTick(&s.arrowsMu)
	in.projectiles = s.snapshotProjectileTargetsLocked(reach)
	s.unlockTick(&s.arrowsMu)
	return in
}

func (in *projectileTargetSnapshots) appendHangings(dst []entity.ArrowTarget, w *world.World) []entity.ArrowTarget {
	for _, p := range in.paintings.byWorld[w] {
		dst = append(dst, entity.ArrowTarget{EntityID: p.id, Type: protocol.EntityTypePainting,
			MinX: p.minX, MinY: p.minY, MinZ: p.minZ, MaxX: p.maxX, MaxY: p.maxY, MaxZ: p.maxZ})
	}
	for _, f := range in.frames[w] {
		dst = append(dst, entity.ArrowTarget{EntityID: f.id, Type: f.typ,
			MinX: f.minX, MinY: f.minY, MinZ: f.minZ, MaxX: f.maxX, MaxY: f.maxY, MaxZ: f.maxZ})
	}
	return dst
}

func (s *Server) blocklikeSnapshots(reach *thrownReach) map[*world.World][]entity.ArrowTarget {
	var byWorld map[*world.World][]entity.ArrowTarget
	collect := func(w *world.World, t entity.ArrowTarget) {
		if byWorld == nil {
			byWorld = make(map[*world.World][]entity.ArrowTarget)
		}
		byWorld[w] = append(byWorld[w], t)
	}
	snapshotKind(s, reach, &tntTracker, tntArrowTarget, collect)
	snapshotKind(s, reach, &fallingTracker, fallingArrowTarget, collect)
	for _, ts := range byWorld {
		sortReached(reach, ts)
	}
	return byWorld
}

func snapshotKind[B, S any](s *Server, reach *thrownReach, k *trackedKind[B, S], target func(B) entity.ArrowTarget, add func(*world.World, entity.ArrowTarget)) {
	mu := k.lock(s)
	mu.Lock()
	defer mu.Unlock()
	for b := range reachedBodies(reach, *k.list(s), k.chunks(s), k.world) {
		if !k.dead(b) {
			add(k.world(b), target(b))
		}
	}
}
