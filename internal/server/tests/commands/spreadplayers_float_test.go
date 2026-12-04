package commands

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestSpreadPlayersRendersFloatLikeJava(t *testing.T) {
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()
	srv, _ := servertest.Start(t, cfg)
	servertest.HoldTicks(t, srv)
	defer srv.HoldChunk(0, 0)()
	srv.RunRconLine("summon minecraft:armor_stand 0.5 100 0.5 {Tags:[\"z1\"]}")
	var reply strings.Builder
	for _, part := range srv.RunRconLine("spreadplayers 30000000 400 1 5 false @e[tag=z1]") {
		reply.WriteString(part.Plain())
	}
	if got := reply.String(); !strings.Contains(got, "around 3.0E7, 400.5") {
		t.Errorf("reply = %q, want around 3.0E7, 400.5", got)
	}
}
