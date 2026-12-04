package entity

import (
	"math/rand"
	"testing"

	"github.com/golem-mc/golem/registry"
)

// Use the reference server census seed to match the recorded slime chunk positions.
const worldCSeed int64 = -5646140197244274597

var worldCSlimeChunks = [][2]int32{
	{-7, -5}, {-7, -2}, {-7, 6}, {-7, 7}, {-6, -8}, {-5, -2}, {-4, -5},
	{-4, -1}, {-4, 6}, {-1, -7}, {1, -5}, {1, 3}, {2, -2}, {2, 2}, {2, 3},
	{3, 3}, {4, -8}, {4, -6}, {4, 8}, {5, 1}, {8, 3},
}

type spawnTestWorld struct {
	testWorld
	surface     int32
	biomeName   string
	blockLights map[[3]int32]uint8
	loaded      bool
	guarded     bool
	thunder     bool
	dimension   string
	seed        int64
	moon        int
	allStone    bool
	ceiling     bool
	stoneState  uint16
	asked       map[[3]int32]int
}

func newSpawnTestWorld() spawnTestWorld {
	return spawnTestWorld{
		testWorld:   newTestWorld(),
		surface:     -2,
		biomeName:   "minecraft:plains",
		blockLights: make(map[[3]int32]uint8),
		loaded:      true,
	}
}

func (w spawnTestWorld) BlockAt(x, y, z int32) uint16 {
	if w.asked != nil {
		w.asked[[3]int32{x, y, z}]++
	}
	if w.allStone {
		return w.stoneState
	}
	return w.testWorld.BlockAt(x, y, z)
}

func (w spawnTestWorld) BlocksIn(x0, y0, z0, x1, y1, z1 int32, buf []uint16) []uint16 {
	return blocksVia(w.BlockAt, x0, y0, z0, x1, y1, z1, buf)
}

func (w spawnTestWorld) BlockLightAt(x, y, z int32) uint8 {
	return w.blockLights[[3]int32{x, y, z}]
}

func (w spawnTestWorld) IsThundering() bool { return w.thunder }

func (w spawnTestWorld) Biome(x, y, z int32) registry.Biome { return testBiome(w.biomeName) }
func (w spawnTestWorld) NoiseBiome(x, y, z int32) registry.Biome {
	return testBiome(w.biomeName)
}

func testBiome(name string) registry.Biome {
	b, _ := registry.BiomeByName(name)
	return b
}

func (w spawnTestWorld) SurfaceHeight(x, z int32) int32 { return w.surface }

const noLeavesStubTop = 319

func (w spawnTestWorld) NoLeavesHeight(x, z int32) int32 { return w.motionHeight(x, z, false) }

func (w spawnTestWorld) MotionBlockingHeight(x, z int32) int32 { return w.motionHeight(x, z, true) }

func (w spawnTestWorld) motionHeight(x, z int32, leaves bool) int32 {
	for y := int32(noLeavesStubTop); y >= w.MinY(); y-- {
		state := w.BlockAt(x, y, z)
		if state == 0 {
			continue
		}
		name, _, ok := registry.BlockStateName(state)
		if !ok || (!leaves && registry.BlockOf(state).IsLeaves()) {
			continue
		}
		if name == "minecraft:cobweb" || name == "minecraft:bamboo_sapling" {
			continue
		}
		if registry.IsSolid(state) || registry.FluidStates[state] {
			return y
		}
	}
	return w.MinY() - 1
}

func (w spawnTestWorld) ChunkLoadedAt(x, z int32) bool { return w.loaded }

// Omit the spawn point by default so its exclusion zone cannot affect the fixture.
func (w spawnTestWorld) SpawnPoint() (int32, int32, int32, bool) {
	return 0, 0, 0, w.guarded
}

func (w spawnTestWorld) HasCeiling() bool { return w.ceiling }

