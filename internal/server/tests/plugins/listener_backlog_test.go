package plugins_test

import (
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/plugin"
)

func TestPluginMoveListenerKeepsUpWithSlowTicks(t *testing.T) {
	var host plugin.Server
	srv := servertest.NewTestServerWithPlugins(t, servertest.BlockTestConfig(),
		[]plugin.Registration{{Name: "afk", Plugin: &testPlugin{enable: func(s plugin.Server) error { host = s; return nil }}}})
	c := servertest.DialServer(t, srv)
	c.Join("Mover")
	srv.SetKeepAlive(200*time.Millisecond, 15*time.Second)
	ready := make(chan struct{})
	host.Scheduler().RunTask(func() {
		plugin.Listen(host, func(*plugin.PlayerMoveEvent) {})
		host.Scheduler().RunTimer(0, 1, func() { time.Sleep(80 * time.Millisecond) })
		close(ready)
	})
	<-ready
	from := c.Pos()
	for i := range 100 {
		c.MoveToGrounded(from.X+0.1*float64(i%2), from.Y, from.Z, 0, 0, true)
		for range c.Packets(50 * time.Millisecond) {
		}
	}
	sent := srv.TicksRun()
	c.ChatCommand("list")
	for id := range c.Packets(10 * time.Second) {
		if id != protocol.IDPlaySystemChat {
			continue
		}
		if took := srv.TicksRun() - sent; took > 3 {
			t.Fatalf("the command behind the moves was answered %d ticks after it was sent, want at most 3", took)
		}
		ping := make(chan time.Duration, 1)
		host.Scheduler().RunTask(func() { ping <- host.Players()[0].Ping() })
		if got := <-ping; got >= 40*time.Millisecond {
			t.Errorf("ping = %v, want the round trip without the tick it was sent in", got)
		}
		return
	}
	t.Fatal("the command behind the moves was not answered")
}
