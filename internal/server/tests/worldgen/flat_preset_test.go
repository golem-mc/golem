package worldgen

import (
	"fmt"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestFlatLevelTypeIsTheVanillaDefaultPreset(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelType = "minecraft:flat"
	cfg.LevelName = t.TempDir()

	srv, connect := servertest.Start(t, cfg)

	name := func(x, y, z int32) string {
		n, _, ok := registry.BlockStateName(srv.LoadBlockAt(x, y, z))
		if !ok {
			return ""
		}
		return n
	}
	for _, x := range []int32{0, 5} {
		for _, at := range []struct {
			y    int32
			want string
		}{
			{-64, "minecraft:bedrock"},
			{-63, "minecraft:dirt"},
			{-62, "minecraft:dirt"},
			{-61, "minecraft:grass_block"},
			{-60, "minecraft:air"},
			{0, "minecraft:air"},
		} {
			if got := name(x, at.y, x); got != at.want {
				t.Errorf("block at (%d, %d, %d) = %q, want %q", x, at.y, x, got, at.want)
			}
		}
	}

	c := connect()
	c.Login("Testificate")
	c.Configure()
	if pos := c.SpawnedAt(); pos.X != 0.5 || pos.Y != -60 || pos.Z != 0.5 {
		t.Errorf("fresh join put the player at (%g, %g, %g), want (0.5, -60, 0.5)", pos.X, pos.Y, pos.Z)
	}
	c.EnterWorld("Testificate")
}

func TestTheStoredFlatPresetReopensWithItsGround(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	data, err := nbt.Encode("", nbt.Compound{
		"DataVersion": nbt.Int(4440),
		"data": nbt.Compound{
			"seed":                nbt.Long(0),
			"generate_structures": nbt.Byte(0),
			"dimensions": nbt.Compound{
				world.DimensionName: nbt.Compound{
					"type": nbt.String(world.DimensionType),
					"generator": nbt.Compound{
						"type": nbt.String("minecraft:flat"),
						"settings": nbt.Compound{
							"biome": nbt.String("minecraft:plains"),
							"layers": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
								nbt.Compound{"block": nbt.String("minecraft:stone"), "height": nbt.Int(128)},
							}},
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "data", "minecraft", "world_gen_settings.dat")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := servertest.WriteGzip(path, data); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelType = "minecraft:flat"
	cfg.LevelName = dir
	srv, connect := servertest.Start(t, cfg)

	if got := srv.LoadBlockAt(0, 63, 0); got != registry.BlockStates["minecraft:stone"] {
		t.Errorf("the ground under spawn is %d, want stone", got)
	}
	if got := srv.LoadBlockAt(0, 64, 0); got != registry.BlockStates["minecraft:air"] {
		t.Errorf("above the ground is %d, want air", got)
	}

	c := connect()
	c.Login("Testificate")
	c.Configure()
	if pos := c.SpawnedAt(); pos.X != 0.5 || pos.Y != 64 || pos.Z != 0.5 {
		t.Errorf("fresh join put the player at (%g, %g, %g), want (0.5, 64, 0.5)", pos.X, pos.Y, pos.Z)
	}
	c.EnterWorld("Testificate")
}

func startFlatWith(t *testing.T, levelType, settings string, join bool) (*server.Server, string) {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelType = levelType
	cfg.LevelSeed = "12345"
	cfg.GeneratorSettings = settings
	cfg.LevelName = t.TempDir()
	srv, connect := servertest.Start(t, cfg)
	servertest.StopTicking(t, srv)
	if !join {
		return srv, cfg.LevelName
	}
	c := connect()
	c.Login("Testificate")
	c.Configure()
	c.EnterWorld("Testificate")
	return srv, cfg.LevelName
}

func storedGenerator(t *testing.T, dir string) nbt.Compound {
	t.Helper()
	data := servertest.ReadSavedFile(t, filepath.Join(dir, "data", "minecraft", "world_gen_settings.dat"), "data")
	dims, _ := nbt.Get[nbt.Compound](data, "dimensions")
	overworld, _ := nbt.Get[nbt.Compound](dims, world.DimensionName)
	gen, _ := nbt.Get[nbt.Compound](overworld, "generator")
	return gen
}

func TestFlatGeneratorSettingsBuildTheLayersAndBiome(t *testing.T) {
	t.Parallel()
	srv, dir := startFlatWith(t, "minecraft:flat",
		`{"layers":[{"block":"minecraft:bedrock","height":1},{"block":"stone","height":3},{"block":"minecraft:sand","height":1}],"biome":"minecraft:desert"}`, true)
	for y, want := range map[int32]string{
		-64: "minecraft:bedrock", -63: "minecraft:stone", -62: "minecraft:stone",
		-61: "minecraft:stone", -60: "minecraft:sand", -59: "minecraft:air",
	} {
		n, _, _ := registry.BlockStateName(srv.LoadBlockAt(0, y, 0))
		if n != want {
			t.Errorf("block at y=%d = %q, want %q", y, n, want)
		}
	}
	if got := srv.OverworldBiomeAt(0, -60, 0); got != "minecraft:desert" {
		t.Errorf("biome = %q, want minecraft:desert", got)
	}
	gen := storedGenerator(t, dir)
	settings, _ := nbt.Get[nbt.Compound](gen, "settings")
	if b, _ := nbt.Get[nbt.String](settings, "biome"); b != "minecraft:desert" {
		t.Errorf("stored biome = %q, want minecraft:desert", b)
	}
	layers, _ := nbt.Get[nbt.List](settings, "layers")
	var got []string
	for _, item := range layers.Items {
		l, _ := item.(nbt.Compound)
		b, _ := nbt.Get[nbt.String](l, "block")
		h, _ := nbt.Get[nbt.Int](l, "height")
		got = append(got, fmt.Sprintf("%s*%d", b, h))
	}
	want := []string{"minecraft:bedrock*1", "minecraft:stone*3", "minecraft:sand*1"}
	if !slices.Equal(got, want) {
		t.Errorf("stored layers = %v, want %v", got, want)
	}
}

func assertColumn(t *testing.T, srv *server.Server, label string, want map[int32]string) {
	t.Helper()
	for y, w := range want {
		n, _, _ := registry.BlockStateName(srv.LoadBlockAt(0, y, 0))
		if n != w {
			t.Errorf("%s: block at y=%d = %q, want %q", label, y, n, w)
		}
	}
}

func storedBiome(t *testing.T, dir string) nbt.String {
	t.Helper()
	settings, _ := nbt.Get[nbt.Compound](storedGenerator(t, dir), "settings")
	b, _ := nbt.Get[nbt.String](settings, "biome")
	return b
}

func TestADefaultFlatWorldHasItsVillagesWhenStructuresGenerate(t *testing.T) {
	t.Parallel()
	for _, generate := range []bool{true, false} {
		t.Run(fmt.Sprint(generate), func(t *testing.T) {
			t.Parallel()
			cfg := servertest.BlockTestConfig()
			cfg.LevelType = "minecraft:flat"
			cfg.LevelSeed = "0"
			cfg.GenerateStructures = generate
			srv, c := servertest.Join(t, cfg, "Locator", servertest.OpsListing(t, "Locator"))
			srv.StopTick()
			c.ChatCommand("locate structure minecraft:village_plains")
			if generate {
				servertest.AwaitSystemChatSaying(t, c, "commands.locate.structure.success")
			} else {
				servertest.AwaitCommandErrorText(t, c, "commands.locate.structure.not_found", protocol.Text{Text: "minecraft:village_plains"})
			}
		})
	}
}