func (w spawnTestWorld) MonsterSpawnLight() (blockLimit, lightMin, lightMax int) {
	switch w.DimensionName() {
	case "minecraft:the_nether":
		return 15, 7, 7
	case "minecraft:the_end":
		return 0, 15, 15
	}
	return 0, 0, 7
}

func (w spawnTestWorld) SkyDarken() int { return w.darken }

func (w spawnTestWorld) SeedValue() int64 { return w.seed }

func (w spawnTestWorld) MoonPhase() int { return w.moon }

func (w spawnTestWorld) SeaLevel() int32 { return 63 }
func (w spawnTestWorld) DimensionName() string {
	if w.dimension != "" {
		return w.dimension
	}
	return "minecraft:overworld"
}

func (w spawnTestWorld) groundAt(t *testing.T, x, y, z int32) {
	t.Helper()
	w.set(x, y, z, defaultState(t, "minecraft:stone"))
}

func rngOpeningGate() *rand.Rand {
	for seed := int64(1); ; seed++ {
		r := rand.New(rand.NewSource(seed))
		if r.Intn(10) == 0 {
			return rand.New(rand.NewSource(seed))
		}
	}
}

func rngUnderHalf() *rand.Rand {
	for seed := int64(1); ; seed++ {
		f := rand.New(rand.NewSource(seed))
		if f.Float32() >= 0.5 {
			continue
		}
		i := rand.New(rand.NewSource(seed))
		if i.Intn(32) >= 4 {
			continue
		}
		return rand.New(rand.NewSource(seed))
	}
}

func atChunk(cx, cz int32) (int32, int32) { return cx*16 + 3, cz*16 + 3 }

func slimeValidate(w SpawnWorld, rng *rand.Rand, x, y, z int32) bool {
	return validSpawnPositionAt(w, GoDice{rng}, registry.EntityTypeSlime, float64(x)+0.5, float64(y), float64(z)+0.5, 100, CategoryMonster)
}

func TestSlimeChunkDiceMatchVanillaWorldC(t *testing.T) {
	known := make(map[[2]int32]bool)
	for _, c := range worldCSlimeChunks {
		known[c] = true
	}
	for cx := int32(-8); cx <= 8; cx++ {
		for cz := int32(-8); cz <= 8; cz++ {
			got := seedSlimeChunk(cx, cz, worldCSeed).nextInt(10) == 0
			want := known[[2]int32{cx, cz}]
			if got != want {
				t.Errorf("chunk (%d,%d): slime-chunk dice say %v, the census says %v", cx, cz, got, want)
			}
		}
	}
}

func TestSlimeSurfaceBranchByTheMoon(t *testing.T) {
	w := newSpawnTestWorld()
	w.seed = worldCSeed
	w.darken = 11
	w.sky = 4
	w.biomeName = "minecraft:swamp"
	x, z := atChunk(0, 0)

	w.moon = 0
	w.groundAt(t, x, 59, z)
	if !slimeValidate(w, rngUnderHalf(), x, 60, z) {
		t.Fatal("a full-moon swamp in the surface band refused its slime")
	}

	for _, y := range []int32{50, 70} {
		w.groundAt(t, x, y-1, z)
		if slimeValidate(w, rngUnderHalf(), x, y, z) {
			t.Errorf("y=%d at the band's edge stood a surface slime up", y)
		}
	}

	w.moon = 4
	w.biomeName = "minecraft:swamp"
	sx, sz := atChunk(-7, -5)
	w.groundAt(t, sx, 59, sz)
	if slimeValidate(w, rngUnderHalf(), sx, 60, sz) {
		t.Fatal("a new-moon swamp stood a surface slime up")
	}

	w.moon = 0
	w.darken = 0
	w.sky = 15
	if slimeValidate(w, rngUnderHalf(), x, 60, z) {
		t.Fatal("a daylight-bright swamp stood a surface slime up")
	}

	w.biomeName = "minecraft:plains"
	w.darken = 11
	w.sky = 4
	if slimeValidate(w, rngUnderHalf(), x, 60, z) {
		t.Fatal("a plains stood a surface slime up")
	}
}
