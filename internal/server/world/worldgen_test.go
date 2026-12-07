package world

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestNewWorldWritesWhatVanillaNeedsToOpenIt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		gen  Generator
		kind string
		seed int64
	}{
		{"flat", NewFlatGenerator(), "minecraft:flat", 0},
		{"normal", NewOverworldGenerator(12345), "minecraft:noise", 12345},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			w, _ := NewWorld(dir, tc.gen)
			w.SetDifficulty(DifficultyHard)
			w.Save()
			w.Close()

			raw, err := LoadLevel(dir)
			if err != nil {
				t.Fatal(err)
			}
			data := raw.raw
			if v, _ := nbt.Get[nbt.Int](data, "DataVersion"); v != dataVersion {
				t.Errorf("DataVersion = %d, want %d", v, dataVersion)
			}
			if v, _ := nbt.Get[nbt.Int](data, "version"); v != levelStorageVersion {
				t.Errorf("version = %d, want %d", v, levelStorageVersion)
			}
			version, _ := nbt.Get[nbt.Compound](data, "Version")
			if id, _ := nbt.Get[nbt.Int](version, "Id"); id != dataVersion {
				t.Errorf("Version.Id = %d, want %d", id, dataVersion)
			}
			if series, _ := nbt.Get[nbt.String](version, "Series"); series != "main" {
				t.Errorf("Version.Series = %q, want main", series)
			}
			spawn, _ := nbt.Get[nbt.Compound](data, "spawn")
			pos, _ := nbt.Get[nbt.IntArray](spawn, "pos")
			if want := (nbt.IntArray{raw.Spawn.X, raw.Spawn.Y, raw.Spawn.Z}); len(pos) != 3 || pos[0] != want[0] || pos[1] != want[1] || pos[2] != want[2] {
				t.Errorf("spawn.pos = %v, want %v", pos, want)
			}
			settings, _ := nbt.Get[nbt.Compound](data, "difficulty_settings")
			if d, _ := nbt.Get[nbt.String](settings, "difficulty"); d != "hard" {
				t.Errorf("difficulty_settings.difficulty = %q, want hard", d)
			}

			gen, err := readSavedData(dir, worldGenFile)
			if err != nil {
				t.Fatal(err)
			}
			if seed, _ := nbt.Get[nbt.Long](gen, "seed"); int64(seed) != tc.seed {
				t.Errorf("seed = %d, want %d", seed, tc.seed)
			}
			dims, _ := nbt.Get[nbt.Compound](gen, "dimensions")
			for name, kind := range map[string]string{DimensionName: tc.kind, NetherName: "minecraft:noise", EndName: "minecraft:noise"} {
				dim, _ := nbt.Get[nbt.Compound](dims, name)
				generator, _ := nbt.Get[nbt.Compound](dim, "generator")
				if got, _ := nbt.Get[nbt.String](generator, "type"); string(got) != kind {
					t.Errorf("%s generator = %q, want %q", name, got, kind)
				}
			}
			cfg := storedGenerator(dir)
			wantFlat := tc.kind == levelTypeFlat
			if cfg.levelType == "" || (cfg.levelType == levelTypeFlat) != wantFlat || (cfg.flat != nil) != wantFlat {
				t.Errorf("storedGenerator = %+v, want %s", cfg, tc.kind)
			}
		})
	}
}

func TestAWorldKeepsTheSeedVanillaStores(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeLevelDat(t, dir, nbt.Compound{
		"DataVersion": nbt.Int(dataVersion),
		"spawn": nbt.Compound{
			"dimension": nbt.String(DimensionName),
			"pos":       nbt.IntArray{96, 136, -32},
		},
		"difficulty_settings": nbt.Compound{
			"difficulty": nbt.String("normal"), "hardcore": nbt.Byte(0), "locked": nbt.Byte(1),
		},
	})
	if err := writeSavedData(dir, worldGenFile, worldGenSettings(12345, presetNormal)); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, worldGenFile))
	if err != nil {
		t.Fatal(err)
	}

	w, _ := NewWorld(dir, &OverworldGenerator{deferred: true})
	if !w.HasSeed() || w.SeedValue() != 12345 {
		t.Errorf("seed = %d (%v), want 12345 from world_gen_settings.dat", w.SeedValue(), w.HasSeed())
	}
	if got := w.Spawn(); got != (SpawnPos{X: 96, Y: 136, Z: -32}) {
		t.Errorf("spawn = %+v, want the spawn compound's", got)
	}
	if w.Difficulty() != DifficultyNormal || !w.DifficultyLocked() {
		t.Errorf("difficulty = %d locked %v, want normal and locked", w.Difficulty(), w.DifficultyLocked())
	}
	w.Save()
	w.Close()
	after, err := os.ReadFile(filepath.Join(dir, worldGenFile))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Error("the save rewrote an existing world_gen_settings.dat")
	}
	if cfg := storedGenerator(dir); cfg.levelType != "minecraft:normal" {
		t.Errorf("storedGenerator = %+v, want minecraft:normal", cfg)
	}
}

