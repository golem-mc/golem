package commands

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestExecuteFacingRawAngles: the facing modifier hands the tail vanilla's raw
// yaw and pitch, computed with the truncated 57.2957763671875 multiplier.
// vanilla: CommandSourceStack.facing
func TestExecuteFacingRawAngles(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Op", servertest.OpsListing(t, "Op"))
	servertest.HoldTicks(t, srv)
	srv.RunLine(`summon minecraft:marker 5.5 64 5.5 {Tags:["x"]}`)
	for _, tc := range []struct {
		name, target string
		yaw, pitch   float32
	}{
		{"south", "5.5 64 15.5", math.Float32frombits(0xb7000000), 0},
		{"down-south", "5.5 63 6.5", math.Float32frombits(0xb7000000), 44.999996},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv.RunLine("execute positioned 5.5 64 5.5 facing " + tc.target + " run tp @e[tag=x,limit=1] 5.5 64 5.5 ~ ~")
			want := fmt.Sprintf("Rotation:[%vf,%vf]", tc.yaw, tc.pitch)
			if !strings.Contains(fmt.Sprint(srv.RunLine("execute if entity @e[tag=x,nbt={Rotation:["+fmt.Sprintf("%vf,%vf", tc.yaw, tc.pitch)+"]}]")), "conditional.pass") {
				t.Errorf("tail did not see %s", want)
			}
		})
	}
}
