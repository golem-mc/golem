package entities

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func mannequinBoots(enchant string) string {
	return `{Tags:["t"],equipment:{feet:{id:"minecraft:leather_boots",count:1,components:{"minecraft:enchantments":{"minecraft:` + enchant + `}}}}}`
}

func TestMannequinSoulSpeedBootsSpeedItUpOnSoulSand(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "SoulMan")
	srv.RunLine("fill 3 63 3 8 63 8 soul_sand")
	srv.RunLine("fill 12 63 3 16 63 8 stone")
	srv.RunLine("summon mannequin 5.5 64 5.5 " + mannequinBoots(`soul_speed":3`))
	servertest.RunTicks(t, srv, 5)
	const speed = "@e[tag=t,limit=1]"
	if got := equipAttrValue(t, c, speed, "minecraft:movement_speed"); got != "0.761499997973442" {
		t.Errorf("movement speed on soul sand = %s, want 0.761499997973442", got)
	}
	srv.RunLine("tp " + speed + " 14.5 64 5.5")
	servertest.RunTicks(t, srv, 3)
	if got := equipAttrValue(t, c, speed, "minecraft:movement_speed"); got != "0.7" {
		t.Errorf("movement speed on stone = %s, want 0.7", got)
	}
}

func TestMannequinFrostWalkerBootsFreezeWaterAlongTheirPath(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "FrostMan")
	srv.RunLine("fill 3 63 3 14 63 6 water")
	srv.RunLine("fill 1 63 3 2 63 6 stone")
	srv.RunLine("summon mannequin 1.5 64 4.5 " + mannequinBoots(`frost_walker":2`))
	servertest.RunTicks(t, srv, 3)
	for x := 2; x <= 8; x++ {
		srv.RunLine(fmt.Sprintf("tp @e[tag=t,limit=1] %d.5 64 4.5", x))
		servertest.RunTicks(t, srv, 1)
	}
	got := standCommandText(t, c, "fill 3 63 3 14 63 6 water replace frosted_ice", "commands.fill.success").With[0].Plain()
	if got == "0" || strings.Contains(got, "No") {
		t.Errorf("frosted ice filled back = %s, want some", got)
	}
}
