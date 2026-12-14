package world

import (
	"container/list"
	"crypto/rand"
	"encoding/binary"
	"github.com/golem-mc/golem/internal/server/world/terrain"
	"log/slog"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type OverworldGenerator struct {
	seed      int64
	deferred  bool
	preset    overworldPreset
	single    terrain.OverworldBiome
	hasSingle bool

	terrain      overworldPreset
	noStructures bool
	bonusChest   bool
	flat         *FlatGenerator
	liveHeight   func(x, z int32) int32
	mobFinalizer StructureMobFinalizer

	decorState
	shapes     atomic.Int64
	biomeFills atomic.Int64
	shapers    chan struct{}
	zoomSeed   int64
	placed     []overworldPlaced
	masksMu    sync.Mutex
	masks      map[ChunkPos]uint64

	biomeSource      *terrain.OverworldBiomeSource
	checkerBiomes    []terrain.OverworldBiome
	checkerScale     int
	multiNoisePoints []levelgen.ClimatePoint
	fixedCells       *biomeCells
	// surfaceMu guards cellCache and cellLRU.
	surfaceMu      *sync.Mutex
	cellCache      map[[2]int32]*biomeCells
	cellLRU        *list.List
	biomeClimates  [terrain.OverworldBiomeCount]registry.BiomeClimate
	materialStates [256]uint16
	biomeIDs       [terrain.OverworldBiomeCount]int32

	rings       *concentricRings
	packRingsMu sync.Mutex
	packRings   map[string]*concentricRings

	state     *terrain.RandomState
	heightsMu sync.Mutex
	heights   map[[2]int32]*columnHeights

	structures *overworldStructures
}

func NewOverworldGenerator(seed int64) *OverworldGenerator {
	return NewOverworldGeneratorFor(levelTypeNormal, seed)
}

func NewOverworldGeneratorFor(preset string, seed int64) *OverworldGenerator {
	g := &OverworldGenerator{preset: presetOf(parseLevelType(preset))}
	g.setSeed(seed)
	return g
}

func newFlatOverworldGenerator(seed int64, flat *FlatGenerator) *OverworldGenerator {
	g := &OverworldGenerator{flat: flat}
	g.setSeed(seed)
	return g
}

func NewFlatOverworldGeneratorFor(seed int64, generatorSettings string) *OverworldGenerator {
	flat := NewVanillaFlatGenerator()
	if strings.TrimSpace(generatorSettings) != "" {
		flat = flatGeneratorFromSettings(generatorSettings)
	}
	return newFlatOverworldGenerator(seed, flat)
}

func (g *OverworldGenerator) Flat() *FlatGenerator { return g.flat }

func (g *OverworldGenerator) SeaLevel() int32 {
	if g.flat != nil {
		return flatSeaLevel
	}
	if g.state != nil {
		return g.state.SeaLevel
	}
	return SeaLevel
}

func (g *OverworldGenerator) minY() int32 {
	if g.flat != nil {
		return 0
	}
	if g.state != nil {
		return g.state.MinY
	}
	return worldMinY
}

func (g *OverworldGenerator) setSeed(seed int64) {
	g.seed, g.deferred = seed, false
	g.state = terrain.NewRandomState(g.terrainPreset().dimension(), seed)
	g.heights = map[[2]int32]*columnHeights{}
	g.rings = g.ringsFor(seed)
	g.structures = newOverworldStructures()
	g.setBiomeSource()
	g.shapers = make(chan struct{}, max(1, runtime.GOMAXPROCS(0)-2))
	g.masks = map[ChunkPos]uint64{}
	g.setSurface(seed)
	g.initOverworldFeatures()
}

func NewGenerator(dir, levelType, levelSeed, generatorSettings string) Generator {
	spec := strings.TrimSpace(levelSeed)
	cfg := storedGenerator(dir)
	if cfg.levelType == "" {
		cfg.levelType = parseLevelType(levelType)
	}
	switch cfg.levelType {
	case levelTypeFlat:
		if cfg.flat == nil {
			cfg.flat = flatGeneratorFromSettings(generatorSettings)
		}
		return flatGenerator(cfg.flat, spec)
	case levelTypeDebug:
		g := newDebugGenerator()
		if spec != "" {
			g.seed = ParseSeed(spec)
		} else {
			g.deferred = true
		}
		return g
	}
	g := &OverworldGenerator{preset: presetOf(cfg.levelType), deferred: spec == ""}
	if g.preset == presetNormal && cfg.levelType != levelTypeNormal {
		slog.Warn("unsupported noise settings, using overworld terrain", "settings", cfg.levelType)
	}
	if cfg.fixedBiome != "" && !g.setFixedBiome(cfg.fixedBiome) {
		slog.Warn("unsupported fixed overworld biome", "biome", cfg.fixedBiome)
	}
	if !g.deferred {
		g.setSeed(ParseSeed(spec))
	}
	return g
}

func flatGenerator(flat *FlatGenerator, spec string) Generator {
	if flat.decorates() {
		if spec != "" {
			return newFlatOverworldGenerator(ParseSeed(spec), flat)
		}
		return &OverworldGenerator{deferred: true, flat: flat}
	}
	if spec != "" {
		flat.seed = ParseSeed(spec)
	} else {
		flat.deferred = true
	}
	return flat
}

func (g *OverworldGenerator) DisableStructures() { g.noStructures = true }

func (g *OverworldGenerator) EnableBonusChest() { g.bonusChest = true }

func ParseSeed(spec string) int64 {
	trimmed := strings.TrimSpace(spec)
	if seed, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		return seed
	}
	var h int32
	for _, unit := range utf16.Encode([]rune(trimmed)) {
		h = 31*h + int32(unit)
	}
	return int64(h)
}

