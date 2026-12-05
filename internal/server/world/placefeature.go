package world

import (
	"cmp"
	"maps"
	"slices"
	"sync"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type liveTerrain struct {
	w *World
	decorState
	mu     sync.Mutex
	chunks map[ChunkPos]*shapedTerrain
}

func (t *liveTerrain) cachedTerrain(cx, cz int32) *shapedTerrain { return t.terrainOf(cx, cz, nil) }

func (t *liveTerrain) terrainOf(cx, cz int32, _ *Chunk) *shapedTerrain {
	pos := ChunkPos{X: cx, Z: cz}
	t.mu.Lock()
	defer t.mu.Unlock()
	if s := t.chunks[pos]; s != nil {
		return s
	}
	s := &shapedTerrain{maxOceanFloorY: worldMinY}
	if c := t.w.chunkIfLoaded(pos); c != nil {
		s.keep(c, true)
	}
	t.chunks[pos] = s
	return s
}

func (t *liveTerrain) SeaLevel() int32 { return t.w.SeaLevel() }

func (t *liveTerrain) decor() *decorState                                { return &t.decorState }
func (t *liveTerrain) isAir(state uint16) bool                           { return overworldAirBlocks[registry.BlockOf(state)] }
func (t *liveTerrain) biomeIndex(*decorRegion, int32, int32, int32) uint { return 0 }

func (w *World) chunkIfLoaded(pos ChunkPos) *Chunk {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if l, ok := w.loadedAt(pos); ok {
		return l.chunk
	}
	return nil
}

type PlacementExtras struct {
	BlockEntities  []nbt.Compound
	Entities       []PlacedEntity
	ScheduledTicks [][3]int32
}

type ConfiguredFeature struct {
	Key   string
	place featureFn
}

func (w *World) PlaceConfiguredFeature(feature ConfiguredFeature, seed int64, x, y, z int32, obstructed func(x, y, z int32) bool) (changes []BlockChange, extras PlacementExtras, ok bool) {
	return w.placeConfiguredFeature(feature, seed, x, y, z, nil, obstructed)
}

func (w *World) placeConfiguredFeature(feature ConfiguredFeature, seed int64, x, y, z int32, replacements []BlockChange, obstructed func(x, y, z int32) bool) (changes []BlockChange, extras PlacementExtras, ok bool) {
	center := w.chunkIfLoaded(ChunkPos{X: x >> 4, Z: z >> 4})
	if center == nil {
		return nil, extras, false
	}
	defer func() {
		if e := recover(); e != nil {
			if _, isUnported := e.(unported); !isUnported {
				panic(e)
			}
			changes, extras, ok = nil, PlacementExtras{}, false
		}
	}()
	place := feature.place
	switch {
	case feature.Key == "minecraft:chorus_plant":
		place = func(r *decorRegion, p treePos) bool { return r.canWrite(p) && placeLiveChorus(r, p) }
	case feature.Key != "":
		place = compileConfigured(feature.Key)
	}
	if place == nil {
		return nil, extras, false
	}
	r := newDecorRegion(&liveTerrain{w: w, chunks: map[ChunkPos]*shapedTerrain{}}, center, w.MinY(), w.Height())
	r.placementWorld = w
	r.obstructed = obstructed
	r.nx, r.nz = x>>4, z>>4
	r.rng.SetSeed(seed)
	for _, c := range replacements {
		r.setKnownShape(c.X, c.Y, c.Z, c.State)
	}
	if !place(r, treePos{x, y, z}) {
		return nil, extras, false
	}
	changes = r.changesFrom(w, &extras)
	return changes, extras, true
}

func (r *decorRegion) changesFrom(w *World, extras *PlacementExtras) (changes []BlockChange) {
	protos := r.src.decor().protos.mem
	for _, pos := range slices.SortedFunc(maps.Keys(protos), func(a, b ChunkPos) int {
		return cmp.Or(cmp.Compare(a.Z, b.Z), cmp.Compare(a.X, b.X))
	}) {
		if !w.ChunkLoaded(pos) {
			continue
		}
		cx, cz := pos.X, pos.Z
		p := protos[pos]
		for _, k := range p.sources {
			extras.ScheduledTicks = append(extras.ScheduledTicks, posKey{cx*sectionSize + k[0], r.minY + k[1], cz*sectionSize + k[2]})
		}
		for _, e := range p.entities {
			be, ent := e.resolve(cx, cz, r.minY, w.SeedValue())
			if be != nil {
				extras.BlockEntities = append(extras.BlockEntities, be)
			} else if placed, ok := placedFrom(ent); ok {
				extras.Entities = append(extras.Entities, placed)
			}
		}
		for sec, blocks := range p.blocks {
			if blocks == nil {
				continue
			}
			for idx, v := range blocks {
				if v == 0 {
					continue
				}
				bx, by, bz := cx*sectionSize+int32(idx&15), r.minY+int32(sec)*16+int32(idx>>8), cz*sectionSize+int32(idx>>4&15)
				if v-1 != w.BlockAt(bx, by, bz) {
					changes = append(changes, BlockChange{X: bx, Y: by, Z: bz, State: v - 1})
				}
			}
		}
	}
	return changes
}

func placedFrom(tag nbt.Compound) (PlacedEntity, bool) {
	id, _ := nbt.Get[nbt.String](tag, "id")
	pos, _ := nbt.Get[nbt.List](tag, "Pos")
	if id == "" || len(pos.Items) != 3 {
		return PlacedEntity{}, false
	}
	var at [3]float64
	for i, v := range pos.Items {
		d, ok := v.(nbt.Double)
		if !ok {
			return PlacedEntity{}, false
		}
		at[i] = float64(d)
	}
	delete(tag, "UUID")
	return PlacedEntity{ID: string(id), Pos: at, Tag: tag}, true
}
