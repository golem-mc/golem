package blocks

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func TestBiomeWaterEvaporation(t *testing.T) {
	// Pack biome tables are process-wide.
	t.Cleanup(func() {
		entity.ApplyPackBiomeSpawns(nil)
		registry.ApplyPackBiomeClimates(nil)
		registry.ApplyPackBiomeEnvAttributes(nil)
		registry.ApplyPackRegistries(nil)
	})
	cfg := servertest.BlockTestConfig()
	cfg.GameMode = "survival"
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	cfg.LevelName = t.TempDir()
	pack := filepath.Join(cfg.LevelName, "datapacks", "evaporation")
	for file, body := range map[string]string{
		"pack.mcmeta": `{"pack":{"description":"Evaporating plains"}}`,
		"data/minecraft/worldgen/biome/plains.json": `{
			"has_precipitation": true,
			"temperature": 0.8,
			"downfall": 0.4,
			"attributes": {"minecraft:gameplay/water_evaporates": true}
		}`,
	} {
		path := filepath.Join(pack, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	srv, c := servertest.Join(t, cfg, "Builder", servertest.OpsListing(t, "Builder"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand("fillbiome 12 60 0 15 75 15 minecraft:desert")
	c.Settle()
	for x, want := range map[int32]string{11: "minecraft:plains", 12: "minecraft:desert"} {
		if got := srv.OverworldNoiseBiomeAt(x, 64, 2); got != want {
			t.Fatalf("biome at x=%d = %s, want %s", x, got, want)
		}
	}

	cases := []struct {
		biome         string
		x, clicked    int32
		standX        float64
		yaw           float32
		face          int32
		evaporates    bool
		water, sponge string
	}{
		{"plains", 11, 12, 10.5, -90, protocol.FaceWest, true, "minecraft:air", "minecraft:sponge"},
		{"desert", 12, 11, 13.5, 90, protocol.FaceEast, false, "minecraft:water", "minecraft:wet_sponge"},
	}
	give := func(t *testing.T, item string) {
		t.Helper()
		srv.GiveSlot("Builder", player.HotbarSlot, servertest.ItemStack(t, item, 1))
	}
	stone := registry.BlockStone.DefaultState()
	ice := registry.BlockIce.DefaultState()

	for i, tc := range cases {
		// In both directions the clicked face and the receiving cell have different biomes.
		c.Run(t, "bucket/"+tc.biome, func(t *testing.T) {
			z := int32(2 + 4*i)
			defer srv.SetBlock(tc.x, 64, z, registry.BlockAir.DefaultState())
			srv.SetBlock(tc.clicked, 64, z, stone)
			give(t, "minecraft:water_bucket")
			c.FacePlayer(tc.standX, 64, float64(z)+0.5, tc.yaw, 29)
			c.Settle()
			servertest.UseHeld(c, tc.yaw, 29)
			smoke := false
			c.SettleAndCollect(func(id int32, data []byte) {
				if id != protocol.IDPlayLevelParticles {
					return
				}
				p, ok := servertest.ParseLevelParticles(data)
				if ok && p.Type == protocol.ParticleLargeSmoke && p.X == float64(tc.x) && p.Y == 64 && p.Z == float64(z) {
					smoke = true
				}
			})
			if got := srv.InventorySlot("Builder", player.HotbarSlot).ItemID; got != int32(registry.ItemBucket) {
				t.Errorf("held item after pouring = %d, want an empty bucket", got)
			}
			if smoke != tc.evaporates {
				t.Errorf("large smoke at pour target = %v, want %v", smoke, tc.evaporates)
			}
			servertest.ExpectBlockNamed(t, srv, tc.x, 64, z, tc.water, nil)
		})

		c.Run(t, "dispenser/"+tc.biome, func(t *testing.T) {
			z := int32(3 + 4*i)
			defer srv.SetBlock(tc.x, 64, z, registry.BlockAir.DefaultState())
			if !srv.PlaceContainer(tc.clicked, 64, z, "minecraft:dispenser") ||
				!srv.SetInventoryAt(tc.clicked, 64, z, 0, servertest.ItemStack(t, "minecraft:water_bucket", 1)) {
				t.Fatal("could not load the dispenser")
			}
			srv.Dispense(tc.clicked, 64, z, tc.face)
			servertest.ExpectBlockNamed(t, srv, tc.x, 64, z, tc.water, nil)
		})

		c.Run(t, "sponge/"+tc.biome, func(t *testing.T) {
			give(t, "minecraft:wet_sponge")
			c.FacePlayer(tc.standX, 64, 8.5, tc.yaw, 29)
			srv.SetBlock(tc.x, 63, 8, stone)
			c.PlaceBlock(tc.x, 63, 8, protocol.FaceTop)
			c.Settle()
			servertest.ExpectBlockNamed(t, srv, tc.x, 64, 8, tc.sponge, nil)
		})

		c.Run(t, "mine_ice/"+tc.biome, func(t *testing.T) {
			defer srv.SetBlock(tc.x, 64, 10, registry.BlockAir.DefaultState())
			give(t, "minecraft:iron_pickaxe")
			c.FacePlayer(tc.standX, 64, 10.5, tc.yaw, 29)
			srv.SetBlock(tc.x, 63, 10, stone)
			srv.SetBlock(tc.x, 64, 10, ice)
			c.BreakBlock(tc.x, 64, 10)
			c.Settle()
			servertest.UntilTicks(t, srv, 40, "ice to be mined", func() bool {
				return srv.BlockAt(tc.x, 64, 10) != ice
			})
			servertest.ExpectBlockNamed(t, srv, tc.x, 64, 10, tc.water, nil)
		})
	}

	c.Run(t, "melt_ice", func(t *testing.T) {
		servertest.SeedPhysics(t, srv, cropsSeed)
		srv.SetGameRuleValue(world.RuleRandomTickSpeed.String(), growthTickSpeed)
		for _, tc := range cases {
			srv.SetBlock(tc.x, 64, 13, ice)
			srv.SetBlock(tc.x, 65, 13, registry.BlockGlowstone.DefaultState())
		}
		srv.RelightAt(11, 13)
		srv.TickRandomTicks(20, world.ChunkPos{})
		for _, tc := range cases {
			servertest.ExpectBlockNamed(t, srv, tc.x, 64, 13, tc.water, nil)
		}
	})

	c.Run(t, "dripstone", func(t *testing.T) {
		const tipY = 69 // The mud at y=72 is in a separate biome cell from the tip and root.
		buildStalactite(t, srv, world.DimensionName, tipY, registry.BlockMud.DefaultState())
		srv.TransferDripstoneFluid(world.DimensionName, dripX, tipY+1, dripZ, below(dripWaterChance))
		servertest.ExpectBlockNamed(t, srv, dripX, tipY+3, dripZ, "minecraft:mud", nil)

		srv.SetBlock(dripX, tipY+3, dripZ, registry.BlockMud.DefaultState())
		c.ChatCommand("fillbiome 5 72 0 5 72 0 minecraft:desert")
		c.Settle()
		srv.TransferDripstoneFluid(world.DimensionName, dripX, tipY+1, dripZ, below(dripWaterChance))
		servertest.ExpectBlockNamed(t, srv, dripX, tipY+3, dripZ, "minecraft:clay", nil)
	})
}