func TestAnOlderWorldIsLeftToVanillasUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	amplified := worldGenSettings(12345, presetNormal)
	dims, _ := nbt.Get[nbt.Compound](amplified, "dimensions")
	overworld, _ := nbt.Get[nbt.Compound](dims, DimensionName)
	generator, _ := nbt.Get[nbt.Compound](overworld, "generator")
	generator["settings"] = nbt.String("minecraft:amplified")
	amplified["generate_features"] = nbt.Byte(0)
	delete(amplified, "generate_structures")
	writeLevelDat(t, dir, nbt.Compound{
		"DataVersion":      nbt.Int(4671),
		"version":          nbt.Int(levelStorageVersion),
		"Version":          nbt.Compound{"Id": nbt.Int(4671), "Name": nbt.String("1.21.11")},
		"WorldGenSettings": amplified,
		"GameRules":        nbt.Compound{"minecraft:keep_inventory": nbt.Byte(1)},
		"SpawnX":           nbt.Int(5), "SpawnY": nbt.Int(80), "SpawnZ": nbt.Int(5),
	})
	if cfg := storedGenerator(dir); cfg.levelType != "minecraft:amplified" {
		t.Errorf("storedGenerator = %+v, want minecraft:amplified from WorldGenSettings", cfg)
	}

	w, _ := NewWorld(dir, &OverworldGenerator{deferred: true})
	if w.SeedValue() != 12345 {
		t.Errorf("seed = %d, want 12345 from WorldGenSettings", w.SeedValue())
	}
	w.Save()
	w.Close()

	if _, err := os.Stat(filepath.Join(dir, worldGenFile)); err == nil {
		t.Error("a world_gen_settings.dat was written for a world vanilla has yet to upgrade")
	}
	level, err := LoadLevel(dir)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := nbt.Get[nbt.Int](level.raw, "DataVersion"); v != 4671 {
		t.Errorf("DataVersion = %d, want the world's own 4671", v)
	}
	version, _ := nbt.Get[nbt.Compound](level.raw, "Version")
	if id, _ := nbt.Get[nbt.Int](version, "Id"); id != 4671 {
		t.Errorf("Version.Id = %d, want 4671", id)
	}
	settings, _ := nbt.Get[nbt.Compound](level.raw, "WorldGenSettings")
	generator, _ = overworldGenerator(settings)
	if kind, _ := nbt.Get[nbt.String](generator, "type"); kind != "minecraft:noise" {
		t.Errorf("WorldGenSettings lost its overworld generator: %q", kind)
	}
	rules, _ := nbt.Get[nbt.Compound](level.raw, "GameRules")
	if v, _ := nbt.Get[nbt.Byte](rules, "minecraft:keep_inventory"); v != 1 {
		t.Error("the level.dat's own game rules were not kept")
	}
	if _, ok := nbt.Get[nbt.Compound](level.raw, "spawn"); ok {
		t.Error("a 26.2 spawn compound was added to a level.dat vanilla has yet to upgrade")
	}
}

