package commands

import (
	"bytes"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

func readFeedback(t *testing.T, data []byte) protocol.Text {
	t.Helper()
	r := protocol.NewReader(data)
	text, ok := protocol.ReadText(r)
	if !ok || r.Err() != nil {
		t.Fatalf("feedback = % X, which is no text component", data)
	}
	if overlay := r.ReadBool(); overlay {
		t.Fatalf("feedback = % X, sent to the action bar", data)
	}
	return text
}

func expectSample(t *testing.T, c *servertest.Client) int64 {
	t.Helper()
	text := readFeedback(t, c.ExpectPlay(protocol.IDPlaySystemChat))
	if text.Translate != "commands.random.sample.success" || len(text.With) != 1 || text.With[0].Number == nil {
		t.Fatalf("sample reply = %+v, want commands.random.sample.success with the value", text)
	}
	return *text.With[0].Number
}

func expectBareFailure(t *testing.T, c *servertest.Client, key string) {
	t.Helper()
	want := servertest.CommandErrorMessageForTest(key)
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, want) {
		t.Errorf("failure = % X, want % X", got, want)
	}
}

func expectResetReply(t *testing.T, c *servertest.Client, id string) {
	t.Helper()
	text := readFeedback(t, c.ExpectPlay(protocol.IDPlaySystemChat))
	if text.Translate != "commands.random.reset.success" ||
		len(text.With) != 1 || text.With[0].Text != id {
		t.Errorf("reset reply = %+v, want commands.random.reset.success with %s", text, id)
	}
}

func TestRandomValueDrawsFromTheWorldsDice(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	_, connect := servertest.Start(t, cfg)

	draw := func(name string, command string, lo, hi int64) {
		t.Run(name, func(t *testing.T) {
			c := connect().Join("Testificate")
			defer c.Disconnect()

			c.ChatCommand(command)
			v := expectSample(t, c)
			if v < lo || v > hi {
				t.Errorf("%s drew %d, want one in [%d, %d]", command, v, lo, hi)
			}
		})
	}
	draw("both ends", "random value 1..2", 1, 2)
	draw("negative numbers", "random value -3..-1", -3, -1)
	draw("open maximum", "random value 5..", 5, 2147483647)
	draw("open minimum under the cap", "random value -3..2147483643", -3, 2147483643)
}

func TestRandomRefusesDegenerateRanges(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	_, connect := servertest.Start(t, cfg)

	refuse := func(name string, command string, key string) {
		t.Run(name, func(t *testing.T) {
			c := connect().Join("Testificate")
			defer c.Disconnect()

			c.ChatCommand(command)
			expectBareFailure(t, c, key)
		})
	}
	refuse("a lone number", "random value 5", "commands.random.error.range_too_small")
	refuse("the span at the cap", "random value 0..2147483647", "commands.random.error.range_too_large")
}

func TestRandomRangeParseErrors(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	for _, tc := range []struct {
		name    string
		command string
		key     string
		cursor  int
	}{
		{"a word that names no number", "random value a..b", "argument.range.empty",
			strings.Index("random value a..b", "a..b")},
		{"no ends at all", "random value ..", "argument.range.empty",
			strings.Index("random value ..", "..")},
		{"a minimum above the maximum", "random value 6..1", "argument.range.swapped",
			strings.Index("random value 6..1", "6..1")},
		{"a tail the reading stops at", "random value 1..x", "command.expected.separator",
			strings.Index("random value 1..x", "x")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.ChatCommand(tc.command)
			c.ExpectCommandError(
				servertest.CommandErrorMessageForTest(tc.key),
				servertest.CommandErrorContextForTest(tc.command, tc.cursor))
		})
	}
	c.Disconnect()
}

func TestRandomSequences(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	_, c := servertest.Join(t, cfg, "Alice", servertest.OpsListing(t, "Alice"))

	c.ChatCommand("seed")
	seedText := readFeedback(t, c.ExpectPlay(protocol.IDPlaySystemChat))
	seed := servertest.SeedFromFeedback(t, seedText)
	sequence := world.NewRandomSequence(seed, "minecraft:kdice")
	const lo, hi = int32(0), int32(1 << 24)
	const span = "0..16777216"

	first := sequence.NextIntBetween(lo, hi)
	c.ChatCommand("random value " + span + " minecraft:kdice")
	if got := expectSample(t, c); got != int64(first) {
		t.Errorf("the first named draw was %d, want %d", got, first)
	}
	second := sequence.NextIntBetween(lo, hi)
	c.ChatCommand("random value " + span + " minecraft:kdice")
	if got := expectSample(t, c); got != int64(second) {
		t.Errorf("the second named draw was %d, want %d", got, second)
	}

	third := sequence.NextIntBetween(lo, hi)
	c.ChatCommand("random roll " + span + " minecraft:kdice")
	expectRollBroadcast(t, c, servertest.PlayerDisplayComponent("Alice"), int64(third), int64(lo), int64(hi))

	fourth := sequence.NextIntBetween(lo, hi)
	c.ChatCommand("random value " + span + " kdice")
	if got := expectSample(t, c); got != int64(fourth) {
		t.Errorf("the unqualified draw was %d, want %d", got, fourth)
	}

	restarted := world.NewRandomSequence(seed^42, "minecraft:kdice")
	afterReset := restarted.NextIntBetween(lo, hi)
	c.ChatCommand("random reset minecraft:kdice 42")
	expectResetReply(t, c, "minecraft:kdice")
	c.ChatCommand("random value " + span + " minecraft:kdice")
	if got := expectSample(t, c); got != int64(afterReset) {
		t.Errorf("the draw after the reset was %d, want %d", got, afterReset)
	}

	c.ChatCommand("random value 1..1 minecraft:halfformed")
	expectBareFailure(t, c, "commands.random.error.range_too_small")

	c.ChatCommand("random reset *")
	text := readFeedback(t, c.ExpectPlay(protocol.IDPlaySystemChat))
	if text.Translate != "commands.random.reset.all.success" ||
		len(text.With) != 1 || text.With[0].Number == nil || *text.With[0].Number != 2 {
		t.Errorf("reset-all reply = %+v, want commands.random.reset.all.success with 2", text)
	}

	c.ChatCommand("random reset minecraft:neverdrawn")
	expectResetReply(t, c, "minecraft:neverdrawn")
	c.ChatCommand("random reset *")
	text = readFeedback(t, c.ExpectPlay(protocol.IDPlaySystemChat))
	if text.Translate != "commands.random.reset.all.success" || *text.With[0].Number != 1 {
		t.Errorf("second reset-all reply = %+v, want commands.random.reset.all.success with 1", text)
	}
	c.Disconnect()
}

