package commands

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/registry"
)

var (
	overworldClockID = registry.MustID("minecraft:world_clock", "minecraft:overworld")
	endClockID       = registry.MustID("minecraft:world_clock", "minecraft:the_end")
)

func textArg(s string) protocol.Text { return protocol.Text{Text: s} }

func intArg(v int64) protocol.Text { return protocol.Text{Number: &v} }

func longArg(v int64) protocol.Text { return protocol.Text{Long: &v} }

func floatArg(v float32) protocol.Text { return protocol.Text{Float: &v} }

type timeStep struct {
	command string
	key     string
	args    []protocol.Text
	day     int64   // the Update Time day time; negative when none is sent
	rate    float32 // the Update Time rate, read only when withRate is set
	check   func(t *testing.T, srv *server.Server)
}

func runTimeSteps(t *testing.T, srv *server.Server, c *servertest.Client, steps []timeStep, withRate bool) {
	t.Helper()
	for _, s := range steps {
		c.ChatCommand(s.command)
		c.ExpectTimeFeedback(s.key, s.args...)
		switch {
		case s.day < 0:
		case withRate:
			c.ExpectUpdateTimeWithRate(s.day, s.rate)
		default:
			c.ExpectUpdateTime(s.day)
		}
		if s.check != nil {
			s.check(t, srv)
		}
	}
}

func wantDayTime(want int64) func(t *testing.T, srv *server.Server) {
	return func(t *testing.T, srv *server.Server) {
		if _, dayTime := srv.Time(); dayTime != want {
			t.Errorf("dayTime = %d, want %d", dayTime, want)
		}
	}
}

func wantPaused(want bool) func(t *testing.T, srv *server.Server) {
	return func(t *testing.T, srv *server.Server) {
		if srv.IsPaused() != want {
			t.Errorf("paused = %v, want %v", srv.IsPaused(), want)
		}
	}
}

func TestTimeCommandFeedback(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"), func(s *server.Server) {
		s.SetTimeSync(0)
		s.SetPaused(true)
	})

	ow := textArg("minecraft:overworld")
	runTimeSteps(t, srv, c, []timeStep{
		{"time set 6000", "commands.time.set.absolute", []protocol.Text{ow, intArg(6000)}, 6000, 0, wantDayTime(6000)},
		{"time set 1000", "commands.time.set.absolute", []protocol.Text{ow, intArg(1000)}, 1000, 0, wantDayTime(1000)},
		{"time add 500", "commands.time.set.absolute", []protocol.Text{ow, longArg(1500)}, 1500, 0, wantDayTime(1500)},
		{"time set noon", "commands.time.set.time_marker", []protocol.Text{ow, textArg("minecraft:noon")}, 6000, 0, wantDayTime(6000)},
		{"time query time", "commands.time.query.absolute", []protocol.Text{ow, longArg(6000)}, -1, 0, nil},
		{"time set 25000", "commands.time.set.absolute", []protocol.Text{ow, intArg(25000)}, 25000, 0, wantDayTime(25000)},
		{"time of minecraft:overworld set roll_village_siege", "commands.time.set.time_marker", []protocol.Text{ow, textArg("minecraft:roll_village_siege")}, 42000, 0, wantDayTime(42000)},
		{"time of minecraft:overworld set minecraft:wake_up_from_sleep", "commands.time.set.time_marker", []protocol.Text{ow, textArg("minecraft:wake_up_from_sleep")}, 48000, 0, wantDayTime(48000)},
		{"time of minecraft:overworld set 1000", "commands.time.set.absolute", []protocol.Text{ow, intArg(1000)}, 1000, 0, wantDayTime(1000)},
	}, false)

	c.Disconnect()
}

func TestTimeClockRunning(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"), func(s *server.Server) { s.SetTimeSync(0) })
	ow := []protocol.Text{textArg("minecraft:overworld")}
	for _, tc := range []struct {
		name  string
		steps []timeStep
	}{
		{"pause and resume", []timeStep{
			{"time set 1000", "commands.time.set.absolute", append(slices.Clone(ow), intArg(1000)), 1000, 1, nil},
			{"time pause", "commands.time.pause", ow, 1000, 0, wantPaused(true)},
			{"time resume", "commands.time.resume", ow, 1000, 1, wantPaused(false)},
		}},
		{"rate", []timeStep{
			{"time set 0", "commands.time.set.absolute", append(slices.Clone(ow), intArg(0)), 0, 1, nil},
			{"time pause", "commands.time.pause", ow, 0, 0, nil},
			{"time resume", "commands.time.resume", ow, 0, 1, nil},
			{"time rate 2", "commands.time.rate", append(slices.Clone(ow), floatArg(2)), 0, 2, func(t *testing.T, srv *server.Server) {
				if rate := srv.GetRate(); rate != 2 {
					t.Errorf("rate = %v, want 2", rate)
				}
			}},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runTimeSteps(t, srv, c, tc.steps, true)
		})
	}
	c.Disconnect()
}

