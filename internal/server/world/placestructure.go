package world

import "github.com/golem-mc/golem/internal/server/world/levelgen"

type StructurePlacement int

const (
	StructurePlaced StructurePlacement = iota
	StructureNoStart
	StructureUnloaded
)

func (w *World) PlaceStructure(id string, seed int64, x, z int32) ([]BlockChange, PlacementExtras, StructurePlacement) {
	if isNetherStructure(id) {
		if w.chunkIfLoaded(ChunkPos{X: x >> 4, Z: z >> 4}) == nil {
			return nil, PlacementExtras{}, StructureUnloaded
		}
		ng := w.netherGen()
		start := w.netherStart(ng, id, x>>4, z>>4)
		if start == nil {
			return nil, PlacementExtras{}, StructureNoStart
		}
		return w.placeStart(start, seed, ng)
	}
	var g *OverworldGenerator
	if flat := w.flatPreset(); flat != nil {
		g = newFlatOverworldGenerator(w.SeedValue(), flat)
	} else {
		g = &OverworldGenerator{}
		if og, ok := w.gen.(*OverworldGenerator); ok {
			g.preset = og.preset
		}
		g.setSeed(w.SeedValue())
	}
	typ := g.structures.typeOf(id)
	if typ == nil {
		return nil, PlacementExtras{}, StructureNoStart
	}
	g.liveHeight = w.SurfaceHeight
	start := g.buildStart(id, typ, x>>4, z>>4, false)
	if start == nil {
		return nil, PlacementExtras{}, StructureNoStart
	}
	return w.placeStart(start, seed, nil)
}

func (w *World) placeStart(start *structureStart, seed int64, g *NetherGenerator) ([]BlockChange, PlacementExtras, StructurePlacement) {
	minCX, minCZ := start.box.minX>>4, start.box.minZ>>4
	maxCX, maxCZ := start.box.maxX>>4, start.box.maxZ>>4
	for sx := minCX; sx <= maxCX; sx++ {
		for sz := minCZ; sz <= maxCZ; sz++ {
			if w.chunkIfLoaded(ChunkPos{X: sx, Z: sz}) == nil {
				return nil, PlacementExtras{}, StructureUnloaded
			}
		}
	}
	first := start.pieces[0].bounds()
	ref := [3]int32{first.minX + (first.maxX-first.minX+1)/2, first.minY, first.minZ + (first.maxZ-first.minZ+1)/2}
	const tile = decorRegionSpan - 2
	var changes []BlockChange
	var extras PlacementExtras
	for tx := minCX; tx <= maxCX; tx += tile {
		for tz := minCZ; tz <= maxCZ; tz += tile {
			endX, endZ := min(tx+tile-1, maxCX), min(tz+tile-1, maxCZ)
			center := w.chunkIfLoaded(ChunkPos{X: (tx + endX) >> 1, Z: (tz + endZ) >> 1})
			r := newDecorRegion(&liveTerrain{w: w, chunks: map[ChunkPos]*shapedTerrain{}}, center, w.MinY(), w.Height())
			r.g = g
			r.worldSeed = w.SeedValue()
			r.rng.SetSeed(seed)
			for sx := tx; sx <= endX; sx++ {
				for sz := tz; sz <= endZ; sz++ {
					r.nx, r.nz = sx, sz
					chunk := jbox{sx * 16, w.MinY(), sz * 16, sx*16 + 15, w.MaxY(), sz*16 + 15}
					for _, p := range start.pieces {
						if p.bounds().intersects(chunk) {
							p.place(r, chunk, ref)
						}
					}
					if a, ok := start.typ.(structureAfterPlacer); ok {
						a.afterPlace(r, chunk, start)
					}
				}
			}
			changes = append(changes, r.changesFrom(w, &extras)...)
		}
	}
	return changes, extras, StructurePlaced
}

func (w *World) GenerateJigsaw(pool, target string, maxDepth int, seed int64, x, y, z int32, keep bool) ([]BlockChange, PlacementExtras, StructurePlacement) {
	startPool, pools, err := jigsawPoolGraph(pool)
	if err != nil {
		return nil, PlacementExtras{}, StructureNoStart
	}
	def := &jigsawStructure{startPool: startPool, pools: pools, maxDepth: maxDepth, maxDistance: 128, startJigsaw: target}
	freeHeight := func(x, z int32) int32 { return max(w.SurfaceHeight(x, z)+1, levelgen.OverworldSeaLevel) }
	if w.flatPreset() != nil {
		freeHeight = func(x, z int32) int32 { return w.SurfaceHeight(x, z) + 1 }
	}
	rng := levelgen.NewLegacyRandom(seed)
	start, expand := planJigsawAt(def, rng, [3]int32{x, y, z}, map[string]string{}, w.MinY(), w.MaxY()-1, freeHeight, keep)
	if start == nil {
		return nil, PlacementExtras{}, StructureNoStart
	}
	expand()
	grown := &structureStart{chunkX: start.chunkX, chunkZ: start.chunkZ, box: start.box}
	for _, p := range start.pieces {
		grown.pieces = append(grown.pieces, p)
	}
	return w.placeStart(grown, seed, nil)
}

func (w *World) flatPreset() *FlatGenerator {
	switch g := w.gen.(type) {
	case *FlatGenerator:
		return g
	case *OverworldGenerator:
		return g.Flat()
	}
	return nil
}
