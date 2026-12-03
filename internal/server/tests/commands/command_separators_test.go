package commands

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestCommandArgumentSeparators(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SpawningTestConfig(), "Testificate")
	servertest.HoldTicks(t, srv)
	srv.SetDayTime(6000)

	for _, tc := range []struct {
		line   string
		key    string
		cursor int
		with   []string
	}{
		{"time  set day", "command.unknown.argument", len("time "), nil},
		{"time set  day", "command.unknown.argument", len("time set "), nil},
		{"time\tset day", "command.unknown.command", 0, nil},
		{"time set\tday", "command.unknown.argument", len("time "), nil},
		{"time add 1\tx", "command.expected.separator", len("time add 1"), nil},
		{"time add  1", "parsing.float.expected", len("time add "), nil},
		{"time add  ", "parsing.float.expected", len("time add "), nil},
		{"time set 12 ", "command.unknown.argument", len("time set 12"), nil},
		{"gamerule  advance_time false", "command.unknown.argument", len("gamerule "), nil},
		{"gamerule advance_time  false", "parsing.bool.expected", len("gamerule advance_time "), nil},
		{"summon  pig", "argument.resource.not_found", len("summon "), []string{"minecraft:", "minecraft:entity_type"}},
		{"summon  ", "argument.resource.not_found", len("summon "), []string{"minecraft:", "minecraft:entity_type"}},
		{"execute run  say hello", "command.unknown.argument", len("execute run "), nil},
	} {
		t.Run(tc.line, func(t *testing.T) {
			out := srv.RunRconLine(tc.line)
			if len(out) != 2 {
				t.Fatalf("got %v, want a refusal and a context line", out)
			}
			for i, want := range [][]byte{
				servertest.CommandErrorMessageForTest(tc.key, tc.with...),
				servertest.CommandErrorContextForTest(tc.line, tc.cursor),
			} {
				var got protocol.Buffer
				got.PutText(out[i])
				got.PutBool(false)
				if !bytes.Equal(got.Bytes(), want) {
					t.Errorf("line %d = %+v, want %s at cursor %d", i+1, out[i], tc.key, tc.cursor)
				}
			}
		})
	}

	if _, got := srv.Time(); got != 6000 {
		t.Errorf("day time = %d, want unchanged at 6000", got)
	}
	if !srv.GameRule("advance_time") {
		t.Error("advance_time was turned off")
	}
	for _, mob := range srv.Mobs() {
		if mob.Kind == "minecraft:pig" {
			t.Error("summon with an extra space spawned a pig")
		}
	}

	if out := srv.RunRconLine("say  hi"); len(out) != 0 {
		t.Errorf("say returned %v", out)
	}
	c.ExpectSayLine(t, "Rcon", " hi")
	if out := srv.RunRconLine("say \thi"); len(out) != 0 {
		t.Errorf("say returned %v", out)
	}
	c.ExpectSayLine(t, "Rcon", "\thi")
	if out := srv.RunLine("say  hi"); len(out) != 0 {
		t.Errorf("say returned %v", out)
	}
	c.ExpectSayLine(t, "Server", " hi")
}