func TestTimeQueryGametime(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Dial(t, cfg, servertest.OpsListing(t, "Testificate"), func(s *server.Server) {
		s.SetTimeSync(0)
		s.SetPaused(true)
	})
	srv.StopTick()
	c.Join("Testificate")

	c.ChatCommand("time query gametime")
	worldAge, _ := srv.Time()
	c.ExpectTimeFeedback("commands.time.query.gametime", longArg(worldAge))

	c.Disconnect()
}

func TestTimeQueryTimelines(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"), func(s *server.Server) {
		s.SetTimeSync(0)
		s.SetPaused(true)
	})

	c.ChatCommand("time set 30000")
	c.ExpectTimeFeedback("commands.time.set.absolute", textArg("minecraft:overworld"), intArg(30000))

	c.ChatCommand("time query minecraft:moon")
	c.ExpectTimeFeedback("commands.time.query.timeline", textArg("minecraft:moon"), longArg(30000))

	c.ChatCommand("time query minecraft:early_game")
	c.ExpectTimeFeedback("commands.time.query.timeline", textArg("minecraft:early_game"), longArg(30000))

	c.ChatCommand("time query minecraft:villager_schedule")
	c.ExpectTimeFeedback("commands.time.query.timeline", textArg("minecraft:villager_schedule"), longArg(6000))

	c.ChatCommand("time query minecraft:villager_schedule repetition")
	c.ExpectTimeFeedback("commands.time.query.timeline.repetitions", textArg("minecraft:villager_schedule"), longArg(1))

	c.ChatCommand("time query minecraft:day repetition")
	c.ExpectTimeFeedback("commands.time.query.timeline.repetitions", textArg("minecraft:day"), longArg(1))

	c.ChatCommand("time query minecraft:moon repetition")
	c.ExpectTimeFeedback("commands.time.query.timeline.repetitions", textArg("minecraft:moon"), longArg(0))

	c.ChatCommand("time query minecraft:early_game repetition")
	c.ExpectTimeFeedback("commands.time.query.timeline.repetitions", textArg("minecraft:early_game"), longArg(0))

	c.Disconnect()
}

func TestTimeCommandSuggestions(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	for _, tc := range []struct {
		name    string
		text    string
		matches []string
	}{
		{"partial time", "/tim", []string{"time"}},
		{"time subcommands", "/time ", []string{"add", "of", "pause", "query", "rate", "resume", "set"}},
		{"time set markers", "/time set ", []string{
			"minecraft:day", "minecraft:midnight", "minecraft:night", "minecraft:noon",
		}},
		{"time set marker paths", "/time set n", []string{"minecraft:night", "minecraft:noon"}},
		{"time query subcommands", "/time query ", []string{
			"gametime", "minecraft:day", "minecraft:early_game", "minecraft:moon", "minecraft:villager_schedule", "time",
		}},
		{"time query partial", "/time query m", []string{
			"minecraft:day", "minecraft:early_game", "minecraft:moon", "minecraft:villager_schedule",
		}},
		{"time query path", "/time query d", []string{"minecraft:day"}},
		{"time query after underscore", "/time query sch", []string{"minecraft:villager_schedule"}},
		{"time query capitals", "/time query MI", []string{
			"minecraft:day", "minecraft:early_game", "minecraft:moon", "minecraft:villager_schedule",
		}},
		{"time of clocks", "/time of ", []string{"minecraft:overworld", "minecraft:the_end"}},
		{"time of clock path", "/time of end", []string{"minecraft:the_end"}},
		{"overworld query timelines", "/time of minecraft:overworld query ", []string{
			"minecraft:day", "minecraft:early_game", "minecraft:moon", "minecraft:villager_schedule", "time",
		}},
		{"the_end query timelines", "/time of the_end query ", []string{"time"}},
		{"overworld set markers", "/time of minecraft:overworld set ", []string{
			"minecraft:day", "minecraft:midnight", "minecraft:night", "minecraft:noon",
		}},
		{"the_end set markers", "/time of the_end set ", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.CommandSuggestion(1, tc.text)
			_, _, _, matches := c.ExpectCommandSuggestions()
			if !slicesSortedEqual(sortedStrings(matches), sortedStrings(tc.matches)) {
				t.Errorf("matches = %v, want %v", matches, tc.matches)
			}
		})
	}

	c.Disconnect()
}

func slicesSortedEqual(a, b []string) bool {
	return slices.Equal(a, b)
}

func sortedStrings(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}