// TestFlatWorldSeedIsSettledAndPersisted checks the seed path for a flat
// world: a level-seed is parsed and saved, a text seed is hashed the way Java
// hashes, and a restart keeps the world's saved seed over a new level-seed.
// The flat generator's terrain ignores the seed, but slime chunks, structures
// and mob variants read it.
func TestFlatWorldSeedIsSettledAndPersisted(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		spec string
		want int64
	}{
		{"12345", 12345},
		{"hello", 99162322},
	} {
		t.Run(tc.spec, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			w, _ := NewWorld(dir, NewGenerator(dir, "minecraft:flat", tc.spec, "{}"))
			if !w.HasSeed() || w.SeedValue() != tc.want {
				t.Fatalf("seed = %d (%v), want %d", w.SeedValue(), w.HasSeed(), tc.want)
			}
			level, err := LoadLevel(dir)
			if err != nil {
				t.Fatal(err)
			}
			if !level.HasSeed || level.Seed != tc.want {
				t.Errorf("level.dat seed = %d (%v), want %d", level.Seed, level.HasSeed, tc.want)
			}
			gen, err := readSavedData(dir, worldGenFile)
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := nbt.Get[nbt.Long](gen, "seed"); int64(got) != tc.want {
				t.Errorf("world_gen_settings seed = %d, want %d", got, tc.want)
			}
			w.Close()

			// A restart at a different configured seed keeps the world's own.
			again, _ := NewWorld(dir, NewGenerator(dir, "minecraft:flat", "999999", "{}"))
			defer again.Close()
			if again.SeedValue() != tc.want {
				t.Errorf("seed after restart = %d, want the saved %d", again.SeedValue(), tc.want)
			}
		})
	}
}

// TestDisabledStructuresReachTheNewWorldFile checks that generate-structures
// off writes generate_structures=false into a new overworld's
// world_gen_settings.dat, and that the default writes true.
func TestDisabledStructuresReachTheNewWorldFile(t *testing.T) {
	t.Parallel()
	for _, disable := range []bool{false, true} {
		dir := t.TempDir()
		// Seed 0 has dry ground at the origin; the assertion only reads settings.
		g := NewOverworldGenerator(0)
		if disable {
			g.DisableStructures()
		}
		w, err := NewWorld(dir, g)
		if err != nil {
			t.Fatal(err)
		}
		w.Close()
		settings, err := readSavedData(dir, worldGenFile)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := nbt.Get[nbt.Byte](settings, "generate_structures")
		if want := nbt.Byte(boolByte(!disable)); got != want {
			t.Errorf("disable=%v: generate_structures = %d, want %d", disable, got, want)
		}
	}
}

func TestASingleBiomeWorldReopensAsItsPreset(t *testing.T) {
	t.Parallel()
	reopen := func(t *testing.T, dir, seed, biome string, noise overworldPreset) {
		t.Helper()
		w, err := NewWorld(dir, NewGenerator(dir, levelTypeNormal, seed, "{}"))
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		g, ok := w.gen.(*OverworldGenerator)
		if !ok {
			t.Fatalf("reopened generator = %T, want an overworld", w.gen)
		}
		if got := g.PossibleBiomes(); len(got) != 1 || got[0] != biome {
			t.Errorf("reopened world has %d possible biomes, want only %s", len(got), biome)
		}
		if got := g.terrainPreset(); got != noise {
			t.Errorf("reopened terrain = %s, want %s", got.settings(), noise.settings())
		}
		if got := g.NewBiomeProbe()(1000, 0, -1000); got != biome {
			t.Errorf("biome at (1000, 0, -1000) = %s, want %s", got, biome)
		}
	}
	for _, tc := range []struct {
		name  string
		biome string
		noise overworldPreset
		seed  string
	}{
		{"plains", "minecraft:plains", presetNormal, ""},
		{"desert", "minecraft:desert", presetNormal, "1"},
		{"amplified", "minecraft:desert", presetAmplified, ""},
		{"large_biomes", "minecraft:desert", presetLargeBiomes, "2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeLevelDat(t, dir, nbt.Compound{"DataVersion": nbt.Int(dataVersion), "RandomSeed": nbt.Long(1)})
			want := nbt.Compound{
				"type": nbt.String("minecraft:noise"), "settings": nbt.String(tc.noise.settings()),
				"biome_source": nbt.Compound{"type": nbt.String("minecraft:fixed"), "biome": nbt.String(tc.biome)},
			}
			var g Generator
			if tc.biome == "minecraft:plains" {
				g = NewOverworldGeneratorFor(levelTypeSingleBiome, 1)
			} else {
				var err error
				g, err = StemGenerator(want, overworldShapeForTest(t), 1, true)
				if err != nil {
					t.Fatal(err)
				}
			}
			w, err := NewWorld(dir, g)
			if err != nil {
				t.Fatal(err)
			}
			w.Save()
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			settings, err := readSavedData(dir, worldGenFile)
			if err != nil {
				t.Fatal(err)
			}
			gen, _ := overworldGenerator(settings)
			if !nbt.Equal(gen, want) {
				t.Fatalf("saved generator = %v, want %v", gen, want)
			}
			reopen(t, dir, tc.seed, tc.biome, tc.noise)
		})
	}
	for _, tc := range []struct {
		name    string
		version int32
		options nbt.Tag
		biome   string
	}{
		{"buffet", 2230, nbt.Compound{"biome_source": nbt.Compound{
			"type": nbt.String("minecraft:fixed"), "options": nbt.Compound{"biomes": nbt.List{
				Elem: nbt.TypeString, Items: []nbt.Tag{nbt.String("minecraft:desert"), nbt.String("minecraft:plains")},
			}},
		}}, "minecraft:desert"},
		{"buffet_json", 1502, nbt.String(`{"biome_source":{"type":"minecraft:fixed","options":{"biomes":["minecraft:mountains"]}}}`), "minecraft:windswept_hills"},
		{"buffet_defaults", 2230, nbt.Compound{}, "minecraft:ocean"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeLevelDat(t, dir, nbt.Compound{
				"DataVersion": nbt.Int(tc.version), "RandomSeed": nbt.Long(1),
				"generatorName": nbt.String("buffet"), "generatorOptions": tc.options,
			})
			reopen(t, dir, "", tc.biome, presetNormal)
		})
	}
}

