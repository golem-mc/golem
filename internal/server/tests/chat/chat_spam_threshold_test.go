package chat

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func spamClient(t *testing.T, chat, command int) (*servertest.Client, func(id int32) (kicked bool, seen int)) {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.ChatSpamThresholdSeconds = chat
	cfg.CommandSpamThresholdSeconds = command

	srv, c := servertest.Join(t, cfg, "Testificate")
	servertest.HoldTicks(t, srv)

	drain := func(id int32) (bool, int) {
		kicked, seen := false, 0
		c.ReadTicks(srv, 0, func(got int32, data []byte) bool {
			switch got {
			case id:
				seen++
			case protocol.IDPlayDisconnect:
				if string(data) != string(spamKickText()) {
					t.Errorf("disconnect = % X, want the disconnect.spam text", data)
				}
				kicked = true
			}
			return false
		})
		return kicked, seen
	}
	return c, drain
}

func TestChatSpamDefaultThresholdAllowsThreeMessages(t *testing.T) {
	t.Parallel()
	c, drain := spamClient(t, 10, 10)
	for i := range 3 {
		c.Chat(fmt.Sprintf("m%d", i))
	}
	kicked, echoes := drain(protocol.IDPlayPlayerChat)
	if kicked || echoes != 3 {
		t.Errorf("kicked = %v, echoes = %d; want no kick and 3 echoes", kicked, echoes)
	}
	c.Disconnect()
}

func TestSpamThresholdZeroNeverKicks(t *testing.T) {
	t.Parallel()
	c, drain := spamClient(t, 0, 0)
	for i := range 30 {
		c.Chat(fmt.Sprintf("m%d", i))
	}
	kicked, echoes := drain(protocol.IDPlayPlayerChat)
	if kicked || echoes != 30 {
		t.Errorf("kicked = %v, echoes = %d; want no kick and 30 echoes", kicked, echoes)
	}
	c.Disconnect()
}

func commandsEvery(t *testing.T, gap, count int) ([]byte, bool) {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.CommandSpamThresholdSeconds = 10
	srv, c := servertest.Join(t, cfg, "Testificate")
	servertest.HoldTicks(t, srv)
	defer c.Disconnect()
	for range count {
		c.ChatCommand("list")
		var reason []byte
		if c.ReadTicks(srv, gap, func(got int32, data []byte) bool {
			if got != protocol.IDPlayDisconnect {
				return false
			}
			reason = data
			return true
		}) {
			return reason, true
		}
	}
	return nil, false
}

func TestCommandsEveryFewTicksKick(t *testing.T) {
	t.Parallel()
	reason, kicked := commandsEvery(t, 10, 40)
	if !kicked {
		t.Fatal("a command every 10 ticks never brought disconnect.spam")
	}
	if !bytes.Equal(reason, spamKickText()) {
		t.Errorf("disconnect = % X, want the disconnect.spam text", reason)
	}
}

func TestCommandsEverySecondAtFullSpeedStay(t *testing.T) {
	t.Parallel()
	if reason, kicked := commandsEvery(t, 20, 30); kicked {
		t.Fatalf("a command every 20 ticks was kicked: % X", reason)
	}
}
