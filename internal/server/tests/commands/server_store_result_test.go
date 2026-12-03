package commands

import (
	"bytes"
	"math"
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// joinOpForStore joins an operator at the smallest view and simulation
// distance with the loop held: the commands under test answer from the
// connection, so no chunk or tick beyond the join is needed. The players in
// others join before the hold: a join waits for ticks to wake its chunks.
func joinOpForStore(t *testing.T, others ...string) (*server.Server, *servertest.Client) {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Alice", servertest.OpsListing(t, "Alice"))
	for _, name := range others {
		servertest.DialServer(t, srv).Join(name)
	}
	servertest.HoldTicks(t, srv)
	return srv, c
}

// storedResult runs cmd under /execute store result into a storage int and
// returns what /data get reads back.
func storedResult(t *testing.T, srv *server.Server, c *servertest.Client, cmd string) string {
	t.Helper()
	return stored(t, srv, c, "result", cmd)
}

// storedSuccess is storedResult for /execute store success.
func storedSuccess(t *testing.T, srv *server.Server, c *servertest.Client, cmd string) string {
	t.Helper()
	return stored(t, srv, c, "success", cmd)
}

// stored is storedResult with the store kind, result or success, given.
func stored(t *testing.T, srv *server.Server, c *servertest.Client, kind, cmd string) string {
	t.Helper()
	c.ChatCommand("execute store " + kind + " storage t:a r int 1 run " + cmd)
	c.ChatCommand("data get storage t:a r")
	var got string
	c.ReadTicks(srv, 0, func(id int32, data []byte) bool {
		if id != protocol.IDPlaySystemChat {
			return false
		}
		r := protocol.NewReader(data)
		text, ok := protocol.ReadText(r)
		if !ok || r.Err() != nil || text.Translate != "commands.data.storage.query" || len(text.With) < 2 {
			return false
		}
		arg := text.With[1]
		got = arg.Text
		for _, e := range arg.Extra {
			got += e.Text
		}
		if arg.Number != nil {
			got = strconv.FormatInt(*arg.Number, 10)
		}
		return true
	})
	if got == "" {
		t.Fatalf("%q stored nothing", cmd)
	}
	return got
}

// expectStored checks each command's stored result against its want.
func expectStored(t *testing.T, srv *server.Server, c *servertest.Client, cases [][2]string) {
	t.Helper()
	for _, tc := range cases {
		if got := storedResult(t, srv, c, tc[0]); got != tc[1] {
			t.Errorf("%s stored %s, want %s", tc[0], got, tc[1])
		}
	}
}

// TestExperienceTotalOverflow checks a points award crossing the signed
// 32-bit limit stores a zero total, in the packet and in XpTotal.
// vanilla: Player.giveExperiencePoints
func TestExperienceTotalOverflow(t *testing.T) {
	t.Parallel()
	srv, c := joinOpForStore(t)
	for _, tc := range []struct {
		cmd  string
		want int32
	}{
		{"xp add @s 2147483647 points", math.MaxInt32},
		{"xp add @s 1 points", 0},
		{"xp add @s 1 points", 1},
	} {
		c.ChatCommand(tc.cmd)
		r := protocol.NewReader(c.ExpectWithinTicks(srv, 0, protocol.IDPlaySetExperience))
		r.ReadF32()
		r.ReadVarInt()
		got := r.ReadVarInt()
		if r.Err() != nil || int32(got) != tc.want {
			t.Errorf("after %q, Set Experience total = %d (err %v), want %d", tc.cmd, got, r.Err(), tc.want)
		}
		c.ChatCommand("data get entity @s XpTotal")
		const key = "commands.data.entity.query"
		if !c.ReadTicks(srv, 0, func(id int32, data []byte) bool {
			if id != protocol.IDPlaySystemChat {
				return false
			}
			text, ok := protocol.ReadText(protocol.NewReader(data))
			if !ok || text.Translate != key {
				return false
			}
			servertest.CheckCommandFeedback(t, data, key, servertest.PlayerDisplayComponent("Alice"),
				servertest.NBTArg(strconv.Itoa(int(tc.want))))
			return true
		}) {
			t.Fatalf("after %q, no successful XpTotal query response", tc.cmd)
		}
	}
}

// TestExperienceResults checks the values /experience answers.
// vanilla: ExperienceCommand.queryExperience, addExperience, setExperience
func TestExperienceResults(t *testing.T) {
	t.Parallel()
	srv, c := joinOpForStore(t, "Bob")
	c.ChatCommand("experience set @s 7 levels")
	c.ChatCommand("experience set @s 3 points")
	expectStored(t, srv, c, [][2]string{
		{"experience query @s levels", "7"},
		{"experience query @s points", "3"},
		{"experience add @a 4 points", "2"},
		{"experience set @a 2 levels", "2"},
		{"experience add @s 1 levels", "1"},
	})

	for _, tc := range []struct {
		cmd   string
		level int64
	}{
		{"xp set @s 2147483647 levels", math.MaxInt32},
		{"xp add @s 1 levels", math.MaxInt32},
		{"xp set @s 2147483646 levels", math.MaxInt32 - 1},
		{"xp add @s 1 levels", math.MaxInt32},
		{"xp add @s -1 levels", math.MaxInt32 - 1},
	} {
		c.ChatCommand(tc.cmd)
		r := protocol.NewReader(c.ExpectWithinTicks(srv, 0, protocol.IDPlaySetExperience))
		r.ReadF32()
		if got := r.ReadVarInt(); int64(got) != tc.level {
			t.Errorf("after %q, Set Experience level = %d, want %d", tc.cmd, got, tc.level)
		}
		const query = "xp query @s levels"
		if got, want := storedResult(t, srv, c, query), strconv.FormatInt(tc.level, 10); got != want {
			t.Errorf("after %q, query stored %s, want %s", tc.cmd, got, want)
		}
		c.ChatCommand(query)
		servertest.CheckCommandFeedback(t, c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat),
			"commands.experience.query.levels", servertest.PlayerDisplayComponent("Alice"), protocol.Text{Number: &tc.level})
	}

	c.ChatCommand("scoreboard objectives add audit dummy")
	notFoundMsg := servertest.CommandErrorMessageForTest("argument.entity.notfound.player")
	cases := []struct {
		cmd          string
		wantScore    int64
		wantNotFound int
	}{
		{"xp add @a[tag=missing] 1 points", 0, 1},
		{"experience set @a[tag=missing] 1 levels", 0, 1},
		{"xp add @s 0 points", 1, 0},
		{"experience set @s 1 levels", 1, 0},
	}
	for _, tc := range cases {
		c.ChatCommand("scoreboard players set lookup audit 7")
		c.ChatCommand("execute store success score lookup audit run " + tc.cmd)
		c.ChatCommand("scoreboard players get lookup audit")
		var gotScore int64
		var gotResult bool
		var notFound int
		c.ReadTicks(srv, 0, func(id int32, data []byte) bool {
			if id != protocol.IDPlaySystemChat {
				return false
			}
			if bytes.Equal(data, notFoundMsg) {
				notFound++
				return false
			}
			r := protocol.NewReader(data)
			text, ok := protocol.ReadText(r)
			if !ok || r.Err() != nil {
				return false
			}
			if text.Translate == "commands.scoreboard.players.get.success" && len(text.With) >= 2 && text.With[1].Number != nil {
				gotScore = *text.With[1].Number
				gotResult = true
				return true
			}
			return false
		})
		if !gotResult {
			t.Fatalf("%q: no scoreboard players get response", tc.cmd)
		}
		if gotScore != tc.wantScore {
			t.Errorf("%q stored success %d, want %d", tc.cmd, gotScore, tc.wantScore)
		}
		if notFound != tc.wantNotFound {
			t.Errorf("%q sent %d not-found errors, want %d", tc.cmd, notFound, tc.wantNotFound)
		}
	}

	c.ChatCommand("xp set @s 500000000 levels")
	if got := storedSuccess(t, srv, c, "xp set @s 205032546 points"); got != "0" {
		t.Errorf("xp set @s 205032546 points at level 500000000 stored success %s, want 0", got)
	}
	if got := storedSuccess(t, srv, c, "xp set @s 205032545 points"); got != "1" {
		t.Errorf("xp set @s 205032545 points at level 500000000 stored success %s, want 1", got)
	}
}