func TestStoredGeneratorReadsAPre116GeneratorName(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"amplified": levelTypeAmplified, "largeBiomes": levelTypeLargeBiomes, "flat": levelTypeFlat,
		"debug_all_block_states": levelTypeDebug, "default": levelTypeNormal, "default_1_1": levelTypeNormal,
		"customized": levelTypeNormal,
	} {
		dir := t.TempDir()
		writeLevelDat(t, dir, nbt.Compound{"generatorName": nbt.String(name), "DataVersion": nbt.Int(2230)})
		got := storedGenerator(dir)
		if got.levelType != want || (want == levelTypeFlat) != (got.flat != nil) {
			t.Errorf("%s: storedGenerator = %+v, want %q", name, got, want)
		}
	}
}

func TestAPre118FlatWorldKeepsItsGroundAtY0(t *testing.T) {
	t.Parallel()
	raised := func(t *testing.T, flat *FlatGenerator) bool {
		t.Helper()
		if flat == nil || len(flat.layers) == 0 {
			t.Fatalf("flat generator = %v", flat)
		}
		return flat.layers[0] == flatLayer{state: registry.BlockAir.DefaultState(), height: 64}
	}
	for _, tc := range []struct {
		version int32
		flag    nbt.Tag
		want    bool
	}{
		{2586, nil, true}, {2692, nil, true}, {2700, nil, false}, {2724, nil, true},
		{2826, nil, false}, {2832, nil, false}, {2586, nbt.Byte(1), false}, {2724, nbt.Byte(0), true},
		{2860, nbt.Byte(0), false}, {0, nil, false},
	} {
		settings := nbt.Compound{"seed": nbt.Long(1), "dimensions": nbt.Compound{DimensionName: nbt.Compound{
			"generator": nbt.Compound{"type": nbt.String("minecraft:flat"), "settings": nbt.Compound{
				"biome": nbt.String("minecraft:plains"),
				"layers": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
					nbt.Compound{"block": nbt.String("minecraft:bedrock"), "height": nbt.Int(1)},
				}},
			}},
		}}}
		if tc.flag != nil {
			settings["has_increased_height_already"] = tc.flag
		}
		level := nbt.Compound{"WorldGenSettings": settings}
		if tc.version != 0 {
			level["DataVersion"] = nbt.Int(tc.version)
		}
		dir := t.TempDir()
		writeLevelDat(t, dir, level)
		flat := storedGenerator(dir).flat
		if got := raised(t, flat); got != tc.want {
			t.Errorf("DataVersion %d, flag %v: raised = %v, want %v", tc.version, tc.flag, got, tc.want)
		}
	}
	dir := t.TempDir()
	writeLevelDat(t, dir, nbt.Compound{"generatorName": nbt.String("flat"), "DataVersion": nbt.Int(2230)})
	if flat := storedGenerator(dir).flat; !raised(t, flat) || len(flat.layers) != 4 {
		t.Errorf("1.15 default flat layers = %v, want 64 air under the default preset", flat.layers)
	}
}
