package commands

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

var scheduleFiles = map[string]string{
	"minecraft/function/schedule_probe.mcfunction": "scoreboard players add #a cnt 1\n",
	"t/function/count.mcfunction":                  "scoreboard players add #a cnt 1\n",
	"t/function/count2.mcfunction":                 "scoreboard players add #b cnt 1\n",
	"t/function/first.mcfunction":                  "scoreboard players set #o cnt 5\n",
	"t/function/second.mcfunction":                 "scoreboard players add #o cnt 1\n",
	"t/function/grant.mcfunction":                  "op Testificate\n",
	"t/tags/function/all.json": `{"values":["t:count",{"id":"t:count2","required":true},` +
		`{"id":"t:nope","required":false}]}`,
	"t/tags/function/outer.json":  `{"values":["#t:all","t:count"]}`,
	"t/tags/function/broken.json": `{"values":["t:nope"]}`,
}

func scheduleWorld(t *testing.T) (*server.Server, *servertest.Client, *config.Config) {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()
	return startScheduleWorld(t, cfg, true)
}

func startScheduleWorld(t *testing.T, cfg *config.Config, fresh bool) (*server.Server, *servertest.Client, *config.Config) {
	t.Helper()
	pack := filepath.Join(cfg.LevelName, "datapacks", "test")
	writeFile(t, filepath.Join(pack, "pack.mcmeta"), `{"pack":{"pack_format":101,"description":"test"}}`)
	for name, body := range scheduleFiles {
		writeFile(t, filepath.Join(pack, "data", filepath.FromSlash(name)), body)
	}
	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Testificate"))
	servertest.FreezeUntilHeld(t, srv)
	c := connect().Join("Testificate")
	if fresh {
		c.ChatCommand("scoreboard objectives add cnt dummy")
		servertest.FeedbackComponent(t, c)
		c.ChatCommand("scoreboard players set #a cnt 0")
		servertest.FeedbackComponent(t, c)
		c.ChatCommand("scoreboard players set #b cnt 0")
		servertest.FeedbackComponent(t, c)
		c.ChatCommand("scoreboard players set #o cnt 0")
		servertest.FeedbackComponent(t, c)
	}
	servertest.HoldTicks(t, srv)
	return srv, c, cfg
}

func score(t *testing.T, c *servertest.Client, holder string) int64 {
	t.Helper()
	c.ChatCommand("scoreboard players get " + holder + " cnt")
	with := expectScoreboardFeedback(t, c, "commands.scoreboard.players.get.success")
	return number(with[1])
}

func schedule(t *testing.T, c *servertest.Client, args, key, id string, ticks int64) {
	t.Helper()
	c.ChatCommand("schedule function " + args)
	with := expectScoreboardFeedback(t, c, key)
	if len(with) != 3 || with[0].Text != id || number(with[1]) != ticks {
		t.Errorf("/schedule function %s said %+v, want %s in %d ticks", args, with, id, ticks)
	}
}

func TestScheduleRunsOnTheDueTick(t *testing.T) {
	t.Parallel()
	srv, c, _ := scheduleWorld(t)

	schedule(t, c, "t:count 5", "commands.schedule.created.function", "t:count", 5)
	servertest.RunTicks(t, srv, 4)
	if got := score(t, c, "#a"); got != 0 {
		t.Fatalf("count after 4 of 5 ticks = %d, want 0", got)
	}
	servertest.RunTicks(t, srv, 1)
	if got := score(t, c, "#a"); got != 1 {
		t.Fatalf("count on the 5th tick = %d, want 1", got)
	}
	servertest.RunTicks(t, srv, 30)
	if got := score(t, c, "#a"); got != 1 {
		t.Errorf("count 30 ticks on = %d, want it run once", got)
	}

	schedule(t, c, "t:count 1s", "commands.schedule.created.function", "t:count", 20)
	servertest.RunTicks(t, srv, 19)
	if got := score(t, c, "#a"); got != 1 {
		t.Fatalf("count at 19 of 20 ticks = %d, want 1", got)
	}
	servertest.RunTicks(t, srv, 1)
	if got := score(t, c, "#a"); got != 2 {
		t.Errorf("count at 20 of 20 ticks = %d, want 2", got)
	}

	schedule(t, c, "t:count 1d", "commands.schedule.created.function", "t:count", 24000)
	c.Disconnect()
}

