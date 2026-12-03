package world

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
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

// vanilla: WorldLoader.load, EnvironmentAttributeSystem.addDynamicLayers, Mob.isSunBurnTick
func TestPackOverworldTypeBurnsZombieAtMidnight(t *testing.T) {
	// Startup publishes process-wide registry entries.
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
