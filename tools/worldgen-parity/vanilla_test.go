package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCacheConfigDatapackFiles(t *testing.T) {
	const (
		packMeta = "pack.mcmeta"
		tag      = "data/minecraft/tags/block/stone_ore_replaceables.json"
		otherTag = "data/minecraft/tags/block/deepslate_ore_replaceables.json"
		stone    = `{"replace":true,"values":["minecraft:stone"]}`
		empty    = `{"replace":true,"values":[]}`
	)
	cacheDir := t.TempDir()
	pack := filepath.Join(t.TempDir(), "terrain")
	write := func(rel, contents string) {
		t.Helper()
		path := filepath.Join(pack, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(packMeta, `{"pack":{"description":"terrain"}}`)
	write(tag, stone)
	stored := cacheConfig{Version: "26.3"}
	if err := stored.loadDatapacks([]string{pack}); err != nil {
		t.Fatal(err)
	}
	d := dimensions["overworld"]
	entry := filepath.Join(cacheDir, "entry")
	if err := os.Mkdir(entry, 0755); err != nil {
		t.Fatal(err)
	}
	meta := cacheMeta{cacheConfig: stored, Dimension: d.Name, Seed: 0, Range: chunkRange{-4, -4, 3, 3}, Order: cacheOrderFor(d), Lighting: cacheLighting}
	data, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(entry, "meta.json"), data, 0644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		change func(string) error
	}{
		{name: "unchanged"},
		{name: "edit", change: func(dir string) error {
			return os.WriteFile(filepath.Join(dir, tag), []byte(empty), 0644)
		}},
		{name: "add", change: func(dir string) error {
			return os.WriteFile(filepath.Join(dir, otherTag), []byte(stone), 0644)
		}},
		{name: "delete", change: func(dir string) error {
			return os.Remove(filepath.Join(dir, tag))
		}},
		{name: "rename", change: func(dir string) error {
			return os.Rename(filepath.Join(dir, tag), filepath.Join(dir, otherTag))
		}},
		{name: "edit pack metadata", change: func(dir string) error {
			return os.WriteFile(filepath.Join(dir, packMeta), []byte(`{"pack":{"description":"changed"}}`), 0644)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copied := filepath.Join(t.TempDir(), "terrain")
			if err := os.CopyFS(copied, os.DirFS(pack)); err != nil {
				t.Fatal(err)
			}
			want := entry
			if tc.change != nil {
				want = ""
				if err := tc.change(copied); err != nil {
					t.Fatal(err)
				}
			}
			requested := cacheConfig{Version: "26.3"}
			if err := requested.loadDatapacks([]string{copied}); err != nil {
				t.Fatal(err)
			}
			got := findCached(cacheDir, d, 0, chunkRange{-2, -2, 1, 1}, requested, false)
			if got != want {
				t.Errorf("cache = %q, want %q", got, want)
			}
			if (requested.suffix() == stored.suffix()) != (want == entry) {
				t.Errorf("requested suffix %q and stored suffix %q disagree with wanted cache %q", requested.suffix(), stored.suffix(), want)
			}
			if tc.change != nil {
				if err := copyDatapacks(t.TempDir(), []string{copied}, stored); err == nil {
					t.Error("copied pack was accepted under its original cache configuration")
				}
			}
		})
	}

	t.Run("unreadable resource", func(t *testing.T) {
		path := filepath.Join(pack, tag)
		if err := os.Chmod(path, 0000); err != nil {
			t.Fatal(err)
		}
		if _, err := os.ReadFile(path); err == nil {
			t.Skip("filesystem permissions do not prevent reads")
		}
		requested := cacheConfig{Version: "26.3"}
		if err := requested.loadDatapacks([]string{pack}); !errors.Is(err, fs.ErrPermission) {
			t.Fatalf("load pack = %v, want a resource read permission error", err)
		}
	})
}

func TestCacheConfig(t *testing.T) {
	for _, tc := range []struct {
		name      string
		stored    cacheConfig
		requested cacheConfig
		match     bool
	}{
		{"no version", cacheConfig{}, cacheConfig{Version: "26.3"}, false},
		{"legacy pack-free", cacheConfig{Version: "26.3"}, cacheConfig{Version: "26.3"}, true},
		{"legacy named pack", cacheConfig{Version: "26.3", Datapacks: []string{"terrain"}}, cacheConfig{Version: "26.3", Datapacks: []string{"terrain"}}, false},
		{"legacy named pack with current request", cacheConfig{Version: "26.3", Datapacks: []string{"terrain"}}, cacheConfig{Version: "26.3", Datapacks: []string{"terrain"}, DatapackDigests: []string{"abc"}}, false},
		{"reordered packs", cacheConfig{Version: "26.3", Datapacks: []string{"terrain", "extra"}, DatapackDigests: []string{"abc", "def"}}, cacheConfig{Version: "26.3", Datapacks: []string{"extra", "terrain"}, DatapackDigests: []string{"def", "abc"}}, false},
		{"level type", cacheConfig{Version: "26.3", LevelType: levelTypeID("AMPLIFIED")}, cacheConfig{Version: "26.3"}, false},
		{"generator settings", cacheConfig{Version: "26.3", LevelType: "minecraft:flat", GeneratorSettings: `{"layers":[]}`}, cacheConfig{Version: "26.3", LevelType: "minecraft:flat"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			entry := filepath.Join(dir, "entry")
			if err := os.Mkdir(entry, 0755); err != nil {
				t.Fatal(err)
			}
			meta := cacheMeta{cacheConfig: tc.stored, Dimension: "the_nether", Seed: 0, Range: chunkRange{-4, -4, 3, 3}, Order: cacheOrder}
			data, err := json.Marshal(meta)
			if err != nil {
				t.Fatal(err)
			}
			if tc.stored.Version == "" { // Exercise an actual old meta.json with no version key.
				data = []byte(`{"dimension":"the_nether","seed":0,"range":{"x0":-4,"z0":-4,"x1":3,"z1":3},"order":"server-start"}`)
			}
			if err := os.WriteFile(filepath.Join(entry, "meta.json"), data, 0644); err != nil {
				t.Fatal(err)
			}
			got := findCached(dir, dimensions["the_nether"], 0, chunkRange{-2, -2, 1, 1}, tc.requested, false)
			if (got != "") != tc.match {
				t.Fatalf("cache = %q, want match %v", got, tc.match)
			}
			if got := findCached(dir, dimensions["the_nether"], 0, chunkRange{-5, -5, 1, 1}, tc.requested, false); got != "" {
				t.Fatal("accepted incomplete range")
			}
		})
	}
	if got := (cacheConfig{Version: "26.3"}).suffix(); got != "_68259a82f53ed246" {
		t.Fatalf("pack-free suffix = %q, want legacy suffix _68259a82f53ed246", got)
	}
	seen := map[string]bool{}
	for _, c := range []cacheConfig{{Version: "26.3"}, {Version: "26.3", Datapacks: []string{"terrain"}}, {Version: "26.3", Datapacks: []string{"carved"}}, {Version: "26.3", NoStructures: true}, {Version: "26.3", LevelType: "minecraft:amplified"}, {Version: "26.3", LevelType: "minecraft:large_biomes"}, {Version: "26.3", LevelType: "minecraft:flat"}, {Version: "26.3", LevelType: "minecraft:flat", GeneratorSettings: `{"layers":[]}`}} {
		suffix := c.suffix()
		if seen[suffix] {
			t.Fatalf("cache path collision for %+v", c)
		}
		seen[suffix] = true
	}
}

func TestDatapackCopy(t *testing.T) {
	paths := []string{"datapacks/nether-no-features", "datapacks/nether-no-features-carvers-kept"}
	worldDir := t.TempDir()
	var config cacheConfig
	if err := config.loadDatapacks(paths); err != nil {
		t.Fatal(err)
	}
	if err := copyDatapacks(worldDir, paths, config); err != nil {
		t.Fatal(err)
	}
	for i, path := range paths {
		for _, biome := range []string{"nether_wastes", "soul_sand_valley", "crimson_forest", "warped_forest", "basalt_deltas"} {
			rel := filepath.Join("data", "minecraft", "worldgen", "biome", biome+".json")
			want, err := os.ReadFile(filepath.Join(path, rel))
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(worldDir, "datapacks", filepath.Base(path), rel))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, want) {
				t.Fatal("copy changed biome")
			}
			var data struct {
				Features []any
				Carvers  any
			}
			if err := json.Unmarshal(got, &data); err != nil {
				t.Fatal(err)
			}
			if data.Features == nil || len(data.Features) != 0 {
				t.Fatal("features not emptied")
			}
			if i == 0 {
				if carvers, ok := data.Carvers.([]any); !ok || len(carvers) != 0 {
					t.Fatal("carvers not emptied")
				}
			} else if data.Carvers != "minecraft:nether_cave" {
				t.Fatal("carvers not preserved")
			}
		}
	}
	for _, paths := range [][]string{{"missing"}, {paths[0], paths[0]}} {
		if _, err := datapackNames(paths); err == nil {
			t.Fatalf("accepted %v", paths)
		}
	}
}

func TestCacheRequiresLightTimeline(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "entry")
	if err := os.Mkdir(entry, 0755); err != nil {
		t.Fatal(err)
	}
	for _, version := range []int{0, 1, cacheLighting} {
		meta := cacheMeta{Version: "26.3", Dimension: "overworld", Seed: 0, Range: chunkRange{-4, -4, 3, 3}, Order: cacheOrderFor(dimensions["overworld"]), Lighting: version}
		data, err := json.Marshal(meta)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(entry, "meta.json"), data, 0644); err != nil {
			t.Fatal(err)
		}
		got := findCached(dir, dimensions["overworld"], 0, chunkRange{-2, -2, 1, 1}, meta.cacheConfig, false)
		if (got != "") != (version == cacheLighting) {
			t.Fatalf("lighting %d: cache=%q", version, got)
		}
	}
}
