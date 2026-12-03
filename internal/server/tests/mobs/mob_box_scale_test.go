package mobs

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: Entity.refreshDimensions, LivingEntity.onAttributeUpdated, AgeableMob.onSyncedDataUpdated
func TestMobSelectorBoxFollowsAgeAndScale(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.HostileTestConfig(), "Keeper", servertest.OpsListing(t, "Keeper"))
	servertest.HoldTicks(t, srv)
	srv.RunLine(`summon minecraft:cow 0.5 68 0.5 {NoAI:1b,Age:-24000,Tags:["dimension_test"]}`)
	const cow = "@e[tag=dimension_test,limit=1]"
	check := func(stage, offset string, want bool) {
		t.Helper()
		out := srv.RunLine("execute as " + cow + " at @s positioned " + offset + " if entity @s[dx=0,dy=0,dz=0]")
		if got := strings.Contains(fmt.Sprint(out), "conditional.pass"); got != want {
			t.Errorf("%s at %s: selector matched = %t, want %t (%v)", stage, offset, got, want, out)
		}
	}
	check("baby", "~0.35 ~ ~", false)
	check("baby", "~ ~0.95 ~", false)
	check("baby", "~ ~0.4 ~", true)
	srv.RunLine("data merge entity " + cow + " {Age:0}")
	check("adult", "~0.35 ~ ~", true)
	check("adult", "~ ~0.95 ~", true)
	srv.RunLine("attribute " + cow + " minecraft:scale base set 0.5")
	check("half scale", "~0.35 ~ ~", false)
	check("half scale", "~ ~0.95 ~", false)
	srv.RunLine("attribute " + cow + " minecraft:scale modifier add golem:grow 0.5 add_value")
	check("scale modifier", "~0.35 ~ ~", true)
	check("scale modifier", "~ ~0.95 ~", true)
	srv.RunLine("attribute " + cow + " minecraft:scale modifier remove golem:grow")
	check("modifier removed", "~0.35 ~ ~", false)
	check("modifier removed", "~ ~0.95 ~", false)
}
