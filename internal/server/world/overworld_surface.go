package world

import (
	"container/list"
	"math/bits"
	"sync"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/registry"
)

const cellCacheMax = 16384

type biomeCells struct {
	once sync.Once
	grid biomeGrid
	mask uint64
	key  [2]int32
	elem *list.Element
	done bool
}

func (g *OverworldGenerator) biomeCellsAt(cx, cz int32) *biomeGrid {
	return &g.biomeCellsOf(cx, cz).grid
}

func (g *OverworldGenerator) biomeCellsOf(cx, cz int32) *biomeCells {
	if g.fixedCells != nil {
		return g.fixedCells
	}
	key := [2]int32{cx, cz}
	g.surfaceMu.Lock()
	cells, ok := g.cellCache[key]
	if ok {
		g.cellLRU.MoveToFront(cells.elem)
	} else {
		cells = &biomeCells{key: key}
		cells.elem = g.cellLRU.PushFront(cells)
		g.cellCache[key] = cells
		g.evictCells()
	}
	g.surfaceMu.Unlock()
	cells.once.Do(func() {
		cells.mask = g.computeBiomes(cx, cz, &cells.grid)
		g.surfaceMu.Lock()
		cells.done = true
		g.surfaceMu.Unlock()
	})
	return cells
}

func (g *OverworldGenerator) evictCells() {
	for elem := g.cellLRU.Back(); elem != nil && len(g.cellCache) > cellCacheMax; {
		e := elem.Value.(*biomeCells)
		elem = elem.Prev()
		if e.done {
			delete(g.cellCache, e.key)
			g.cellLRU.Remove(e.elem)
		}
	}
}

type cellReader struct {
	g      *OverworldGenerator
	cx, cz int32
	cells  *biomeGrid
}

func (r *cellReader) cell(qx, qy, qz int32) terrain.OverworldBiome {
	qy = min(max(qy, -16), -16+96-1)
	if cx, cz := qx>>2, qz>>2; r.cells == nil || cx != r.cx || cz != r.cz {
		r.cx, r.cz, r.cells = cx, cz, r.g.biomeCellsAt(cx, cz)
	}
	return r.cells[qx&3][qy+16][qz&3]
}

func (g *OverworldGenerator) temperatureAt(b terrain.OverworldBiome, x, y, z int32) float32 {
	return heightAdjustedTemperature(g.SeaLevel(), x, y, z, g.biomeClimates[b])
}

func (g *OverworldGenerator) RefreshBiomeClimates() {
	for i := range g.biomeClimates {
		g.biomeClimates[i] = registry.Biome(g.biomeIDs[i]).Climate()
	}
}

func (g *OverworldGenerator) setSurface(seed int64) {
	g.zoomSeed = levelgen.BiomeZoomSeed(seed)
	g.surfaceMu = &sync.Mutex{}
	g.cellCache = map[[2]int32]*biomeCells{}
	g.cellLRU = list.New()
	g.RefreshBiomeClimates()
	for m := terrain.Air; m <= terrain.Calcite; m++ {
		state, ok := registry.FindState("minecraft:"+m.Name(), nil)
		if !ok {
			panic("the block registry has no " + m.Name())
		}
		g.materialStates[m] = state
	}
}

type overworldMaterialBiomes struct {
	g            *OverworldGenerator
	reader       cellReader
	sampler      *terrain.OverworldBiomeSampler
	column       levelgen.ZoomColumn
	colX, colZ   int32
	hasColumn    bool
	layerY       int32
	layerBiome   terrain.OverworldBiome
	layerUniform bool
	hasLayer     bool
	grids        [2][2]*biomeGrid
	gridX, gridZ int32
}

func (b *overworldMaterialBiomes) cellNear(qx, qy, qz int32) terrain.OverworldBiome {
	dx, dz := qx>>2-b.gridX, qz>>2-b.gridZ
	if uint32(dx) > 1 || uint32(dz) > 1 {
		return b.reader.cell(qx, qy, qz)
	}
	g := b.grids[dx][dz]
	if g == nil {
		g = b.g.biomeCellsAt(qx>>2, qz>>2)
		b.grids[dx][dz] = g
	}
	return g[qx&3][min(max(qy, -16), -16+96-1)+16][qz&3]
}

func (*overworldMaterialBiomes) Index(path string) int {
	for b := range terrain.OverworldBiomeCount {
		if terrain.OverworldBiome(b).Name() == path {
			return b
		}
	}
	return -1
}
func (b *overworldMaterialBiomes) At(x, y, z int32) int {
	if b.sampler != nil {
		qx, qy, qz := levelgen.ZoomedQuart(b.g.zoomSeed, x, y, z)
		return int(b.sampler.At(qx, qy, qz))
	}
	if !b.hasColumn || b.colX != x || b.colZ != z {
		b.column, b.colX, b.colZ, b.hasColumn, b.hasLayer = *levelgen.NewZoomColumn(b.g.zoomSeed, x, z), x, z, true, false
	}
	px, pz, py := (x-2)>>2, (z-2)>>2, (y-2)>>2
	if gx, gz := px>>2, pz>>2; b.gridX != gx || b.gridZ != gz {
		b.gridX, b.gridZ, b.grids = gx, gz, [2][2]*biomeGrid{}
		b.hasLayer = false
	}
	if !b.hasLayer || b.layerY != py {
		b.layerY, b.hasLayer = py, true
		first := b.cellNear(px, py, pz)
		b.layerBiome, b.layerUniform = first, true
		for i := 1; i < 8 && b.layerUniform; i++ {
			b.layerUniform = b.cellNear(px+int32(i>>2&1), py+int32(i>>1&1), pz+int32(i&1)) == first
		}
	}
	if b.layerUniform {
		return int(b.layerBiome)
	}
	qx, qy, qz := b.column.At(y)
	return int(b.cellNear(qx, qy, qz))
}
func (b *overworldMaterialBiomes) Temperature(biome int, x, y, z, seaLevel int32) float32 {
	return heightAdjustedTemperature(seaLevel, x, y, z, b.g.biomeClimates[biome])
}
func (g *OverworldGenerator) terrainBiomes(cx, cz int32) terrain.TerrainBiomes {
	var mask uint64
	for dz := int32(-1); dz <= 1; dz++ {
		for dx := int32(-1); dx <= 1; dx++ {
			mask |= g.biomeCellsOf(cx+dx, cz+dz).mask
		}
	}
	possible := make([]int, 0, bits.OnesCount64(mask))
	for b := range terrain.OverworldBiomeCount {
		if mask&(1<<b) != 0 {
			possible = append(possible, b)
		}
	}

	surface := &overworldMaterialBiomes{g: g, reader: cellReader{g: g}}
	carving := &overworldMaterialBiomes{g: g, sampler: g.biomeSource.NewSampler()}
	return terrain.TerrainBiomes{
		Surface:        surface,
		PossibleBiomes: possible,
		Carving:        carving,
		Carvers:        func(int32, int32) []terrain.Carver { return terrain.OverworldCarvers },
	}
}
