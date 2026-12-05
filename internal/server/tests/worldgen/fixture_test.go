package worldgen

import (
	"sync/atomic"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

func copyRegion(t *testing.T, seed int64) string {
	t.Helper()
	return originRegion(seed).Copy(t)
}

func originRegion(seed int64) servertest.RegionFixture {
	return servertest.RegionFixture{
		Seed: seed,
		Min:  world.ChunkPos{X: -2, Z: -2}, Max: world.ChunkPos{X: 2, Z: 2},
	}
}

var surfaceRegion = servertest.RegionFixture{
	Seed: pipelineSeed,
	Min:  world.ChunkPos{X: 13, Z: 5}, Max: world.ChunkPos{X: 18, Z: 7},
}

type check struct {
	name string
	run  func(*testing.T, *server.Server)
}

func runParallel(t *testing.T, srv *server.Server, checks ...check) {
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, srv)
		})
	}
}

func TestOverworldOfSeed12345(t *testing.T) {
	t.Parallel()
	srv := startFluidWorld(t)
	t.Run("GeneratedLavaStaysPut", func(t *testing.T) { overworldGeneratedLavaStaysPut(t, srv) })
	t.Run("SpringsFlowWhenTheirChunkTicks", func(t *testing.T) { overworldSpringsFlowWhenTheirChunkTicks(t, srv) })
	runParallel(t, srv,
		check{"EmeraldOnlyInMountainBiomes", overworldEmeraldOnlyInMountainBiomes},
	)
}

func TestOverworldOresOfTheOriginRegion(t *testing.T) {
	t.Parallel()
	srv := servertest.StartOreWorld(t, func(cfg *config.Config) {
		cfg.GenerateStructures = false
		cfg.LevelName = copyRegion(t, pipelineSeed)
	})
	runParallel(t, srv,
		check{"GrowsTheOtherOres", overworldGrowsTheOtherOres},
		check{"OresGetTheDeepslateVariant", overworldOresGetTheDeepslateVariant},
		check{"ScattersStoneBlobs", overworldScattersStoneBlobs},
	)
}

func TestOverworldSurfaceRegion(t *testing.T) {
	t.Parallel()
	srv := servertest.StartOreWorld(t, func(cfg *config.Config) {
		cfg.GenerateStructures = false
		cfg.LevelName = surfaceRegion.Copy(t)
	})
	runParallel(t, srv,
		check{"BiomesAreTheClimateBiomes", overworldBiomesAreTheClimateBiomes},
		check{"SurfaceFollowsBiome", overworldSurfaceFollowsBiome},
	)
}

func TestTheNetherOfSeed12345(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelSeed = "12345"
	srv, _ := servertest.Start(t, cfg)
	runParallel(t, srv,
		check{"GrowsVanillaOres", theNetherGrowsVanillaOres},
		check{"BuriesAncientDebris", theNetherBuriesAncientDebris},
	)
}

func sharedVegetationWorld(t *testing.T, region servertest.RegionFixture) *world.World {
	t.Helper()
	gen := world.NewOverworldGenerator(region.Seed)
	gen.DisableStructures()
	w, err := world.NewWorld(region.Copy(t), gen)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

type fixtureGenerator struct {
	world.Generator
	generated atomic.Int32
}

func (g *fixtureGenerator) Generate(c *world.Chunk) {
	g.generated.Add(1)
	g.Generator.Generate(c)
}
