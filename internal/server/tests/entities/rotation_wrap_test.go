package entities

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestSummonedRotationWrapsAndClamps(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, livingSavedConfig(), "Scribe", servertest.OpsListing(t, "Scribe"))
	servertest.HoldTicks(t, srv)
	c.Settle()
	for i, kind := range []string{"zombie", "armor_stand", "oak_boat", "marker"} {
		for j, rotation := range [][2]string{{"[400f,100f]", "[40.0f, 90.0f]"}, {"[-400f,-100f]", "[-40.0f, -90.0f]"}} {
			tag := fmt.Sprintf("rot%d_%d", i, j)
			c.ChatCommand(fmt.Sprintf(`summon %s 3.5 64 3.5 {NoAI:1b,NoGravity:1b,Rotation:%s,Tags:["%s"]}`, kind, rotation[0], tag))
			c.Settle()
			if got := livingData(t, c, "@e[tag="+tag+",limit=1]", "Rotation"); got != rotation[1] {
				t.Errorf("%s Rotation:%s = %s, want %s", kind, rotation[0], got, rotation[1])
			}
		}
	}
}