func TestScheduleReplaceAndAppend(t *testing.T) {
	t.Parallel()
	srv, c, _ := scheduleWorld(t)

	c.ChatCommand("schedule function t:count 10")
	servertest.FeedbackComponent(t, c)
	c.ChatCommand("schedule function t:count 3")
	servertest.FeedbackComponent(t, c)
	servertest.RunTicks(t, srv, 12)
	if got := score(t, c, "#a"); got != 1 {
		t.Errorf("count after two replacing schedules = %d, want 1", got)
	}

	c.ChatCommand("schedule function t:count 3 append")
	servertest.FeedbackComponent(t, c)
	c.ChatCommand("schedule function t:count 5 append")
	servertest.FeedbackComponent(t, c)
	c.ChatCommand("schedule function t:count 5 append")
	servertest.FeedbackComponent(t, c)
	servertest.RunTicks(t, srv, 8)
	if got := score(t, c, "#a"); got != 3 {
		t.Errorf("count after two appended events = %d, want 3 (the repeat at one time is dropped)", got)
	}

	c.ChatCommand("schedule function t:count 4 append")
	servertest.FeedbackComponent(t, c)
	c.ChatCommand("schedule function t:count 6 replace")
	servertest.FeedbackComponent(t, c)
	servertest.RunTicks(t, srv, 10)
	if got := score(t, c, "#a"); got != 4 {
		t.Errorf("count after an explicit replace = %d, want 4", got)
	}
}

func TestScheduleClear(t *testing.T) {
	t.Parallel()
	srv, c, _ := scheduleWorld(t)

	c.ChatCommand("schedule function t:count 5 append")
	servertest.FeedbackComponent(t, c)
	c.ChatCommand("schedule function t:count 7 append")
	servertest.FeedbackComponent(t, c)
	c.ChatCommand("schedule function #t:all 5")
	servertest.FeedbackComponent(t, c)

	c.CommandSuggestion(1, "/schedule clear ")
	if _, _, _, matches := c.ExpectCommandSuggestions(); !slices.Equal(matches, []string{"#t:all", "t:count"}) {
		t.Errorf("clear suggestions = %v, want the queued names", matches)
	}

	c.ChatCommand("schedule clear t:count")
	with := expectScoreboardFeedback(t, c, "commands.schedule.cleared.success")
	if len(with) != 2 || number(with[0]) != 2 || with[1].Text != "t:count" {
		t.Errorf("clear said %+v, want 2 events of t:count", with)
	}
	c.ChatCommand("schedule clear t:count")
	if with := expectScoreboardRefusal(t, c, "commands.schedule.cleared.failure"); len(with) != 1 || with[0].Text != "t:count" {
		t.Errorf("second clear refusal args %+v, want t:count", with)
	}
	servertest.RunTicks(t, srv, 10)
	if got := score(t, c, "#a"); got != 1 {
		t.Errorf("count after clearing = %d, want only the tag's run", got)
	}

	c.ChatCommand("schedule clear #t:all")
	c.ExpectCommandError(servertest.CommandErrorMessageForTest("command.expected.separator"),
		servertest.CommandErrorContextForTest("schedule clear #t:all", len("schedule clear ")))
	c.Disconnect()
}

func TestScheduleRefusals(t *testing.T) {
	t.Parallel()
	srv, c, _ := scheduleWorld(t)

	c.ChatCommand("schedule function t:count 0")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.schedule.same_tick"))
	c.ChatCommand("schedule function t:missing 5")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("arguments.function.unknown", "t:missing"))
	c.ChatCommand("schedule function t:count -5")
	c.ExpectCommandError(
		servertest.CommandErrorMessageForTest("argument.time.tick_count_too_low", "0", "-5"),
		servertest.CommandErrorContextForTest("schedule function t:count -5", len("schedule function t:count -5")))
	servertest.RunTicks(t, srv, 6)
	if got := score(t, c, "#a"); got != 0 {
		t.Errorf("count after the refusals = %d, want 0", got)
	}
	c.Disconnect()
}

