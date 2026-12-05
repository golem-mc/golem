package world

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const midnightBurnOverworld = `{
	"ambient_light": 0.0, "coordinate_scale": 1.0,
	"default_clock": "minecraft:overworld",
	"has_ceiling": false, "has_ender_dragon_fight": false, "has_skylight": true,
	"height": 384, "logical_height": 384, "min_y": -64,
	"infiniburn": "#minecraft:infiniburn_overworld",
	"monster_spawn_block_light_limit": 0,
	"monster_spawn_light_level": {"type": "minecraft:uniform", "min_inclusive": 0, "max_inclusive": 7},
	"timelines": [],
	"attributes": {"minecraft:gameplay/monsters_burn": true}
}`

func TestPackOverworldTypeBurnsZombieAtMidnight(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackRegistries(nil) })
	for _, tc := range []struct {
		name string
		pack bool
	}{{"unpacked", false}, {"overridden", true}} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := servertest.BlockTestConfig()
			cfg.LevelName = t.TempDir()
			if tc.pack {
				writePack(t, cfg.LevelName, map[string]string{
					"data/minecraft/dimension_type/overworld.json": midnightBurnOverworld,
				})
			}
			srv, c := servertest.Join(t, cfg, "Observer", func(s *server.Server) {
				servertest.FreezeUntilHeld(t, s)
			})
			servertest.HoldTicks(t, srv)
			srv.SetDayTime(18000)
			zombie := srv.SpawnMobSeeded("minecraft:zombie", 4.5, 64, 4.5, 3)
			if !srv.SetMobNoAI(zombie) {
				t.Fatal("zombie did not spawn")
			}
			burned := c.ReadTicks(srv, 200, func(id int32, data []byte) bool {
				if id != protocol.IDPlayEntityMetadata || protocol.NewReader(data).ReadVarInt() != zombie {
					return false
				}
				m := servertest.ReadZombieMetadata(c, data)
				return m.HasFire && m.OnFire
			})
			if burned != tc.pack {
				t.Errorf("exposed zombie caught fire at midnight = %v, want %v", burned, tc.pack)
			}
		})
	}
}

const flatNetherType = `{
	"ambient_light": 0.1, "coordinate_scale": 1.0,
	"has_ceiling": true, "has_ender_dragon_fight": false, "has_fixed_time": true, "has_skylight": false,
	"height": 256, "logical_height": 128, "min_y": 0,
	"infiniburn": "#minecraft:infiniburn_end",
	"monster_spawn_block_light_limit": 15, "monster_spawn_light_level": 7,
	"timelines": []
}`

func TestPackNetherTypeSetsExecuteInScaleAndInfiniburn(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		pack      bool
		wantX     float64
		wantBurns bool
	}{{"vanilla", false, 100, false}, {"overridden", true, 800, true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			servertest.LimitGeneration(t)
			cfg := servertest.BlockTestConfig()
			cfg.LevelName = t.TempDir()
			cfg.LevelType = server.TestFlatLevelType
			if tc.pack {
				writePack(t, cfg.LevelName, map[string]string{"data/minecraft/dimension_type/the_nether.json": flatNetherType})
			}
			x := int(tc.wantX)
			srv, c := servertest.Join(t, cfg, "Voyager", servertest.OpsListing(t, "Voyager"))
			c.ChatCommand("tp @s 800 80 8")
			c.ChatCommand("execute in minecraft:the_nether run tp @s ~ 70 ~")
			servertest.PollUntil(t, servertest.ChunksSettledTimeout, func() bool {
				pos := srv.PlayerPosition("Voyager")
				return int(pos.X) == x && srv.ChunkLoadedInDimension(world.NetherName, int32(x), 8)
			})
			c.Settle()
			c.ChatCommand(fmt.Sprintf("execute in minecraft:the_nether run setblock %d 70 8 bedrock", x))
			c.ChatCommand(fmt.Sprintf("execute in minecraft:the_nether run setblock %d 71 8 fire[age=15]", x))
			servertest.HoldTicks(t, srv)
			srv.SetGameRuleValue(world.RuleRandomTickSpeed.String(), 3000)
			servertest.RunTicks(t, srv, 200)
			burning := registry.BlockOf(srv.BlockInDimension(world.NetherName, int32(x), 71, 8)) == registry.BlockFire
			if burning != tc.wantBurns {
				t.Errorf("fire on bedrock after 200 ticks = %v, want %v", burning, tc.wantBurns)
			}
		})
	}
}