func TestRandomRollBroadcastsToEveryPlayer(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	_, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Alice"))

	alice := connect().Join("Alice")
	bob := connect().Join("Bob")
	alice.ExpectPlayerAdded("Bob")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Bob")

	alice.ChatCommand("seed")
	seedText := readFeedback(t, alice.ExpectPlay(protocol.IDPlaySystemChat))
	seed := servertest.SeedFromFeedback(t, seedText)
	first := world.NewRandomSequence(seed, "minecraft:poker").NextIntBetween(1, 6)

	alice.ChatCommand("random roll 1..6 minecraft:poker")
	expectRollBroadcast(t, alice, servertest.PlayerDisplayComponent("Alice"), int64(first), 1, 6)
	expectRollBroadcast(t, bob, servertest.PlayerDisplayComponent("Alice"), int64(first), 1, 6)

	bob.ChatCommand("random roll 20..20")
	expectBareFailure(t, bob, "commands.random.error.range_too_small")

	bob.ChatCommand("random roll 1..6")
	expectRollBroadcast(t, bob, servertest.PlayerDisplayComponent("Bob"), 0, 1, 6)
	expectRollBroadcast(t, alice, servertest.PlayerDisplayComponent("Bob"), 0, 1, 6)

	alice.Disconnect()
	bob.Disconnect()
}

func expectRollBroadcast(t *testing.T, c *servertest.Client, thrower protocol.Text, wantValue, lo, hi int64) {
	t.Helper()
	text := readFeedback(t, c.ExpectPlay(protocol.IDPlaySystemChat))
	if text.Translate != "commands.random.roll" || len(text.With) != 4 {
		t.Fatalf("roll broadcast = %+v, want commands.random.roll with thrower and bounds", text)
	}
	if !textMatches(text.With[0], thrower) {
		t.Errorf("roll broadcast names %s, want %s", renderText(text.With[0]), renderText(thrower))
	}
	if text.With[1].Number == nil {
		t.Fatalf("roll broadcast value = %+v, want a whole number", text.With[1])
	}
	v := *text.With[1].Number
	if wantValue != 0 {
		if v != wantValue {
			t.Errorf("roll broadcast value = %d, want %d", v, wantValue)
		}
	} else if v < lo || v > hi {
		t.Errorf("roll broadcast value = %d, want one in [%d, %d]", v, lo, hi)
	}
	if !textMatches(text.With[2], servertest.NumberText(lo)) || !textMatches(text.With[3], servertest.NumberText(hi)) {
		t.Errorf("roll broadcast bounds = %s..%s, want %d..%d",
			renderText(text.With[2]), renderText(text.With[3]), lo, hi)
	}
}

func textMatches(a, b protocol.Text) bool {
	var wa, wb protocol.Buffer
	wa.PutText(a)
	wb.PutText(b)
	return bytes.Equal(wa.Bytes(), wb.Bytes())
}

func renderText(t protocol.Text) string {
	return t.Plain()
}

func TestRandomGatesItsSequencesBehindOps(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	_, c := servertest.Join(t, cfg, "Testificate")

	c.ChatCommand("random value 1..2")
	if v := expectSample(t, c); v != 1 && v != 2 {
		t.Errorf("the bare draw was %d, want the one the die threw", v)
	}

	c.ChatCommand("random reset *")
	c.ExpectCommandError(
		servertest.CommandErrorMessageForTest("command.unknown.argument"),
		servertest.CommandErrorContextForTest("random reset *", strings.Index("random reset *", "reset")))
	c.ChatCommand("random value 1..2 minecraft:sneaky")
	c.ExpectCommandError(
		servertest.CommandErrorMessageForTest("command.unknown.argument"),
		servertest.CommandErrorContextForTest("random value 1..2 minecraft:sneaky",
			strings.Index("random value 1..2 minecraft:sneaky", "minecraft:sneaky")))
	c.Disconnect()
}
