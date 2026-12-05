package sleep

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

func sleepPair(t *testing.T, setup ...func(*server.Server)) (*server.Server, *servertest.Client, *servertest.Client) {
	t.Helper()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig(), append([]func(*server.Server){servertest.NoTimeSync}, setup...)...)
	srv.StopTick()
	a := connect().Join("Actor")
	b := connect().Join("Watcher")
	return srv, a, b
}

func expectSleepChatKey(t *testing.T, c *servertest.Client, key string) []byte {
	t.Helper()
	for {
		data := c.NextSystemChat()
		if bytes.Contains(data, []byte(key)) {
			return data
		}
	}
}

func passTheNight(srv *server.Server) {
	for range sleepTicksToSkip + 1 {
		srv.TickSleeping()
	}
}

func requireNightHeld(t *testing.T, srv *server.Server) {
	t.Helper()
	if _, dayTime := srv.Time(); dayTime == 24000 {
		t.Fatal("the night passed")
	}
}

func TestAJoinWhileSomeoneSleepsRaisesTheShareNeeded(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig(), servertest.NoTimeSync)
	srv.StopTick()
	a := connect().Join("Actor")
	a.ExpectSleepStarted(srv, 6.5, 0.5, 0)

	connect().Join("Watcher")

	want := servertest.SystemChatPayload("sleep.players_sleeping", true, protocol.Text{Text: "1"}, protocol.Text{Text: "2"})
	if got := expectSleepChatKey(t, a, "sleep.players_sleeping"); !bytes.Equal(got, want) {
		t.Errorf("the sleeper was told % X, want % X", got, want)
	}
	passTheNight(srv)
	requireNightHeld(t, srv)
	if !srv.Sleeping("Actor") {
		t.Error("the sleeper was woken though the night did not pass")
	}
}

func TestAPlayerInTheNetherIsNotCountedForTheNight(t *testing.T) {
	t.Parallel()
	srv, a, b := sleepPair(t)
	srv.MovePlayerToDimension("Watcher", world.NetherName, 85, 40, 85)
	b.Settle()
	b.SystemChatsBeforeSettle()
	a.ExpectSleepStarted(srv, 6.5, 0.5, 0)

	for _, chat := range b.SystemChatsBeforeSettle() {
		if bytes.Contains(chat, []byte("sleep.")) {
			t.Errorf("the nether was told of the overworld's sleep: % X", chat)
		}
	}
	passTheNight(srv)
	if _, dayTime := srv.Time(); dayTime != 24000 {
		t.Errorf("the night left the clock at %d, want 24000", dayTime)
	}
}
