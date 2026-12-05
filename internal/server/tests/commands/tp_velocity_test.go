package commands

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestTeleportKeepsVelocityOnRelativeAxes(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Op", servertest.OpsListing(t, "Op"))
	servertest.HoldTicks(t, srv)
	for _, kind := range []string{"zombie", "oak_boat", "arrow", "minecart", "armor_stand", "item", "tnt"} {
		extra := ""
		switch kind {
		case "item":
			extra = `,Item:{id:"minecraft:stick",count:1}`
		case "tnt":
			extra = ",fuse:200"
		}
		for _, tc := range []struct{ name, line, motion string }{
			{"relative", "execute as @e[tag=t] at @s run tp ~ ~ ~", "[0.1d,0.0d,0.1d]"},
			{"absolute", "tp @e[tag=t] 8.5 64 8.5", "[0.0d,0.0d,0.0d]"},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				srv.RunLine(`summon minecraft:` + kind + ` 5.5 64 5.5 {Tags:["t"],NoAI:1b,NoGravity:1b,Motion:[0.1d,0.2d,0.1d]` + extra + `}`)
				defer srv.RunLine("kill @e[tag=t]")
				srv.RunLine(tc.line)
				if !strings.Contains(fmt.Sprint(srv.RunLine("execute if entity @e[tag=t,nbt={Motion:"+tc.motion+"}]")), "conditional.pass") {
					t.Errorf("motion after %q is not %s", tc.line, tc.motion)
				}
			})
		}
	}
}
