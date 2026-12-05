package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestDataGetPosAfterTeleportInOneFunction(t *testing.T) {
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()
	pack := filepath.Join(cfg.LevelName, "datapacks", "p")
	for path, body := range map[string]string{
		"pack.mcmeta": `{"pack":{"description":"p"}}`,
		"data/t/function/f.mcfunction": "execute as @e[type=marker] run tp @s 5 70 5\n" +
			"execute as @e[type=marker] store result score #m y run data get entity @s Pos[1]\n" +
			"tp @s 5 71 5 90 10\n" +
			"data modify storage t:s whole set from entity @s\n" +
			"execute store result score #rf y run data get entity @s Rotation[0]\n" +
			"execute store result score #rw y run data get storage t:s whole.Rotation[0]\n" +
			"execute store result score #uf y run data get entity @s UUID[0]\n" +
			"execute store result score #uw y run data get storage t:s whole.UUID[0]\n" +
			"execute store result score #p y run data get entity @s Pos[1]\n",
	} {
		full := filepath.Join(pack, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv, c := servertest.Join(t, cfg, "Mover", servertest.OpsListing(t, "Mover"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand("scoreboard objectives add y dummy")
	c.ChatCommand("summon marker 0 64 0")
	c.ChatCommand("function t:f")
	c.Settle()
	for _, pair := range [][2]string{{"#rf", "#rw"}, {"#uf", "#uw"}} {
		fast, _ := srv.ScoreOf(pair[0], "y")
		whole, _ := srv.ScoreOf(pair[1], "y")
		if fast != whole {
			t.Errorf("%s = %d, whole tag %d", pair[0], fast, whole)
		}
	}
	if got, _ := srv.ScoreOf("#rf", "y"); got != 90 {
		t.Errorf("Rotation[0] = %d, want 90", got)
	}
	for holder, want := range map[string]int32{"#m": 70, "#p": 71} {
		if got, _ := srv.ScoreOf(holder, "y"); got != want {
			t.Errorf("%s y = %d, want %d", holder, got, want)
		}
	}
}
