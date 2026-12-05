package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestDataClearingAMobFieldRestoresItsDefault(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.HostileTestConfig())
	connect().Join("Target")
	servertest.HoldTicks(t, srv)
	query := func(selector, path string) (string, bool) {
		for _, text := range srv.RunLine("data get entity " + selector + " " + path) {
			if text.Translate == "commands.data.entity.query" && len(text.With) == 2 {
				return text.With[1].Plain(), true
			}
		}
		return "", false
	}
	srv.RunLine(`summon minecraft:vindicator 0.5 64 0.5 {NoAI:1b,Johnny:1b,Tags:["vindicator"]}`)
	srv.RunLine(`summon minecraft:pig 2.5 64 0.5 {NoAI:1b,Age:-100,ForcedAge:50,Tags:["pig"]}`)
	srv.RunLine(`summon minecraft:husk 4.5 64 0.5 {NoAI:1b,DrownedConversionTime:30000,Tags:["husk"]}`)
	srv.RunLine(`data merge entity @e[tag=vindicator,limit=1] {Johnny:0b}`)
	srv.RunLine(`data remove entity @e[tag=pig,limit=1] Age`)
	srv.RunLine(`data remove entity @e[tag=pig,limit=1] ForcedAge`)
	srv.RunLine(`data merge entity @e[tag=husk,limit=1] {DrownedConversionTime:-1}`)
	if got, ok := query("@e[tag=vindicator,limit=1]", "Johnny"); ok {
		t.Errorf("Johnny = %s, want absent", got)
	}
	for _, tc := range []struct{ selector, path, want string }{
		{"@e[tag=pig,limit=1]", "Age", "0"},
		{"@e[tag=pig,limit=1]", "ForcedAge", "0"},
		{"@e[tag=husk,limit=1]", "DrownedConversionTime", "-1"},
	} {
		if got, _ := query(tc.selector, tc.path); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.path, got, tc.want)
		}
	}
}
