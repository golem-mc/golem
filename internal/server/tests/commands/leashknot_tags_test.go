package commands

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestSummonedLeashKnotKeepsTagsAndSilent(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	c.Settle()

	srv.RunLine("setblock 40 -60 40 oak_fence")
	srv.RunLine(`summon leash_knot 40 -60 40 {Tags:["k"],Silent:1b,CustomName:"kk"}`)

	var silent string
	for _, text := range srv.RunLine("data get entity @e[tag=k,limit=1] Silent") {
		if text.Translate == "commands.data.entity.query" && len(text.With) == 2 {
			silent = text.With[1].Plain()
		}
	}
	if silent != "1b" {
		t.Errorf("Silent read %q, want 1b", silent)
	}

	srv.RunLine(`data merge entity @e[tag=k,limit=1] {CustomName:"mm",Invulnerable:0b,Silent:0b,Tags:["k","x"],Air:77s}`)
	for path, want := range map[string]string{"CustomName": `"mm"`, "Invulnerable": "0b", "Air": "77s", "Tags": `["x", "k"]`} {
		got := ""
		for _, text := range srv.RunLine("data get entity @e[tag=x,limit=1] " + path) {
			if text.Translate == "commands.data.entity.query" && len(text.With) == 2 {
				got = text.With[1].Plain()
			}
		}
		if got != want {
			t.Errorf("merged %s read %q, want %s", path, got, want)
		}
	}

	killed := false
	for _, text := range srv.RunLine("kill @e[tag=k]") {
		if text.Translate == "commands.kill.success.single" {
			killed = true
		}
	}
	if !killed {
		t.Error("/kill @e[tag=k] did not kill the knot")
	}
	c.Disconnect()
}
