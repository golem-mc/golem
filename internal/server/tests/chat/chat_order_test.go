package chat

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func successFeedbackBytes(key string) []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{Translate: key})
	b.PutBool(false) // in the chat window, not over the hotbar
	return b.Bytes()
}

func TestCommandFailureKeepsItsPlaceBeforeASuccess(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	failure := servertest.CommandErrorMessageForTest("command.unknown.command")
	success := successFeedbackBytes("commands.banlist.none")

	for round := range 60 {
		c.ChatCommand("nosuchcommand")
		c.ChatCommand("banlist")

		var failed, succeeded bool
		c.SettleAndCollect(func(id int32, data []byte) {
			if id != protocol.IDPlaySystemChat {
				return
			}
			switch {
			case !failed && bytes.Equal(data, failure):
				failed = true
			case !succeeded && bytes.Equal(data, success):
				if !failed {
					t.Fatalf("round %d: the success arrived before the earlier command's failure", round)
				}
				succeeded = true
			}
		})
		if !failed || !succeeded {
			t.Fatalf("round %d: failure and success read = %v, %v, want both", round, failed, succeeded)
		}
	}

	c.Disconnect()
}
