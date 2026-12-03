package commands

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestCommandArgumentErrorsMatchVanilla(t *testing.T) {
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()
	srv, _ := servertest.Start(t, cfg)
	for _, tc := range []struct{ line, want string }{
		{`gamemode @a`, `Unknown game mode: gamemode @a<--[HERE]`},
		{`gamemode "creative"`, `Unknown game mode: gamemode "creative"<--[HERE]`},
		{`gamemode creative~`, `Expected whitespace to end one argument, but found trailing data...e creative~<--[HERE]`},
		{`gamemode CREATIVE~`, `Unknown game mode: CREATIVE...e CREATIVE~<--[HERE]`},
		{`gamemode  creative`, `Unknown game mode: gamemode  creative<--[HERE]`},
		{`gamemode  `, `Unknown game mode: gamemode  <--[HERE]`},
		{`defaultgamemode #x`, `Unknown game mode: ...tgamemode #x<--[HERE]`},
		{`trigger @s`, `Expected whitespace to end one argument, but found trailing datatrigger @s<--[HERE]`},
		{`trigger obj~`, `Expected whitespace to end one argument, but found trailing data...rigger obj~<--[HERE]`},
		{`trigger obj`, `A player is required to run this command here`},
		{`spectate foo`, `No entity was found`},
		{`spectate foo bar`, `No entity was found`},
		{`pardon ~`, `Nothing changed. The player isn't banned`},
		{`pardon ~ x`, `Incorrect argument for commandpardon ~ x<--[HERE]`},
		{`tellraw @a 2 3`, `Invalid chat component: Failed to parse either. First: Failed to parse either. First: Not a string; Second: Not a list: 2; Second: Not a map: 2...ellraw @a 2 3<--[HERE]`},
		{`tellraw @a "hi" 3`, `Incorrect argument for command...w @a "hi" 3<--[HERE]`},
	} {
		t.Run(tc.line, func(t *testing.T) {
			var reply strings.Builder
			for _, part := range srv.RunRconLine(tc.line) {
				reply.WriteString(part.Plain())
			}
			if got := reply.String(); got != tc.want {
				t.Errorf("reply = %q, want %q", got, tc.want)
			}
		})
	}
}
