package admin

import (
	"encoding/binary"
	"github.com/golem-mc/golem/internal/server/servertest"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server"
)

const (
	rconPacketAuth    = 3
	rconPacketCommand = 2
	rconPacketLogin   = 2
	rconPacketOutput  = 0
)

type rconConn struct {
	t    *testing.T
	conn net.Conn
}

func dialRcon(t *testing.T, srv *server.Server) *rconConn {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { listener.Close() })

	served := make(chan struct{})
	go func() {
		defer close(served)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		srv.ServeRcon(conn)
	}()

	conn, err := net.DialTimeout("tcp", listener.Addr().String(), 5*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() {
		conn.Close()
		<-served
	})
	return &rconConn{t: t, conn: conn}
}

func (c *rconConn) send(id, typ int32, payload string) {
	c.t.Helper()
	frame := make([]byte, 0, 14+len(payload))
	var field [4]byte
	binary.LittleEndian.PutUint32(field[:], uint32(8+len(payload)+2))
	frame = append(frame, field[:]...)
	binary.LittleEndian.PutUint32(field[:], uint32(id))
	frame = append(frame, field[:]...)
	binary.LittleEndian.PutUint32(field[:], uint32(typ))
	frame = append(frame, field[:]...)
	frame = append(frame, payload...)
	frame = append(frame, 0, 0)
	if _, err := c.conn.Write(frame); err != nil {
		c.t.Fatalf("write rcon packet: %v", err)
	}
}

func (c *rconConn) sendShort(id, typ int32) {
	c.t.Helper()
	frame := make([]byte, 0, 12)
	var field [4]byte
	for _, word := range []uint32{8, uint32(id), uint32(typ)} {
		binary.LittleEndian.PutUint32(field[:], word)
		frame = append(frame, field[:]...)
	}
	if _, err := c.conn.Write(frame); err != nil {
		c.t.Fatalf("write short rcon packet: %v", err)
	}
}

type rconPacket struct {
	id      int32
	typ     int32
	payload string
}

func (c *rconConn) receive() rconPacket {
	c.t.Helper()
	if err := c.conn.SetReadDeadline(time.Now().Add(servertest.ExpectTimeout)); err != nil {
		c.t.Fatalf("read deadline: %v", err)
	}
	var head [4]byte
	if _, err := io.ReadFull(c.conn, head[:]); err != nil {
		c.t.Fatalf("read rcon packet: %v", err)
	}
	length := int(binary.LittleEndian.Uint32(head[:]))
	if length < 10 {
		c.t.Fatalf("rcon packet length = %d, want room for the tail", length)
	}
	frame := make([]byte, length)
	if _, err := io.ReadFull(c.conn, frame); err != nil {
		c.t.Fatalf("read rcon packet body: %v", err)
	}
	if len(frame) < 2 || frame[len(frame)-1] != 0 || frame[len(frame)-2] != 0 {
		c.t.Fatalf("rcon packet tail = % X, want two null bytes", frame[len(frame)-2:])
	}
	p := rconPacket{
		id:  int32(binary.LittleEndian.Uint32(frame[0:4])),
		typ: int32(binary.LittleEndian.Uint32(frame[4:8])),
	}
	payload := frame[8:]
	if nul := byteIndex(payload, 0); nul >= 0 {
		payload = payload[:nul]
	}
	p.payload = string(payload)
	return p
}

func byteIndex(b []byte, want byte) int {
	for i, c := range b {
		if c == want {
			return i
		}
	}
	return -1
}

func rconStart(t *testing.T) (*server.Server, *rconConn) {
	t.Helper()
	cfg := config.Default()
	cfg.EnableRcon = true
	cfg.RconPassword = "sesame"
	srv, _ := servertest.Start(t, cfg)
	return srv, dialRcon(t, srv)
}

