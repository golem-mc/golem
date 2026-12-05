package network

import (
	"bytes"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
)

func settleUnanswered(c *servertest.Client, record func(id int32, data []byte)) {
	c.T.Helper()
	c.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(servertest.SettlePing) })
	deadline := time.Now().Add(servertest.ExpectTimeout)
	for {
		id, data, err := c.ReadBy(deadline)
		if err != nil {
			c.T.Fatalf("waiting for the ping's answer: %v", err)
		}
		switch {
		case servertest.IsPingAnswer(id, data, servertest.SettlePing):
			return
		case id != protocol.IDPlayUpdateTime:
			record(id, data)
		}
	}
}

func disconnectTimeoutText() []byte {
	var want protocol.Buffer
	want.PutText(protocol.Text{Translate: "disconnect.timeout"})
	return want.Bytes()
}

func TestAnUnansweredKeepAliveIsDroppedWithATimeoutMessage(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Join(t, cfg, "Testificate")
	servertest.HoldKeepAlive(t, srv, servertest.KeepAliveWaitTicks)

	var pingTick uint64
	servertest.RunTicks(t, srv, 1)
	settleUnanswered(c, func(id int32, _ []byte) {
		if id == protocol.IDPlayKeepAlive {
			pingTick = srv.TicksRun()
		}
	})
	if pingTick == 0 {
		t.Fatal("the server sent no ping on the first tick of the interval")
	}
	for srv.TicksRun() < pingTick+servertest.KeepAliveWaitTicks-1 {
		servertest.RunTicks(t, srv, 1)
		settleUnanswered(c, func(id int32, _ []byte) {
			if id == protocol.IDPlayDisconnect {
				t.Fatalf("dropped %d ticks after the ping, want it kept for the timeout's %d", srv.TicksRun()-pingTick, servertest.KeepAliveWaitTicks)
			}
		})
	}

	servertest.RunTicks(t, srv, 1)
	for {
		packetID, data, err := c.ReadBy(time.Now().Add(servertest.ExpectTimeout))
		if err != nil {
			t.Fatalf("the tick reaching the timeout brought no Disconnect: %v", err)
		}
		if packetID != protocol.IDPlayDisconnect {
			continue
		}
		if want := disconnectTimeoutText(); !bytes.Equal(data, want) {
			t.Errorf("disconnect reason = % X, want % X", data, want)
		}
		break
	}
	for {
		packetID, _, err := c.ReadBy(time.Now().Add(servertest.ExpectTimeout))
		if err != nil {
			break
		}
		if packetID == protocol.IDPlayDisconnect {
			t.Fatal("a second Disconnect followed the first")
		}
	}
	c.AwaitServed()
}

func TestAWrongKeepAliveIsDroppedAtOnce(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Join(t, cfg, "Testificate")
	servertest.HoldKeepAlive(t, srv, 10*20)

	servertest.RunTicks(t, srv, 1)
	var ping []byte
	settleUnanswered(c, func(id int32, data []byte) {
		if id == protocol.IDPlayKeepAlive {
			ping = data
		}
	})
	if ping == nil {
		t.Fatal("the first tick brought no keep-alive")
	}
	wrong := protocol.NewReader(ping).ReadI64() + 1
	c.Send(protocol.IDPlayKeepAliveIn, func(b *protocol.Buffer) { b.PutI64(wrong) })

	ticks := srv.TicksRun()
	for {
		packetID, data, err := c.ReadBy(time.Now().Add(servertest.ExpectTimeout))
		if err != nil {
			t.Fatalf("the wrong answer brought no Disconnect: %v", err)
		}
		if packetID != protocol.IDPlayDisconnect {
			continue
		}
		if want := disconnectTimeoutText(); !bytes.Equal(data, want) {
			t.Errorf("disconnect reason = % X, want % X", data, want)
		}
		if got := srv.TicksRun(); got != ticks {
			t.Errorf("%d ticks ran before the Disconnect, want none", got-ticks)
		}
		c.AwaitServed()
		return
	}
}

func TestAConfigurationClientIsPingedAndDroppedWhenItStopsAnswering(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Dial(t, cfg)
	servertest.HoldKeepAlive(t, srv, servertest.KeepAliveWaitTicks)
	c.Login("Testificate")

	c.Expect(protocol.IDConfigPluginMessage)
	c.Expect(protocol.IDKnownPacks)

	servertest.RunTicks(t, srv, 1)
	c.Expect(protocol.IDConfigKeepAlive)
	servertest.RunTicks(t, srv, servertest.KeepAliveWaitTicks)
	data := c.Expect(protocol.IDConfigDisconnect)
	if want := disconnectTimeoutText(); !bytes.Equal(data, want) {
		t.Errorf("disconnect reason = % X, want % X", data, want)
	}
	c.AwaitServed()
}

func configFrame(packetID int32, fill func(*protocol.Buffer)) []byte {
	var body protocol.Buffer
	body.PutVarInt(packetID)
	if fill != nil {
		fill(&body)
	}
	var frame protocol.Buffer
	frame.PutVarInt(0)
	frame.PutRaw(body.Bytes())
	var out protocol.Buffer
	out.PutVarInt(int32(frame.Len()))
	out.PutRaw(frame.Bytes())
	return out.Bytes()
}
