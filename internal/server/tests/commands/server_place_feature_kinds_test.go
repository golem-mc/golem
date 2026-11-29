package commands

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestPlaceFeatureOtherKinds checks that /place feature runs the bonus chest,
// End spike, forest rock, End podium and void platform features on the flat
// world, each on its own cell. The End spike goes at the centre chunk of the
// pillar at (42, 0).
func TestPlaceFeatureOtherKinds(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"
	cfg.LevelName = t.TempDir()
	cfg.LevelType = "minecraft:flat"
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	for _, tc := range []struct {
		key     string
		x, y, z int64
		block   string
	}{
		{"minecraft:bonus_chest", 100, -60, 100, "minecraft:chest"},
		{"minecraft:end_spike", 42, -60, 0, "minecraft:obsidian"},
		{"minecraft:forest_rock", 200, -60, 200, "minecraft:mossy_cobblestone"},
		{"minecraft:end_podium_inactive", 300, -60, 300, "minecraft:bedrock"},
		{"minecraft:end_gateway_return", 400, -50, 400, "minecraft:end_gateway"},
		{"minecraft:end_island", 500, -50, 500, "minecraft:end_stone"},
		{"minecraft:end_platform", 600, -50, 600, "minecraft:obsidian"},
	} {
		c.ChatCommand(fmt.Sprintf("forceload add %d %d %d %d", tc.x-32, tc.z-32, tc.x+32, tc.z+32))
		c.ChatCommand(fmt.Sprintf("place feature %s %d %d %d", tc.key, tc.x, tc.y, tc.z))
		expectPlaced(t, c, "commands.place.feature.success", tc.key, tc.x, tc.y, tc.z)
		found := false
		for x := tc.x - 20; x <= tc.x+20 && !found; x++ {
			for z := tc.z - 20; z <= tc.z+20 && !found; z++ {
				for y := int32(-64); y <= 40 && !found; y++ {
					found = srv.BlockNameAt(int32(x), y, int32(z)) == tc.block
				}
			}
		}
		if !found {
			t.Errorf("%s wrote no %s near its cell", tc.key, tc.block)
		}
	}
	c.ChatCommand("forceload add -32 -32 130 130")
	c.ChatCommand("place feature minecraft:void_start_platform 0 -60 0")
	expectPlaced(t, c, "commands.place.feature.success", "minecraft:void_start_platform", 0, -60, 0)
	wantBlock(t, srv, 8, -57, 8, "minecraft:cobblestone", nil)
	wantBlock(t, srv, 0, -57, 0, "minecraft:stone", nil)
	// Beyond one chunk of the origin chunk it answers success and writes nothing.
	c.ChatCommand("place feature minecraft:void_start_platform 100 -60 100")
	expectPlaced(t, c, "commands.place.feature.success", "minecraft:void_start_platform", 100, -60, 100)
	wantBlock(t, srv, 100, -57, 100, "minecraft:air", nil)
	c.Disconnect()
}
