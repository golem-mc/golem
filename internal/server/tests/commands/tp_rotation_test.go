package commands

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestTeleportSetsProjectileRotation(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Op", servertest.OpsListing(t, "Op"))
	servertest.HoldTicks(t, srv)
	for _, kind := range []string{"arrow", "snowball", "fireball", "firework_rocket"} {
		t.Run(kind, func(t *testing.T) {
			srv.RunLine(`summon minecraft:` + kind + ` 5.5 64 5.5 {Tags:["t"],NoGravity:1b,Rotation:[30f,10f]}`)
			defer srv.RunLine("kill @e[tag=t]")
			srv.RunLine("tp @e[tag=t] ~ ~ ~ 90 20")
			if !strings.Contains(fmt.Sprint(srv.RunLine("execute if entity @e[tag=t,nbt={Rotation:[90.0f,20.0f]}]")), "conditional.pass") {
				t.Errorf("%s rotation is not [90.0f, 20.0f] after tp", kind)
			}
		})
	}
}
