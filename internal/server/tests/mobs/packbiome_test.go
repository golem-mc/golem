package mobs

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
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
	writeBiomePackFiles(t, levelDir, map[string]string{
		"data/minecraft/worldgen/biome/" + biome + ".json": biomeJSON,
	})
}

func writeBiomePackFiles(t *testing.T, levelDir string, files map[string]string) {
	t.Helper()
	pack := filepath.Join(levelDir, "datapacks", "biome_override")
	files["pack.mcmeta"] = `{"pack":{"description":"biome override"}}`
	for file, body := range files {
		path := filepath.Join(pack, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// vanilla: Cat.CatRelaxOnOwnerGoal.stop
func TestCatGiftBiome(t *testing.T) {
	// Startup publishes process-wide biome tables.
	t.Cleanup(func() {
		entity.ApplyPackBiomeSpawns(nil)
		registry.ApplyPackBiomeClimates(nil)
		registry.ApplyPackBiomeEnvAttributes(nil)
		registry.ApplyPackRegistries(nil)
	})
	const biomeJSON = `{
		"has_precipitation": true, "temperature": 0.8, "downfall": 0.4,
		"effects": {"water_color": "#3f76e4"}, "carvers": [], "features": [],
		"attributes": {"minecraft:gameplay/cat_waking_up_gift_chance": %d}
	}`
	pack := map[string]string{
		"data/minecraft/worldgen/biome/plains.json": fmt.Sprintf(biomeJSON, 0),
		"data/minecraft/worldgen/biome/meadow.json": fmt.Sprintf(biomeJSON, 1),
		"data/minecraft/timeline/day.json": `{
			"clock": "minecraft:overworld",
			"tracks": {"minecraft:gameplay/sky_light_level": {"keyframes": [{"ticks": 0, "value": 4.0}]}}
		}`,
	}

	for _, tc := range []struct {
		biome string
		x     int32
		gifts int
	}{
		{"minecraft:plains", 12, 0},
		{"minecraft:meadow", 20, 1},
	} {
		t.Run(tc.biome, func(t *testing.T) {
			cfg := servertest.MobTestConfig()
			cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
			cfg.LevelName = t.TempDir()
			writeBiomePackFiles(t, cfg.LevelName, pack)
			const owner = "Sleeper"
			srv, c := servertest.Join(t, cfg, owner, servertest.NoTimeSync)
			servertest.HoldTicks(t, srv)
			srv.SetGameRule(world.RuleAdvanceTime.String(), false)
			srv.SetGameRule(world.RuleSpawnMobs.String(), false)

			const y, z = 64, 4
			head, foot := tc.x, tc.x+1
			srv.SetOverworldBiome(12, z, "minecraft:plains")
			srv.SetOverworldBiome(20, z, "minecraft:meadow")
			if !srv.SetBlock(head, y, z, servertest.BedStateName("red", "head", "west")) ||
				!srv.SetBlock(foot, y, z, servertest.BedStateName("red", "foot", "west")) {
				t.Fatal("could not place the bed")
			}
			c.MoveTo(float64(head)+0.5, y, z+1.5, 0, 0)
			c.Settle()
			cat := srv.SpawnMob("minecraft:cat", float64(foot)+0.5, y+9.0/16, z+0.5)
			if !srv.SetMobOwner(cat, protocol.OfflineUUID(owner)) {
				t.Fatal("could not tame the cat")
			}
			c.UseBlock(head, y, z)
			c.Settle()
			if !srv.Sleeping(owner) {
				t.Fatalf("the owner at %+v did not fall asleep", srv.PlayerPosition(owner))
			}
			servertest.RunTicks(t, srv, 100)
			if got := srv.SleepTicks(owner); got != 100 {
				t.Fatalf("sleep timer before waking = %d, want 100", got)
			}
			x, catY, catZ, ok := srv.MobPos(cat)
			if !ok || !catState(t, srv, cat).Lying || srv.OverworldNoiseBiomeAt(int32(x), int32(catY), int32(catZ)) != tc.biome {
				t.Fatalf("cat did not settle on the bed in %s at (%g, %g, %g)", tc.biome, x, catY, catZ)
			}

			var gifts int
			c.ReadTicks(srv, 4, func(id int32, data []byte) bool {
				if id == protocol.IDPlaySpawnEntity && servertest.ParseItemSpawn(data).EntityID != 0 {
					gifts++
				}
				return false
			})
			if srv.Sleeping(owner) {
				t.Fatal("owner did not wake after the night passed")
			}
			if gifts != tc.gifts {
				t.Errorf("morning gifts = %d, want %d", gifts, tc.gifts)
			}
		})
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
// pack overriding the given biomes (name to JSON), labels neighbouring chunks
// with the yard biomes and plants a snow golem in each, then runs one held
// tick. Golem i stands in chunk i.
func packGolemYard(t *testing.T, overrides map[string]string, yardBiomes ...string) (*server.Server, []int32) {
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
	for biome, biomeJSON := range overrides {
		writeNamedBiomePack(t, cfg.LevelName, biome, biomeJSON)
	}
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
// gameplay/snow_golem_melts burns a golem in dry weather on the first tick; a
// desert replacement without the built-in melt attribute and an untouched
// meadow in the same world do not. A server started afterwards on an unpacked
// world does not keep the plains modifier. The tables are process-wide, so
// the test is not parallel.
func TestPackBiomeOverrideSnowGolemMelts(t *testing.T) {
	const plains = `{"has_precipitation": true, "temperature": 0.8, "downfall": 0.4,
		"effects": {"water_color": "#3f76e4"}, "carvers": [], "features": [],
		"attributes": {"minecraft:gameplay/snow_golem_melts": true}}`
	const desert = `{"has_precipitation": false, "temperature": 2.0, "downfall": 0.0,
		"effects": {"water_color": "#3f76e4"}, "carvers": [], "features": [],
		"attributes": {}}`
	srv, ids := packGolemYard(t, map[string]string{"plains": plains, "desert": desert},
		"minecraft:plains", "minecraft:desert", "minecraft:meadow")
	expectGolemHealth(t, srv, ids[0], "overridden plains", 3)
	expectGolemHealth(t, srv, ids[1], "a desert replacement", 4)
	expectGolemHealth(t, srv, ids[2], "an untouched biome", 4)
	srv.Shutdown()

	// The registry cleanup stays on the outer test: startup itself must clear
	// the snapshot.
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

// vanilla: Mob.isSunBurnTick, AbstractPiglin.isConverting, Hoglin.isConverting
func TestBiomeMobEnvironment(t *testing.T) {
	// Startup publishes process-wide biome tables.
	t.Cleanup(func() {
		entity.ApplyPackBiomeSpawns(nil)
		registry.ApplyPackBiomeClimates(nil)
		registry.ApplyPackBiomeEnvAttributes(nil)
		registry.ApplyPackRegistries(nil)
	})
	cfg := servertest.MobTestConfig()
	cfg.GameMode = "creative"
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	cfg.LevelSeed = "1"
	cfg.LevelName = t.TempDir()
	writeBiomePackFiles(t, cfg.LevelName, map[string]string{
		"data/test/dimension/yard.json": `{
			"type": "test:yard",
			"generator": {"type": "minecraft:flat", "settings": {
				"biome": "minecraft:plains", "layers": [{"block": "minecraft:stone", "height": 128}]
			}}
		}`,
		"data/test/dimension_type/yard.json": `{
			"ambient_light": 0.0, "coordinate_scale": 1.0,
			"default_clock": "minecraft:overworld",
			"has_ceiling": false, "has_skylight": true,
			"height": 384, "logical_height": 384, "min_y": -64,
			"infiniburn": "#minecraft:infiniburn_overworld",
			"monster_spawn_block_light_limit": 0, "monster_spawn_light_level": 0,
			"timelines": [],
			"attributes": {
				"minecraft:gameplay/monsters_burn": true,
				"minecraft:gameplay/piglins_zombify": true
			}
		}`,
		"data/minecraft/worldgen/biome/plains.json": `{
			"has_precipitation": true, "temperature": 0.8, "downfall": 0.4,
			"effects": {"water_color": "#3f76e4"}, "carvers": [], "features": [],
			"attributes": {
				"minecraft:gameplay/monsters_burn": false,
				"minecraft:gameplay/piglins_zombify": false
			}
		}`,
	})

	const dimension = "test:yard"
	srv, c := servertest.Join(t, cfg, "Observer", servertest.OpsListing(t, "Observer"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand("execute in " + dimension + " run tp @s 0.5 64 0.5")
	c.ExpectWithinTicks(srv, 200, protocol.IDPlayRespawn)
	servertest.AwaitChunksSettled(t, srv)
	servertest.UntilTicks(t, srv, 200, "both biome pens' chunks", func() bool {
		return srv.ChunkLoadedInDimension(dimension, 12, 8) && srv.ChunkLoadedInDimension(dimension, 20, 8)
	})
	c.ChatCommand("weather clear")
	c.ChatCommand("fillbiome 16 64 0 31 67 15 minecraft:meadow")
	if !c.ReadTicks(srv, 0, func(id int32, data []byte) bool {
		if id != protocol.IDPlaySystemChat {
			return false
		}
		msg, ok := protocol.ReadText(protocol.NewReader(data))
		return ok && msg.Translate == "commands.fillbiome.success.count"
	}) {
		t.Fatal("the control biome was not painted")
	}

	const zombie = "minecraft:zombie"
	const piglin = "minecraft:piglin"
	const zombifiedPiglin = "minecraft:zombified_piglin"
	var zombies [2]int32
	var protected []int32
	for i, x := range []int{12, 20} {
		for j, kind := range []string{zombie, piglin, hoglin} {
			// Keep the mobs in their biomes without disabling their conversion AI.
			z := 2 + j*5
			c.ChatCommand(fmt.Sprintf("fill %d 64 %d %d 65 %d minecraft:stone", x-1, z-1, x+1, z+1))
			c.ChatCommand(fmt.Sprintf("fill %d 64 %d %d 65 %d minecraft:air", x, z, x, z))
			c.Settle()
			id := srv.SpawnMobInDimension(kind, dimension, float64(x)+0.5, 64, float64(z)+0.5)
			if kind == zombie {
				zombies[i] = id
			}
			if i == 0 {
				protected = append(protected, id)
			}
		}
	}
	c.ChatCommand("item replace entity @e[type=zombie] armor.head with minecraft:air")
	c.Settle()

	var burned [2]bool
	recordFire := func(id int32, data []byte) bool {
		if id == protocol.IDPlayEntityMetadata {
			for i, zombie := range zombies {
				if protocol.NewReader(data).ReadVarInt() == zombie {
					m := servertest.ReadZombieMetadata(c, data)
					burned[i] = burned[i] || m.HasFire && m.OnFire
				}
			}
		}
		return false
	}
	c.ReadTicks(srv, 300, recordFire)
	if mobKindCount(srv, hoglin) != 2 || mobKindCount(srv, piglin) != 2 {
		t.Fatal("a hoglin or piglin converted before tick 301")
	}
	c.ReadTicks(srv, 1, recordFire)
	if burned[0] {
		t.Error("zombie in the protected biome caught fire")
	}
	if !burned[1] {
		t.Error("zombie in the control biome never caught fire")
	}
	live := make(map[int32]bool)
	for _, mob := range srv.Mobs() {
		live[mob.ID] = true
	}
	for _, id := range protected {
		if !live[id] {
			t.Errorf("protected mob %d disappeared", id)
		}
	}
	if pigs, hogs := mobKindCount(srv, zombifiedPiglin), mobKindCount(srv, zoglin); pigs != 1 || hogs != 1 {
		t.Errorf("after 301 ticks, got %d zombified piglins and %d zoglins, want one of each", pigs, hogs)
	}
}