func mintSeed() int64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return time.Now().UnixNano()
	}
	return int64(binary.LittleEndian.Uint64(b[:]))
}

func (w *World) initOverworld(g *OverworldGenerator) {
	if !w.level.existed {
		if g.flat == nil {
			w.level.raw["Generator"] = nbt.Int(generatorDefault)
		}
		w.settleCreation(g.FindSpawn())
	}
}

func (w *World) settleSeed(g seedSource) {
	seed, deferred := g.generatorSeed()
	switch {
	case w.level.HasSeed && (deferred || w.level.Seed != seed):
		seed = w.level.Seed
		g.setGeneratorSeed(seed)
	case !w.level.HasSeed && deferred:
		seed = mintSeed()
		g.setGeneratorSeed(seed)
	}
	w.level.putSeed(seed)
	w.zoomSeed = levelgen.BiomeZoomSeed(seed)
}

func (w *World) settleCreation(spawn SpawnPos) {
	w.level.Spawn = spawn
	w.level.raw["SpawnX"] = nbt.Int(spawn.X)
	w.level.raw["SpawnY"] = nbt.Int(spawn.Y)
	w.level.raw["SpawnZ"] = nbt.Int(spawn.Z)
	if err := SaveLevel(w.dir, w.level); err != nil {
		slog.Warn("could not write level.dat at world creation", "dir", w.dir, "error", err)
	}
	if err := w.ensureWorldGen(); err != nil {
		slog.Warn("could not write world_gen_settings.dat at world creation", "dir", w.dir, "error", err)
	}
}

func (g *OverworldGenerator) SurfaceHeight(x, z int32) int32 {
	return g.height(x, z)
}

func (g *OverworldGenerator) Generate(c *Chunk) {
	if g.deferred {
		panic("overworld generator used before NewWorld resolved its seed")
	}
	g.shape(c)

	cells := g.biomeCellsOf(c.x, c.z)
	g.masksMu.Lock()
	g.storeMask(ChunkPos{X: c.x, Z: c.z}, cells.mask)
	g.masksMu.Unlock()

	g.decorateOverworld(c)
	g.assignBiomes(c, &cells.grid)
	g.saveStructures(c)
}

func (g *OverworldGenerator) shape(c *Chunk) {
	g.terrainOf(c.x, c.z, nil).restore(c)
}

func (g *OverworldGenerator) shapeTerrain(c *Chunk) {
	g.shapes.Add(1)
	g.fillTerrain(c)

}

func (g *OverworldGenerator) FindSpawn() SpawnPos {
	findSpawnCalls.Add(1)
	if g.flat != nil {
		return SpawnPos{X: 0, Y: g.flat.spawnY(), Z: 0}
	}
	x, z := g.biomeSource.FindSpawnPosition()
	return findSpawnNear(x>>4, z>>4, func(cx, cz int32) (SpawnPos, bool) {
		c := newChunk(cx, cz)
		g.Generate(c)
		for lx := range int32(16) {
			for lz := range int32(16) {
				if spawn, ok := respawnColumn(c, cx*16+lx, cz*16+lz, worldMinY, worldHeight); ok {
					return spawn, true
				}
			}
		}
		return SpawnPos{}, false
	})
}

var findSpawnCalls atomic.Int64

func findSpawnNear(cx, cz int32, scan func(cx, cz int32) (SpawnPos, bool)) SpawnPos {
	var ox, oz, dx int32
	dz := int32(-1)
	for range 11 * 11 {
		if ox >= -5 && ox <= 5 && oz >= -5 && oz <= 5 {
			if spawn, ok := scan(cx+ox, cz+oz); ok {
				return spawn
			}
		}
		if ox == oz || ox < 0 && ox == -oz || ox > 0 && ox == 1-oz {
			dx, dz = -dz, dx
		}
		ox, oz = ox+dx, oz+dz
	}
	return SpawnPos{X: cx*16 + 8, Y: 64, Z: cz*16 + 8}
}