func TestRconAnswersItsRequests(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T, c *rconConn)
	}{
		{"login runs a command", func(t *testing.T, c *rconConn) {
			c.send(1, rconPacketCommand, "list")
			if got := c.receive(); got.id != -1 || got.typ != rconPacketLogin || got.payload != "" {
				t.Errorf("unauthenticated command answered %+v, want id -1, type 2, no payload", got)
			}

			c.send(2, rconPacketAuth, "sesame")
			if got := c.receive(); got.id != 2 || got.typ != rconPacketLogin || got.payload != "" {
				t.Errorf("login answered %+v, want the id echoed, type 2, no payload", got)
			}

			c.send(3, rconPacketCommand, "list")
			want := "There are 0 of a max of 20 players online: "
			if got := c.receive(); got.id != 3 || got.typ != rconPacketOutput || got.payload != want {
				t.Errorf("list answered %+v, want id 3, type 0, %q", got, want)
			}
		}},
		{"wrong password", func(t *testing.T, c *rconConn) {
			c.send(1, rconPacketAuth, "open sesame")
			if got := c.receive(); got.id != -1 || got.typ != rconPacketLogin || got.payload != "" {
				t.Errorf("wrong password answered %+v, want id -1, type 2, no payload", got)
			}

			c.send(2, rconPacketAuth, "sesame")
			if got := c.receive(); got.id != 2 || got.typ != rconPacketLogin {
				t.Errorf("login after a refused one answered %+v, want the id echoed", got)
			}

			c.send(3, 5, "hi")
			if got := c.receive(); got.id != 3 || got.typ != rconPacketOutput || got.payload != "Unknown request 5" {
				t.Errorf("unknown request answered %+v, want %q", got, "Unknown request 5")
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, c := rconStart(t)
			tt.run(t, c)
		})
	}
}

func TestRconRunsCommandsAsTheRconSource(t *testing.T) {
	t.Parallel()
	ops := filepath.Join(t.TempDir(), "ops.json")
	cfg := config.Default()
	cfg.OnlineMode = false // in offline mode a typed name resolves to a profile
	cfg.EnableRcon = true
	cfg.RconPassword = "sesame"
	srv, _ := servertest.Start(t, cfg, func(s *server.Server) { s.SetOpsFile(ops) })
	c := dialRcon(t, srv)

	c.send(1, rconPacketAuth, "sesame")
	if got := c.receive(); got.id != 1 {
		t.Fatalf("login answered id %d, want 1", got.id)
	}

	c.send(2, rconPacketCommand, "op Steve")
	if got := c.receive(); got.id != 2 || got.typ != rconPacketOutput || got.payload != "Made Steve a server operator" {
		t.Errorf("op Steve answered %+v, want the console feedback", got)
	}
	list, err := os.ReadFile(ops)
	if err != nil {
		t.Fatalf("read ops.json: %v", err)
	}
	if !strings.Contains(string(list), "Steve") {
		t.Errorf("ops.json = %s, want Steve listed", list)
	}

	c.send(3, rconPacketCommand, "nonsense")
	var want strings.Builder
	for _, out := range srv.RunLine("nonsense") {
		want.WriteString(out.Plain())
	}
	if got := c.receive(); got.id != 3 || got.typ != rconPacketOutput || got.payload != want.String() {
		t.Errorf("nonsense answered %+v, want the lines RunLine answers: %q", got, want.String())
	}
	if !strings.Contains(want.String(), "or incomplete command") {
		t.Errorf("the refusal %q does not look like the unknown-command answer", want.String())
	}

	c.send(4, rconPacketCommand, "say hi")
	if got := c.receive(); got.id != 4 || got.typ != rconPacketOutput || got.payload != "" {
		t.Errorf("say answered %+v, want an empty answer", got)
	}
}

func TestRconAdminEchoFollowsTheProperty(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.EnableRcon = true
	cfg.RconPassword = "sesame"
	cfg.BroadcastRconToOps = false
	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Alice"))
	alice := servertest.JoinFeedbackWorld(t, connect, "Alice", nil)

	c := dialRcon(t, srv)
	c.send(1, rconPacketAuth, "sesame")
	if got := c.receive(); got.id != 1 {
		t.Fatalf("login answered id %d, want 1", got.id)
	}
	c.send(2, rconPacketCommand, "op Steve")
	if got := c.receive(); got.id != 2 {
		t.Fatalf("op answered id %d, want 2", got.id)
	}

	servertest.AwaitNoSystemChat(t, alice)
}

func TestConsoleAdminEchoFollowsTheProperty(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.BroadcastConsoleToOps = false
	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Alice"))
	alice := servertest.JoinFeedbackWorld(t, connect, "Alice", nil)

	srv.RunLine("op Steve")

	servertest.AwaitNoSystemChat(t, alice)
}
