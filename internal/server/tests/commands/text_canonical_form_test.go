package commands

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestCommandSummonCustomNameKeepsVanillaTextForm(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, _ := servertest.Join(t, cfg, "Namer", servertest.OpsListing(t, "Namer"))
	servertest.HoldTicks(t, srv)

	rows := []struct{ typed, shown string }{
		{`{text:"a",color:"#fff"}`, `{color: "#000FFF", text: "a"}`},
		{`{text:"a",color:"#ff00aa"}`, `{color: "#FF00AA", text: "a"}`},
		{`{text:"a",shadow_color:[1f,0f,0f,1f]}`, `{shadow_color: -65536, text: "a"}`},
		{`{sprite:"item/stone"}`, `{sprite: "minecraft:item/stone"}`},
		{`{text:"a",extra:[{text:"b",color:"#fff"}]}`, `{extra: [{color: "#000FFF", text: "b"}], text: "a"}`},
		{`{sprite:"x",atlas:"blocks"}`, `{sprite: "minecraft:x"}`},
		{`{player:"Steve"}`, `{player: {name: "Steve"}}`},
	}
	for _, row := range rows {
		srv.RunLine(`kill @e[type=marker]`)
		srv.RunLine(`summon marker 1 63 1 {CustomName:` + row.typed + `}`)
		got := plainQuery(t, srv, "data get entity @e[type=marker,limit=1] CustomName", "commands.data.entity.query")
		if got != row.shown {
			t.Errorf("CustomName %s = %s, want %s", row.typed, got, row.shown)
		}
	}
}
