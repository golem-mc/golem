package network

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestPlayToConfigReconfiguration(t *testing.T) {
	t.Parallel()

	t.Run("unexpected_ack_disconnects", func(t *testing.T) {
		t.Parallel()
		srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Testificate")
		c.Send(protocol.IDPlayAckConfiguration, nil)

		var want protocol.Buffer
		want.PutText(protocol.Text{
			Translate: "disconnect.genericReason",
			With:      []protocol.Text{{Text: "Internal Exception: java.lang.IllegalStateException: Client acknowledged config, but none was requested"}},
		})
		if reason := c.ExpectPlay(protocol.IDPlayDisconnect); !bytes.Equal(reason, want.Bytes()) {
			t.Errorf("disconnect reason % X, want % X", reason, want.Bytes())
		}
		servertest.WaitFor(t, srv, 100, func() bool { return srv.PlayerCount() == 0 })
	})

	t.Run("reconfigure_and_return_to_play", func(t *testing.T) {
		t.Parallel()
		srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Testificate")

		if !srv.SwitchToConfig("Testificate") {
			t.Fatal("SwitchToConfig returned false")
		}
		if got := srv.PlayerCount(); got != 0 {
			t.Fatalf("PlayerCount after SwitchToConfig = %d, want 0", got)
		}
		if payload := c.ExpectPlay(protocol.IDPlayStartConfiguration); len(payload) != 0 {
			t.Fatalf("start_configuration payload len = %d, want 0", len(payload))
		}

		c.Send(protocol.IDPlayClientTickEnd, nil)
		c.Send(protocol.IDPlayAckConfiguration, nil)

		servertest.WaitFor(t, srv, 100, func() bool { return srv.InConfig("Testificate") })
		c.Playing = false

		if !srv.ResetChat("Testificate") {
			t.Fatal("ResetChat returned false")
		}
		if payload := c.Expect(protocol.IDConfigResetChat); len(payload) != 0 {
			t.Fatalf("reset_chat payload len = %d, want 0", len(payload))
		}

		if !srv.ReturnToWorld("Testificate") {
			t.Fatal("ReturnToWorld returned false")
		}
		if payload := c.Expect(protocol.IDConfigFinish); len(payload) != 0 {
			t.Fatalf("finish_configuration payload len = %d, want 0", len(payload))
		}

		c.Send(protocol.IDConfigFinishAck, nil)
		c.Playing = true
		c.EnterWorld("Testificate")

		if got := srv.PlayerCount(); got != 1 {
			t.Fatalf("PlayerCount after re-entering Play = %d, want 1", got)
		}
		if srv.InConfig("Testificate") {
			t.Fatal("player still listed in configuration after returning to Play")
		}

		const pingToken int64 = 424242
		c.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(pingToken) })
		resp := c.ExpectPlay(protocol.IDPlayPingResponse)
		if got := protocol.NewReader(resp).ReadI64(); got != pingToken {
			t.Fatalf("pong timestamp = %d, want %d", got, pingToken)
		}
	})
}