func TestScheduledEventsSurviveARestart(t *testing.T) {
	t.Parallel()
	srv, c, cfg := scheduleWorld(t)

	c.ChatCommand("schedule function t:count 30")
	servertest.FeedbackComponent(t, c)
	c.ChatCommand("schedule function #t:all 40 append")
	servertest.FeedbackComponent(t, c)
	servertest.RunTicks(t, srv, 10)
	c.Disconnect()
	srv.Shutdown()

	events := readScheduledEvents(t, filepath.Join(cfg.LevelName, "data", "minecraft", "scheduled_events.dat"))
	if len(events) != 2 {
		t.Fatalf("saved %d events, want 2", len(events))
	}
	first, second := events[0].(nbt.Compound), events[1].(nbt.Compound)
	if id, _ := nbt.Get[nbt.String](first, "id"); id != "t:count" {
		t.Errorf("first event id = %q, want t:count", id)
	}
	cb, _ := nbt.Get[nbt.Compound](first, "callback")
	if typ, _ := nbt.Get[nbt.String](cb, "type"); typ != "minecraft:function" {
		t.Errorf("first callback type = %q, want minecraft:function", typ)
	}
	if fn, _ := nbt.Get[nbt.String](cb, "id"); fn != "t:count" {
		t.Errorf("first callback id = %q, want t:count", fn)
	}
	cb2, _ := nbt.Get[nbt.Compound](second, "callback")
	if typ, _ := nbt.Get[nbt.String](cb2, "type"); typ != "minecraft:function_tag" {
		t.Errorf("second callback type = %q, want minecraft:function_tag", typ)
	}
	if id, _ := nbt.Get[nbt.String](second, "id"); id != "#t:all" {
		t.Errorf("second event id = %q, want #t:all", id)
	}
	t1, _ := nbt.Get[nbt.Long](first, "trigger_time")
	t2, _ := nbt.Get[nbt.Long](second, "trigger_time")
	if t2-t1 != 10 {
		t.Errorf("trigger times %d, %d, want them 10 apart", t1, t2)
	}

	restarted := *cfg
	srv2, c2, _ := startScheduleWorld(t, &restarted, false)
	age := srv2.WorldAge()
	remaining := int(int64(t1) - age)
	if remaining != 20 {
		t.Fatalf("the first event has %d ticks left after the restart, want 20", remaining)
	}
	servertest.RunTicks(t, srv2, remaining-1)
	if got := score(t, c2, "#a"); got != 0 {
		t.Fatalf("count one tick before the reloaded event = %d, want 0", got)
	}
	servertest.RunTicks(t, srv2, 1)
	if got := score(t, c2, "#a"); got != 1 {
		t.Errorf("count on the reloaded event's tick = %d, want 1", got)
	}
	servertest.RunTicks(t, srv2, int(t2-t1))
	if got := score(t, c2, "#a"); got != 2 {
		t.Errorf("count on the reloaded tag's tick = %d, want 2", got)
	}
	if got := score(t, c2, "#b"); got != 1 {
		t.Errorf("second counter on the reloaded tag's tick = %d, want 1", got)
	}
	c2.Disconnect()
}

func readScheduledEvents(t *testing.T, path string) []nbt.Tag {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(gz); err != nil {
		t.Fatal(err)
	}
	_, tag, err := nbt.Decode(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	root := tag.(nbt.Compound)
	if _, ok := nbt.Get[nbt.Int](root, "DataVersion"); !ok {
		t.Error("saved data has no DataVersion")
	}
	data, _ := nbt.Get[nbt.Compound](root, "data")
	events, _ := nbt.Get[nbt.List](data, "events")
	return events.Items
}
