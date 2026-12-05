package admin

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
)

// expectTransfer fails unless the next packet the client reads is the
// Transfer packet for the host and port, the reconnect a /transfer hands it.
func expectTransfer(t *testing.T, c *servertest.Client, host string, port int32) {
	t.Helper()
	data := c.ExpectPlay(protocol.IDPlayTransfer)
	r := protocol.NewReader(data)
	gotHost := r.ReadString(32767)
	gotPort := r.ReadVarInt()
	if err := r.Err(); err != nil {
		t.Fatalf("decode transfer packet: %v", err)
	}
	if gotHost != host || gotPort != port {
		t.Errorf("transfer packet = %s:%d, want %s:%d", gotHost, gotPort, host, port)
	}
}

func TestTargetedCommandFeedback(t *testing.T) {
	transferArgs := func(target, host string) func([]protocol.Text) bool {
		return func(with []protocol.Text) bool {
			return len(with) == 3 && with[0].Text == target && with[1].Text == host &&
				with[2].Number != nil && *with[2].Number == 25852
		}
	}
	tests := []struct {
		name    string
		command string
		key     string
		args    func([]protocol.Text) bool
		want    string
		before  func(t *testing.T, alice, bob *servertest.Client)
		after   func(t *testing.T, alice, bob *servertest.Client)
	}{
		{"transfer to a host", "transfer 127.0.0.1 25852", "commands.transfer.success.single",
			transferArgs("Alice", "127.0.0.1"), "Alice, 127.0.0.1 and 25852",
			func(t *testing.T, alice, bob *servertest.Client) { expectTransfer(t, alice, "127.0.0.1", 25852) }, nil},
		{"transfer another player", "transfer example.org 25852 Bob", "commands.transfer.success.single",
			transferArgs("Bob", "example.org"), "Bob, example.org and 25852",
			func(t *testing.T, alice, bob *servertest.Client) { expectTransfer(t, bob, "example.org", 25852) }, nil},
		{"kick", "kick Bob Bye bye", "commands.kick.success",
			func(with []protocol.Text) bool {
				return len(with) == 2 && with[0].Text == "Bob" && with[1].Text == "Bye bye"
			}, "Bob and Bye bye", nil,
			func(t *testing.T, alice, bob *servertest.Client) {
				servertest.ExpectDisconnect(t, bob, protocol.Text{Text: "Bye bye"})
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := config.Default()
			cfg.OnlineMode = false
			_, _, alice, bob := servertest.AdminPair(t, cfg, servertest.WriteAdminFiles(t, nil, nil, nil))

			alice.ChatCommand(tt.command)
			if tt.before != nil {
				tt.before(t, alice, bob)
			}
			feedback := servertest.FeedbackComponent(t, alice)
			if feedback.Translate != tt.key {
				t.Fatalf("feedback key = %q, want %s", feedback.Translate, tt.key)
			}
			if !tt.args(feedback.With) {
				t.Errorf("feedback args = %+v, want %s", feedback.With, tt.want)
			}
			if tt.after != nil {
				tt.after(t, alice, bob)
			}

			alice.Disconnect()
		})
	}
}

// TestTransferNeedsAnOperator checks the refusal a non-op meets: vanilla's
// tree never offers them the command, so the server answers it as an
// unknown one at the first word.
func TestTransferNeedsAnOperator(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	_, _, _, bob := servertest.AdminPair(t, cfg, servertest.WriteAdminFiles(t, nil, nil, nil))

	bob.ChatCommand("transfer 127.0.0.1 25852")
	bob.ExpectCommandError(
		servertest.CommandErrorMessageForTest("command.unknown.command"),
		servertest.CommandErrorContextForTest("transfer 127.0.0.1 25852", 0),
	)

	bob.Disconnect()
}

// TestTransferRefusals checks the refusals the parser raises, each with the
// error and the context line the vanilla server answers it with: a
// port outside the 1..65535 range, and a quoted hostname whose quote never
// closes.
func TestTransferRefusals(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	_, _, alice, _ := servertest.AdminPair(t, cfg, servertest.WriteAdminFiles(t, nil, nil, nil))

	for _, tc := range []struct {
		input  string
		key    string
		with   []string
		cursor int
	}{
		{"transfer 127.0.0.1 0", "argument.integer.low", []string{"1", "0"}, 19},
		{"transfer 127.0.0.1 65536", "argument.integer.big", []string{"65535", "65536"}, 19},
		{`transfer "unterminated 25565`, "parsing.quote.expected.end", nil, len(`transfer "unterminated 25565`)},
	} {
		alice.ChatCommand(tc.input)
		alice.ExpectCommandError(
			servertest.CommandErrorMessageForTest(tc.key, tc.with...),
			servertest.CommandErrorContextForTest(tc.input, tc.cursor),
		)
		alice.Settle()
	}

	alice.Disconnect()
}
