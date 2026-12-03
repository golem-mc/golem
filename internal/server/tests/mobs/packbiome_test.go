package mobs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func writeBiomePack(t *testing.T, levelDir, biomeJSON string) {
	t.Helper()
	writeNamedBiomePack(t, levelDir, "plains", biomeJSON)
}

func writeNamedBiomePack(t *testing.T, levelDir, biome, biomeJSON string) {
	t.Helper()
	pack := filepath.Join(levelDir, "datapacks", "biome_override")
	for file, body := range map[string]string{
		"pack.mcmeta": `{"pack":{"description":"biome override"}}`,
		"data/minecraft/worldgen/biome/" + biome + ".json": biomeJSON,
	} {
		path := filepath.Join(pack, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestPackBiomeOverrideControlsNaturalSpawning starts a server with a data
// pack whose minecraft:plains override has an empty monster list and a
// creature list of only cows, then runs natural spawning and chunk-generation
// mob spawning over plains and expects no monsters and only cows.
// The tables are process-wide, so the test is not parallel.
func TestPackBiomeOverrideControlsNaturalSpawning(t *testing.T) {
	t.Cleanup(func() {
		entity.ApplyPackBiomeSpawns(nil)
		registry.ApplyPackBiomeClimates(nil)
		registry.ApplyPackBiomeEnvAttributes(nil)
		registry.ApplyPackRegistries(nil)
	})
	cfg := servertest.SpawningTestConfig()
	cfg.LevelName = t.TempDir()
	writeBiomePack(t, cfg.LevelName, `{
		"has_precipitation": true,
		"temperature": 0.8,
		"downfall": 0.4,
		"effects": {"water_color": "#3f76e4"},
		"carvers": [],
		"features": [],
		"attributes": {
			"minecraft:gameplay/natural_mob_spawns": {
				"modifier": "overlay",
				"argument": {
					"spawns_by_category": {
						"monster": [],
						"creature": [
							{"type": "minecraft:cow", "weight": 10, "count": 4}
						]
					},
					"spawn_costs": {}
				}
			}
		}
	}`)

	srv, _ := zombieTests(t, cfg)
	srv.SetDayTime(midnight)
	for seed := int64(1); seed <= spawnPasses; seed++ {
		srv.SpawnPass(seed)
	}
	if mobs := srv.Mobs(); len(mobs) != 0 {
		t.Errorf("midnight passes spawned %d mobs in overridden plains with empty monster list, want 0", len(mobs))
	}

	layGrass(t, srv, -79, 79, -79, 79)
	srv.SetDayTime(noon)
	for seed := int64(1); seed <= creaturePasses; seed++ {
		srv.SpawnCreaturePass(seed)
	}
	mobs := srv.Mobs()
	if len(mobs) == 0 {
		t.Fatal("creature passes spawned 0 cows in overridden plains, want at least 1")
	}
	for _, m := range mobs {
		if m.Kind != "minecraft:cow" {
			t.Errorf("creature pass spawned %s in overridden plains, want only minecraft:cow", m.Kind)
		}
	}
}

// TestPackBiomeOverrideClimateFormsSnow starts a server on a flat plains world
// with a data pack that makes minecraft:plains snowy (temperature -0.5) and
// verifies that rain forms snow layers and freezes exposed water.
// The tables are process-wide, so the test is not parallel.
func TestPackBiomeOverrideClimateFormsSnow(t *testing.T) {
	t.Cleanup(func() {
		entity.ApplyPackBiomeSpawns(nil)
		registry.ApplyPackBiomeClimates(nil)
		registry.ApplyPackBiomeEnvAttributes(nil)
		registry.ApplyPackRegistries(nil)
	})
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = 2
	cfg.LevelName = t.TempDir()
	writeBiomePack(t, cfg.LevelName, `{
		"has_precipitation": true,
		"temperature": -0.5,
		"downfall": 0.5,
		"effects": {"water_color": "#3f76e4"},
		"carvers": [],
		"features": [],
		"attributes": {}
	}`)

	srv, _ := servertest.Join(t, cfg, "Frosty", servertest.OpsListing(t, "Frosty"))
	servertest.AwaitChunksSettled(t, srv)
	srv.StopTick()
	srv.SetWeatherState(true, false, 100000, 100000, 0)
	for range 120 {
		srv.TickWeather()
	}
	servertest.SeedPhysics(t, srv, 12345)
	srv.SetGameRuleValue(world.RuleRandomTickSpeed.String(), 300)

	if !srv.SetBlock(4, 63, 4, registry.BlockWater.DefaultState()) {
		t.Fatal("setup: failed to place water block")
	}
	var snowed, froze bool
	for range 400 {
		srv.TickRandomTicks(1, world.ChunkPos{X: 0, Z: 0})
		if !froze && registry.BlockOf(srv.BlockAt(4, 63, 4)) == registry.BlockIce {
			froze = true
		}
		if !snowed {
			for x := int32(0); x < 16 && !snowed; x++ {
				for z := int32(0); z < 16 && !snowed; z++ {
					if registry.BlockOf(srv.BlockAt(x, 64, z)) == registry.BlockSnow {
						snowed = true
					}
				}
			}
		}
		if snowed && froze {
			break
		}
	}
	if !snowed {
		t.Error("no snow layer formed in plains overridden to temperature -0.5")
	}
	if !froze {
		t.Error("exposed water did not freeze in plains overridden to temperature -0.5")
	}
}

// packGolemYard joins one creative player on a flat world whose level holds a
// pack overriding one biome, labels two neighbouring chunks with the biomes
// and plants a snow golem in each, then runs one held tick. Chunk 0 is the
// first biome and chunk 1 the second.
func packGolemYard(t *testing.T, packBiome, biomeJSON string, yardBiomes ...string) (*server.Server, []int32) {
	t.Helper()
	t.Cleanup(func() {
		entity.ApplyPackBiomeSpawns(nil)
		registry.ApplyPackBiomeClimates(nil)
		registry.ApplyPackBiomeEnvAttributes(nil)
		registry.ApplyPackRegistries(nil)
	})
	cfg := servertest.MobTestConfig()
	cfg.GameMode = "creative"
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	cfg.LevelName = t.TempDir()
	writeNamedBiomePack(t, cfg.LevelName, packBiome, biomeJSON)
	srv, c := servertest.Join(t, cfg, "Builder")
	c.Settle()
	servertest.HoldTicks(t, srv)
	ids := make([]int32, len(yardBiomes))
	for i, biome := range yardBiomes {
		x := 8 + 16*int32(i)
		srv.SetOverworldBiome(x, 8, biome)
		ids[i] = srv.SpawnMob("minecraft:snow_golem", float64(x)+0.5, 64, 8.5)
		if !srv.SetMobNoAI(ids[i]) {
			t.Fatal("the golem is not in the herd")
		}
	}
	servertest.RunTicks(t, srv, 1)
	return srv, ids
}

func expectGolemHealth(t *testing.T, srv *server.Server, id int32, where string, want float64) {
	t.Helper()
	hp, ok := srv.MobHealth(id)
	if !ok {
		t.Fatalf("golem in %s is gone", where)
	}
	if hp != want {
		t.Errorf("golem in %s has %v health, want %v", where, hp, want)
	}
}

// TestPackBiomeOverrideSnowGolemMelts: a plains override with
// gameplay/snow_golem_melts burns a golem in dry weather on the first tick,
// and an untouched meadow in the same world does not. The tables are
// process-wide, so the test is not parallel.
func TestPackBiomeOverrideSnowGolemMelts(t *testing.T) {
	const plains = `{"has_precipitation": true, "temperature": 0.8, "downfall": 0.4,
		"effects": {"water_color": "#3f76e4"}, "carvers": [], "features": [],
		"attributes": {"minecraft:gameplay/snow_golem_melts": true}}`
	srv, ids := packGolemYard(t, "plains", plains, "minecraft:plains", "minecraft:meadow")
	expectGolemHealth(t, srv, ids[0], "overridden plains", 3)
	expectGolemHealth(t, srv, ids[1], "an untouched biome", 4)
}

// TestPackBiomeOverrideOmittedSnowGolemMelts: a desert replacement without
// the built-in melt attribute spares the golem, and a plains beside it too.
func TestPackBiomeOverrideOmittedSnowGolemMelts(t *testing.T) {
	const desert = `{"has_precipitation": false, "temperature": 2.0, "downfall": 0.0,
		"effects": {"water_color": "#3f76e4"}, "carvers": [], "features": [],
		"attributes": {}}`
	srv, ids := packGolemYard(t, "desert", desert, "minecraft:desert", "minecraft:plains")
	expectGolemHealth(t, srv, ids[0], "a desert replacement", 4)
	expectGolemHealth(t, srv, ids[1], "an untouched plains", 4)
}

// TestPackBiomeOverrideClearedOnUnpackedStart: a server started on a world
// with no pack entries does not keep the previous server's biome modifiers.
func TestPackBiomeOverrideClearedOnUnpackedStart(t *testing.T) {
	const plains = `{"has_precipitation": true, "temperature": 0.8, "downfall": 0.4,
		"effects": {"water_color": "#3f76e4"}, "carvers": [], "features": [],
		"attributes": {"minecraft:gameplay/snow_golem_melts": true}}`
	packGolemYard(t, "plains", plains, "minecraft:plains")
	cfg := servertest.MobTestConfig()
	cfg.GameMode = "creative"
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	cfg.LevelName = t.TempDir()
	srv, c := servertest.Join(t, cfg, "Builder")
	c.Settle()
	servertest.HoldTicks(t, srv)
	srv.SetOverworldBiome(8, 8, "minecraft:plains")
	id := srv.SpawnMob("minecraft:snow_golem", 8.5, 64, 8.5)
	if !srv.SetMobNoAI(id) {
		t.Fatal("the golem is not in the herd")
	}
	servertest.RunTicks(t, srv, 1)
	expectGolemHealth(t, srv, id, "unpacked plains", 4)
}
