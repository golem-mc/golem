package commands

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

// A successful command with logging allowed hands its line to the other
// operators as vanilla's CommandSourceStack.broadcastToAdmins builds it: a
// grey italic [Name: message] chat.type.admin line, the runner left out, gated
// by send_command_feedback.

// stoneGiveFeedback is the line /give @s stone answers with: one stone, its
// display name, and the display name of whoever received it.
func stoneGiveFeedback(t *testing.T, to protocol.Text) protocol.Text {
	t.Helper()
	stone, ok := registry.ItemID("minecraft:stone")
	if !ok {
		t.Fatal("the registry has no stone")
	}
	key, ok := registry.ItemTranslationKey(stone)
	if !ok {
		t.Fatal("stone has no translation key")
	}
	count := int64(1)
	return protocol.Text{
		Translate: "commands.give.success.single",
		With: []protocol.Text{
			{Number: &count},
			{
				Translate: "chat.square_brackets",
				Color:     registry.RarityOf(stone).Color(),
				With:      []protocol.Text{{Extra: []protocol.Text{{Translate: key}}}},
				HoverItem: &protocol.HoverItem{ID: "minecraft:stone", Count: 1},
			},
			to,
		},
	}
}

func TestCommandFeedbackBroadcast(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	_, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Alice", "Bob"))

	alice := servertest.JoinFeedbackWorld(t, connect, "Alice", nil)
	bob := servertest.JoinFeedbackWorld(t, connect, "Bob", []*servertest.Client{alice})
	charlie := servertest.JoinFeedbackWorld(t, connect, "Charlie", []*servertest.Client{alice, bob})

	// The rule row goes last: it leaves send_command_feedback off.
	for _, tc := range []struct {
		name    string
		command string
		ruleOff bool
	}{
		{"reaches the other operator", "give @s stone", false},
		{"execute as echoes under the entity", "execute as @s run give @s stone", false},
		{"silenced by send_command_feedback", "give @s stone", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.ruleOff {
				alice.ChatCommand("gamerule send_command_feedback false")
				alice.Settle()
				alice.ChatCommand(tc.command)
				alice.Settle()

				servertest.AwaitNoSystemChat(t, bob)
				servertest.AwaitNoSystemChat(t, charlie)
				return
			}
			alice.ChatCommand(tc.command)
			feedback := stoneGiveFeedback(t, servertest.PlayerDisplayComponent("Alice"))
			servertest.AwaitCommandFeedbackText(t, alice, "commands.give.success.single", feedback.With...)
			alice.Settle()

			servertest.AwaitAdminBroadcast(t, bob, servertest.PlayerDisplayComponent("Alice"), feedback)
			servertest.AwaitNoSystemChat(t, alice)
			servertest.AwaitNoSystemChat(t, charlie)
		})
	}

	alice.Disconnect()
	bob.Disconnect()
	charlie.Disconnect()
}

// TestCommandFailuresWearTheErrorForm has an operator run the commands that
// fail without changing anything - an /clear of an empty inventory, and /op and /deop that change nothing - and checks
// each line is the red sendFailure form rather than white success feedback.
// send_command_feedback gates successes alone, so the same failures arrive
// with the rule both on and off.
func TestCommandFailuresWearTheErrorForm(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	expectFailures := func() {
		c.ChatCommand("clear @s")
		c.ExpectCommandFailure(servertest.CommandErrorMessageTextForTest("clear.failed.single", servertest.PlayerDisplayComponent("Testificate")))
		c.ChatCommand("op Testificate")
		c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.op.failed"))
		c.ChatCommand("deop Bob")
		c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.deop.failed"))
	}

	expectFailures()

	c.ChatCommand("gamerule send_command_feedback false")
	c.Settle()
	expectFailures()

	c.Disconnect()
}
