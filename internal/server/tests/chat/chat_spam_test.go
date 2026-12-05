package chat

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// spamKickText is the Disconnect payload a spam kick carries.
func spamKickText() []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{Translate: "disconnect.spam"})
	return b.Bytes()
}

// readSpamKick reads until the spam kick and returns how many packets of id
// came before it. The server closes with the burst's tail unread, and the
// resulting reset can discard the Disconnect still in flight, so a reset after
// at least one counted packet stands for the kick; a connection that goes
// quiet instead fails.
func readSpamKick(t *testing.T, c *servertest.Client, id int32) int {
	t.Helper()
	counted := 0
	for {
		got, data, err := c.ReadBy(time.Now().Add(servertest.ExpectTimeout))
		if err != nil {
			if errors.Is(err, servertest.ErrWaitOver) || counted == 0 {
				t.Fatalf("the burst brought no disconnect.spam (%d counted before: %v)", counted, err)
			}
			return counted
		}
		switch got {
		case id:
			counted++
		case protocol.IDPlayKeepAlive:
			c.AnswerKeepAlive(data)
		case protocol.IDPlayDisconnect:
			if !bytes.Equal(data, spamKickText()) {
				t.Errorf("the kick's disconnect = % X, want the disconnect.spam text", data)
			}
			return counted
		}
	}
}

func TestSpamKicks(t *testing.T) {
	tests := []struct {
		name  string
		write func(c *servertest.Client, round int) error
		reply int32
		want  string
	}{
		{"chat", func(c *servertest.Client, round int) error { return c.WriteChat(fmt.Sprintf("spam %d", round)) },
			protocol.IDPlayPlayerChat, "no chat echo arrived before the kick"},
		{"command", func(c *servertest.Client, round int) error { return c.WriteChatCommand("nosuchcommand") },
			protocol.IDPlaySystemChat, "no command failure arrived before the kick"},
	}
	cfg := config.Default()
	cfg.OnlineMode = false
	_, connect := servertest.Start(t, cfg)
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := connect().Join(fmt.Sprintf("Testificate%d", i))

			for round := range 20 {
				if err := tt.write(c, round); err != nil {
					break
				}
			}

			if readSpamKick(t, c, tt.reply) == 0 {
				t.Fatal(tt.want)
			}

			c.Disconnect()
		})
	}
}

func TestChatBurstKeepsTheConnection(t *testing.T) {
	tests := []struct {
		name  string
		ops   bool
		count int
		kick  string
	}{
		{"below the threshold", false, 9, "nine messages kicked the player: % X"},
		{"operator", true, 20, "an operator was kicked for spamming: % X"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := config.Default()
			cfg.OnlineMode = false

			var opts []func(*server.Server)
			if tt.ops {
				opts = append(opts, servertest.OpsListing(t, "Testificate"))
			}
			srv, c := servertest.Join(t, cfg, "Testificate", opts...)

			for round := range tt.count {
				c.Chat(fmt.Sprintf("spam %d", round))
			}

			echoes := 0
			c.ReadTicks(srv, 0, func(id int32, data []byte) bool {
				switch id {
				case protocol.IDPlayPlayerChat:
					echoes++
				case protocol.IDPlayDisconnect:
					t.Fatalf(tt.kick, data)
				}
				return false
			})
			if echoes != tt.count {
				t.Errorf("the player read %d of their own echoes, want %d", echoes, tt.count)
			}

			c.Disconnect()
		})
	}
}
