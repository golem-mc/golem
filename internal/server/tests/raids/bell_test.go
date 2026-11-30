package raids

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// ringBellAndWatch rings a bell on a pillager dx blocks east of it and
// collects whether the resonate sound reached the client over ticks.
func ringBellAndWatch(t *testing.T, dx int32, ticks int) (glowing, resonated bool) {
	t.Helper()
	srv, c, bell := bareBell(t, rules.DifficultyNormal)
	srv.SetBlock(bell[0], bell[1], bell[2], servertest.BellState(t, "floor", "north", false))
	id := srv.SpawnMob("minecraft:pillager", float64(bell[0]+dx)+0.5, float64(bell[1]), float64(bell[2])+0.5)
	srv.SetMobNoAI(id)
	c.PlaceBlockAtCursor(bell[0], bell[1], bell[2], protocol.FaceNorth, 0.5, 0.5, 0.5)
	resonated = readBellResonance(srv, c, ticks)
	_, _, glowing = srv.MobEffectOf(id, "minecraft:glowing")
	return glowing, resonated
}

func readBellResonance(srv *server.Server, c *servertest.Client, ticks int) (resonated bool) {
	c.ReadTicks(srv, ticks, func(pid int32, data []byte) bool {
		if pid == protocol.IDPlaySoundEffect && protocol.NewReader(data).ReadVarInt() == int32(registry.SoundBlockBellResonate) {
			resonated = true
		}
		return false
	})
	return resonated
}

// vanilla: BellBlockEntity.areRaidersNearby, isRaiderWithinRange
func TestBellUsesLoadedRaidersTag(t *testing.T) {
	// Pack tags are process-wide.
	t.Cleanup(func() { registry.ApplyPackTags(nil) })
	for _, tc := range []struct {
		name      string
		mobs      []string
		resonates bool
	}{
		{name: "cow", mobs: []string{"cow"}, resonates: true},
		{name: "pillager", mobs: []string{"pillager"}},
		{name: "mixed", mobs: []string{"cow", "pillager"}, resonates: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := servertest.BlockTestConfig()
			cfg.LevelName = t.TempDir()
			pack := filepath.Join(cfg.LevelName, "datapacks", "bell-raiders")
			tag := filepath.Join(pack, "data", "minecraft", "tags", "entity_type", "raiders.json")
			if err := os.MkdirAll(filepath.Dir(tag), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(pack, "pack.mcmeta"), []byte(`{"pack":{"description":"Bell raiders"}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(tag, []byte(`{"replace":true,"values":["minecraft:cow"]}`), 0o644); err != nil {
				t.Fatal(err)
			}
			srv, c := servertest.Join(t, cfg, "Hero", func(s *server.Server) { s.SetSpawning(false) })
			srv.SetDifficulty(rules.DifficultyNormal)
			servertest.HoldTicks(t, srv)
			if !srv.SetBlock(3, 64, 0, servertest.BellState(t, "floor", "north", false)) {
				t.Fatal("the bell was not placed")
			}
			ids := make([]int32, len(tc.mobs))
			for i, mob := range tc.mobs {
				ids[i] = srv.SpawnMob("minecraft:"+mob, 5.5+float64(i), 64, 0.5)
				if !srv.SetMobNoAI(ids[i]) {
					t.Fatalf("no %s was spawned", mob)
				}
			}

			c.SetCreativeSlot(player.HotbarSlot, servertest.ItemStack(t, "minecraft:redstone_block", 1))
			c.PlaceBlock(3, 63, 1, protocol.FaceTop)
			resonated := readBellResonance(srv, c, 55)
			if !registry.StateBool(srv.BlockAt(3, 64, 0), registry.PropPowered) {
				t.Fatal("the redstone block did not power the bell")
			}
			if resonated != tc.resonates {
				t.Errorf("bell resonated = %t with %v nearby, want %t", resonated, tc.mobs, tc.resonates)
			}
			for i, mob := range tc.mobs {
				want := mob == "cow"
				if _, _, glowing := srv.MobEffectOf(ids[i], "minecraft:glowing"); glowing != want {
					t.Errorf("%s glowing after 55 ticks = %t, want %t", mob, glowing, want)
				}
			}
		})
	}
}

// TestARungBellMakesNearbyRaidersGlow: a raider within 32 blocks starts the
// bell resonating 5 ticks into the swing, and 40 ticks later it glows.
// vanilla: BellBlockEntity.serverTick, makeRaidersGlow
func TestARungBellMakesNearbyRaidersGlow(t *testing.T) {
	t.Parallel()
	glowing, resonated := ringBellAndWatch(t, 20, 55)
	if !resonated {
		t.Errorf("no resonate sound for a raider 20 blocks from the bell")
	}
	if !glowing {
		t.Errorf("the raider 20 blocks from a rung bell is not glowing")
	}
}
