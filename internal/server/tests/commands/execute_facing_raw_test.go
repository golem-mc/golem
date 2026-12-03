package commands

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestExecuteFacingRawAngles: the facing modifier hands the tail vanilla's raw
// yaw and pitch, computed with the truncated 57.2957763671875 multiplier.
// vanilla: CommandSourceStack.facing
func TestExecuteFacingRawAngles(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Op", servertest.OpsListing(t, "Op"))
	servertest.HoldTicks(t, srv)
	runChat(t, c, `summon minecraft:marker 5.5 64 5.5 {Tags:["x"]}`)
	for _, tc := range []struct {
		name, target string
		yaw, pitch   float32
	}{
		{"south", "5.5 64 6.5", math.Float32frombits(0xb7000000), 0},
		{"down-south", "5.5 63 6.5", math.Float32frombits(0xb7000000), 44.999996},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runChat(t, c, "execute positioned 5.5 64 5.5 facing "+tc.target+" run tp @e[tag=x,limit=1] 5.5 64 5.5 ~ ~")
			for i, want := range []float32{tc.yaw, tc.pitch} {
				got := float32(readDouble(t, c, "data get entity @e[tag=x,limit=1] Rotation["+string(rune('0'+i))+"]"))
				if math.Float32bits(got) != math.Float32bits(want) {
					t.Errorf("Rotation[%d] = %v, want %v", i, got, want)
				}
			}
		})
	}
}
