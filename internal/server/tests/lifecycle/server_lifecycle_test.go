package lifecycle

import (
	"net"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

type deadlineConn struct {
	net.Conn
	mu       sync.Mutex
	deadline time.Time
}

func (c *deadlineConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.deadline = t
	c.mu.Unlock()
	return c.Conn.SetReadDeadline(t)
}

func (c *deadlineConn) readDeadline() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.deadline
}

func dialThrough[C net.Conn](t *testing.T, srv *server.Server, wrap func(net.Conn) C) (*servertest.Client, C) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { listener.Close() })

	accepted := make(chan C, 1)
	served := make(chan struct{})
	go func() {
		defer close(served)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		wrapped := wrap(conn)
		accepted <- wrapped
		srv.HandleConnection(wrapped)
	}()

	conn, err := net.DialTimeout("tcp", listener.Addr().String(), 5*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() {
		conn.Close()
		<-served
	})
	c := &servertest.Client{T: t, Conn: protocol.NewConn(conn), Raw: conn, Served: served, ViewAsk: 4}
	select {
	case wrapped := <-accepted:
		return c, wrapped
	case <-time.After(servertest.ExpectTimeout):
		t.Fatal("the server accepted no connection")
		panic("unreachable")
	}
}

func TestPlayerStaysConnected(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Join(t, cfg, "Testificate")
	servertest.HoldKeepAlive(t, srv, servertest.KeepAliveWaitTicks)

	var answered int
	reader := servertest.TickReader{T: c.T, Conn: c.Conn, ReadBy: c.ReadBy, Unread: c.Unread}
	reader.AnswerKeepAlive = func(data []byte) {
		answered++
		c.AnswerKeepAlive(data)
	}
	servertest.ReadTicksVia(reader, srv, 100, func(int32, []byte) bool { return false })
	if answered == 0 {
		t.Fatal("server never sent a keep-alive")
	}
	if got := srv.PlayerCount(); got != 1 {
		t.Errorf("player count = %d, want 1", got)
	}

	servertest.RunTicks(t, srv, servertest.KeepAliveWaitTicks+2)
	servertest.AwaitServed(t, c.Served)
	if got := srv.PlayerCount(); got != 0 {
		t.Errorf("player count = %d, want 0 after the timeout", got)
	}
}

func TestPlayerLeaves(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Dial(t, cfg)
	c.Login("Testificate")
	c.Configure()
	c.Expect(protocol.IDPlayLogin)

	if got := srv.PlayerCount(); got != 1 {
		t.Fatalf("player count = %d, want 1", got)
	}

	c.Conn.Close()
	servertest.AwaitServed(t, c.Served)
	if got := srv.PlayerCount(); got != 0 {
		t.Errorf("player count = %d, want 0 after the leave", got)
	}
}

func TestStopCommandDisconnectsPlayers(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, _, alice := servertest.AdminSolo(t, cfg)

	srv.RunLine("stop")
	select {
	case <-srv.StopRequested():
	case <-time.After(servertest.ExpectTimeout):
		t.Fatal("the stop was not requested")
	}
	srv.Shutdown()

	alice.ExpectPlay(protocol.IDPlaySystemChat)
	servertest.ExpectDisconnect(t, alice, protocol.Text{Translate: "multiplayer.disconnect.server_shutdown"})
}

type stallingConn struct {
	net.Conn
	mu       sync.Mutex
	stalled  bool
	deadline time.Time
	release  chan struct{}
	once     sync.Once
}

func (c *stallingConn) stall() {
	c.mu.Lock()
	c.stalled = true
	c.mu.Unlock()
}

func (c *stallingConn) unblock() { c.once.Do(func() { close(c.release) }) }

func (c *stallingConn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	c.deadline = t
	c.mu.Unlock()
	return c.Conn.SetWriteDeadline(t)
}

func (c *stallingConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	stalled, deadline := c.stalled, c.deadline
	c.mu.Unlock()
	if !stalled {
		return c.Conn.Write(p)
	}
	var expired <-chan time.Time
	if !deadline.IsZero() {
		d := time.Until(deadline)
		if d <= 0 {
			return 0, os.ErrDeadlineExceeded
		}
		timer := time.NewTimer(d)
		defer timer.Stop()
		expired = timer.C
	}
	select {
	case <-c.release:
		return c.Conn.Write(p)
	case <-expired:
		return 0, os.ErrDeadlineExceeded
	}
}

func TestShutdownWhileAPlayerIsConnected(t *testing.T) {
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.SimulationDistance = 16

	srv, c := servertest.Join(t, cfg, "Testificate", func(s *server.Server) {
		s.SetKeepAlive(time.Hour, servertest.DefaultKeepAliveTimeout)
		s.SetTimeSync(0)
	})

	held := make(chan struct{}, 1)
	var taken, drop sync.Once
	release := make(chan struct{})
	srv.HoldChunkTakes(func() {
		taken.Do(func() {
			held <- struct{}{}
			<-release
		})
	})
	t.Cleanup(func() {
		srv.HoldChunkTakes(nil)
		drop.Do(func() { close(release) })
	})

	select {
	case <-held:
	case <-time.After(servertest.ExpectTimeout):
		t.Fatal("the chunk sender made no paced take")
	}

	reached, clientStop := make(chan struct{}), make(chan struct{})
	var stops atomic.Int32
	srv.WatchChunkStops(func() {
		switch stops.Add(1) {
		case 1:
			close(reached)
		case 2:
			close(clientStop)
		}
	})
	t.Cleanup(func() { srv.WatchChunkStops(nil) })

	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		srv.Shutdown()
	}()
	select {
	case <-reached:
	case <-time.After(servertest.ExpectTimeout):
		t.Fatal("the shutdown never reached the sender's stop")
	}

	c.Conn.Close()
	select {
	case <-clientStop:
	case <-time.After(servertest.ExpectTimeout):
		t.Fatal("the leaving client's stop never reached the sender's wait")
	}
	select {
	case <-c.Served:
		t.Error("the leave finished under the sender the shutdown still waited on")
	default:
	}
	drop.Do(func() { close(release) })
	<-stopped
	<-c.Served
}
