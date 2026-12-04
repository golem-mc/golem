package server

import (
	"cmp"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const spawnReachChunks = 8

func (s *Server) tickNaturalSpawning() {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()

	s.tickPhantomSpawners(clients)
	s.tickCatSpawner(clients)
	s.tickTraderSpawner(clients)
	s.tickPatrolSpawner(clients)
	s.tickVillageSiege(clients)

	var gate *entityGate
	for _, dim := range s.allDims() {
		players := spawnPlayersOf(clients, dim.w)
		if len(players) == 0 {
			continue
		}
		w := dim.w
		if w.IsDebug() {
			continue
		}

		spawning := dim.spawningPositions[:0]
		for _, pos := range dim.sortedLoadedPositions() {
			if chunkIsSpawning(players, pos) {
				spawning = append(spawning, pos)
			}
		}
		dim.spawningPositions = spawning
		w.InhabitTime(spawning)
		if s.spawnDisabled.Load() || !w.BoolRule(world.RuleSpawnMobs) {
			continue
		}
		monsters := w.SpawnEnemies()

		if gate == nil {
			g := s.newEntityGateOf(clients)
			gate = &g
		}
		centres, reach := gate.centres[w], gate.reach
		ticking := func(pos entity.ChunkPos) bool {
			return entityTicksIn(w, centres, reach, world.ChunkPos(pos))
		}
		chunks := dim.spawnablePositions[:0]
		for _, pos := range spawning {
			if w.ChunkLightReady(pos) && entity.ChunkInBorder(w, entity.ChunkPos(pos)) && ticking(entity.ChunkPos(pos)) {
				chunks = append(chunks, entity.ChunkPos(pos))
			}
		}
		dim.spawnablePositions = chunks
		if len(chunks) == 0 {
			continue
		}

		worldAge, _ := w.Time()

		spawn := func(r entity.SpawnRequest) { s.spawnMobInDim(dim, r.Type, r.X, r.Y, r.Z, 0, r.Group) }
		spawnable := spawnableChunkCount(players)
		dim.spawnBodies.Reset(func(dst []entity.SpawnBody) []entity.SpawnBody {
			return s.appendSpawnBodies(dst, dim, players, entity.AABB{}, false)
		})
		counts, potential := s.spawnCountsAll(dim, players)
		var passes []entity.SpawnPass
		for _, c := range [...]registry.MobCategory{
			registry.MobCategoryMonster, registry.MobCategoryCreature, registry.MobCategoryAmbient,
			registry.MobCategoryAxolotls, registry.MobCategoryUndergroundWaterCreature,
			registry.MobCategoryWaterCreature, registry.MobCategoryWaterAmbient,
		} {
			if c == registry.MobCategoryMonster && !monsters {
				continue
			}
			if dim.spawnTuning.Runs(c, worldAge, c == registry.MobCategoryCreature) {
				passes = append(passes, entity.NewSpawnPass(c, counts[c], dim.spawnTuning.Limit(c)))
			}
		}
		entity.SpawnNaturally(w, s.spawnRng, chunks, players, &dim.spawnBodies, potential, passes, spawnable, ticking, spawn)
	}
}

func spawnPlayersOf(clients []*client, w *world.World) []entity.SpawnPlayer {
	var players []entity.SpawnPlayer
	for _, c := range clients {
		if c.theWorld() != w {
			continue
		}
		pos := c.player.Position()
		d := c.dims(c.player.Appearance().Pose)
		players = append(players, entity.SpawnPlayer{
			EntityID:  c.player.EntityID,
			Width:     d.Width,
			Height:    d.Height,
			X:         pos.X,
			Y:         pos.Y,
			Z:         pos.Z,
			Spectator: c.player.GameMode() == protocol.GameModeSpectator,
			Dead:      c.player.Vitals().Dead,
		})
	}
	return players
}

func chunkIsSpawning(players []entity.SpawnPlayer, pos world.ChunkPos) bool {
	for i := range players {
		if players[i].CloseForSpawning(entity.ChunkPos(pos)) {
			return true
		}
	}
	return false
}

func spawnableChunkCount(players []entity.SpawnPlayer) int {
	type span struct{ z, x int32 }
	const width = 2*spawnReachChunks + 1
	spans := make([]span, 0, len(players)*width)
	for i := range players {
		px, pz := world.ChunkOf(players[i].X), world.ChunkOf(players[i].Z)
		for dz := int32(-spawnReachChunks); dz <= spawnReachChunks; dz++ {
			spans = append(spans, span{z: pz + dz, x: px - spawnReachChunks})
		}
	}
	slices.SortFunc(spans, func(a, b span) int {
		if a.z != b.z {
			return cmp.Compare(a.z, b.z)
		}
		return cmp.Compare(a.x, b.x)
	})
	count := 0
	for i, sp := range spans {
		if i > 0 && spans[i-1].z == sp.z && int64(sp.x)-int64(spans[i-1].x) < width {
			count += int(sp.x - spans[i-1].x)
		} else {
			count += width
		}
	}
	return count
}

func (s *Server) spawnCountsAll(dim *dimension, players []entity.SpawnPlayer) ([entity.SpawnCategoryCount]*entity.SpawnCounts, *entity.SpawnPotential) {
	var counts [entity.SpawnCategoryCount]*entity.SpawnCounts
	potential := &entity.SpawnPotential{}
	for i := range counts {
		counts[i] = &entity.SpawnCounts{}
	}
	near := make([]int, entity.SpawnCategoryCount*len(players))
	nearOf := map[entity.ChunkPos][]int{}
	var last entity.ChunkPos
	var lastNear []int
	haveLast := false
	s.lockTick(&s.mobsMu)
	for _, m := range dim.mobs.herd {
		category, ok := entity.SpawnCategoryOf(m.Type)
		if !ok || !m.CountsForSpawnCap() {
			continue
		}
		counts[category].Global++
		if entity.HasSpawnCost(m.Type) {
			bx, by, bz := rules.BlockOf(m.X), rules.BlockOf(m.Y), rules.BlockOf(m.Z)
			if charge, ok := entity.SpawnChargeOf(dim.w.Biome(bx, by, bz), m.Type); ok {
				potential.Add(bx, by, bz, charge)
			}
		}
		at := entity.ChunkPos{X: world.ChunkOf(m.X), Z: world.ChunkOf(m.Z)}
		if !haveLast || at != last {
			var seen bool
			if lastNear, seen = nearOf[at]; !seen {
				lastNear = nil
				for i := range players {
					if players[i].CloseForSpawning(at) {
						lastNear = append(lastNear, i)
					}
				}
				nearOf[at] = lastNear
			}
			last, haveLast = at, true
		}
		row := near[int(category)*len(players):]
		for _, i := range lastNear {
			row[i]++
		}
	}
	s.unlockTick(&s.mobsMu)
	for category, c := range counts {
		for i, n := range near[category*len(players) : (category+1)*len(players)] {
			if n == 0 {
				continue
			}
			if c.PerPlayer == nil {
				c.PerPlayer = make(map[int32]int, len(players))
			}
			c.PerPlayer[players[i].EntityID] += n
		}
	}
	return counts, potential
}

func (s *Server) spawnBodies(dim *dimension, players []entity.SpawnPlayer) []entity.SpawnBody {
	return s.appendSpawnBodies(nil, dim, players, entity.AABB{}, false)
}

func mobSpawnBody(m *entity.Mob) entity.SpawnBody {
	hw := m.BbWidth() / 2
	return entity.SpawnBody{
		MinX: m.X - hw, MinY: m.Y, MinZ: m.Z - hw,
		MaxX: m.X + hw, MaxY: m.Y + m.BbHeight(), MaxZ: m.Z + hw,
	}
}

func bodyCrosses(b entity.SpawnBody, area entity.AABB) bool {
	return area.Crosses(entity.NewAABB(b.MinX, b.MinY, b.MinZ, b.MaxX, b.MaxY, b.MaxZ))
}

func (s *Server) appendMobSpawnBodies(bodies []entity.SpawnBody, dim *dimension, area entity.AABB, bounded bool, kind entity.MobType, matchKind bool) []entity.SpawnBody {
	add := func(m *entity.Mob) {
		if matchKind && m.Type != kind {
			return
		}
		b := mobSpawnBody(m)
		if !bounded || bodyCrosses(b, area) {
			bodies = append(bodies, b)
		}
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if bounded {
		boxes := [1]entity.AABB{area}
		dim.mobs.mobsNearBoxes(boxes[:], func(m *entity.Mob) bool {
			add(m)
			return true
		})
	} else {
		for _, m := range dim.mobs.herd {
			add(m)
		}
	}
	for _, corpse := range dim.mobs.dying {
		add(corpse.ent.mob)
	}
	return bodies
}

func (s *Server) appendSpawnBodies(bodies []entity.SpawnBody, dim *dimension, players []entity.SpawnPlayer, area entity.AABB, bounded bool) []entity.SpawnBody {
	add := func(b entity.SpawnBody) {
		if !bounded || bodyCrosses(b, area) {
			bodies = append(bodies, b)
		}
	}
	for i := range players {
		p := &players[i]
		if p.Spectator {
			continue
		}
		hw := p.Width / 2
		add(entity.SpawnBody{
			MinX: p.X - hw, MinY: p.Y, MinZ: p.Z - hw,
			MaxX: p.X + hw, MaxY: p.Y + p.Height, MaxZ: p.Z + hw,
		})
	}
	bodies = s.appendMobSpawnBodies(bodies, dim, area, bounded, 0, false)

	lockedDo(&s.tntMu, func() {
		for _, it := range s.tnts {
			if it.w != dim.w || it.tnt.Dead {
				continue
			}
			add(entity.SpawnBody{
				MinX: it.tnt.X - entity.TNTHalfWidth, MinY: it.tnt.Y, MinZ: it.tnt.Z - entity.TNTHalfWidth,
				MaxX: it.tnt.X + entity.TNTHalfWidth, MaxY: it.tnt.Y + entity.TNTHeight, MaxZ: it.tnt.Z + entity.TNTHalfWidth,
			})
		}
	})

	lockedDo(&s.fallingMu, func() {
		for _, it := range s.fallings {
			if it.w != dim.w || it.fb.Dead {
				continue
			}
			add(entity.SpawnBody{
				MinX: it.fb.X - entity.FallingHalfWidth, MinY: it.fb.Y, MinZ: it.fb.Z - entity.FallingHalfWidth,
				MaxX: it.fb.X + entity.FallingHalfWidth, MaxY: it.fb.Y + entity.FallingHeight, MaxZ: it.fb.Z + entity.FallingHalfWidth,
			})
		}
	})

	lockedDo(&s.boatsMu, func() {
		for _, it := range s.boats {
			if it.w != dim.w || it.boat.Dead {
				continue
			}
			add(entity.SpawnBody{
				MinX: it.boat.X - entity.BoatHalfWidth, MinY: it.boat.Y, MinZ: it.boat.Z - entity.BoatHalfWidth,
				MaxX: it.boat.X + entity.BoatHalfWidth, MaxY: it.boat.Y + entity.BoatHeight, MaxZ: it.boat.Z + entity.BoatHalfWidth,
			})
		}
	})

	lockedDo(&s.minecartsMu, func() {
		for _, it := range s.minecarts {
			if it.w != dim.w || it.cart.Dead {
				continue
			}
			minX, minY, minZ, maxX, maxY, maxZ := it.cart.Box()
			add(entity.SpawnBody{
				MinX: minX, MinY: minY, MinZ: minZ,
				MaxX: maxX, MaxY: maxY, MaxZ: maxZ,
			})
		}
	})

	lockedDo(&s.endCrystalsMu, func() {
		for _, ent := range s.endCrystals {
			if ent.w != dim.w || ent.crystal.Dead {
				continue
			}
			minX, minY, minZ, maxX, maxY, maxZ := ent.crystal.BlastBox()
			add(entity.SpawnBody{
				MinX: minX, MinY: minY, MinZ: minZ,
				MaxX: maxX, MaxY: maxY, MaxZ: maxZ,
			})
		}
	})
	return bodies
}
