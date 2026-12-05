package mobs

import (
	"github.com/golem-mc/golem/internal/server/servertest"

	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
)

func wolfYard(t *testing.T) (*server.Server, *servertest.Client, int32) {
	t.Helper()
	cfg := servertest.MobTestConfig()
	cfg.GameMode = "creative"
	srv, c := servertest.Join(t, cfg, "Builder")
	c.Settle()
	servertest.HoldTicks(t, srv)
	srv.SetOverworldBiome(8, 8, "minecraft:plains")
	id := srv.SpawnMob("minecraft:wolf", 8.5, 64, 8.5)
	if !srv.SetMobNoAI(id) {
		t.Fatal("the wolf is not in the herd")
	}
	return srv, c, id
}

func wolfEvents(t *testing.T, srv *server.Server, c *servertest.Client, id int32, n uint64) []uint8 {
	t.Helper()
	servertest.AwaitTicks(t, srv, n)
	var got []uint8
	c.SettleAndCollect(func(packetID int32, data []byte) {
		if packetID != protocol.IDPlayEntityEvent {
			return
		}
		r := protocol.NewReader(data)
		if r.ReadI32() == id {
			got = append(got, r.ReadU8())
		}
	})
	return got
}

func countStatus(got []uint8, status uint8) int {
	n := 0
	for _, g := range got {
		if g == status {
			n++
		}
	}
	return n
}

func TestAWolfShakesDryAfterLeavingTheWater(t *testing.T) {
	t.Parallel()
	srv, c, id := wolfYard(t)
	srv.SetBlock(8, 64, 8, servertest.MustState(t, "minecraft:water", map[string]string{"level": "0"}))
	if got := wolfEvents(t, srv, c, id, 5); countStatus(got, protocol.EntityStatusWolfStopShake) != countStatus(got, protocol.EntityStatusWolfShake) {
		t.Fatalf("a wolf in water drew events %v, want every shake stopped", got)
	}
	srv.SetBlock(8, 64, 8, 0)
	got := wolfEvents(t, srv, c, id, 10)
	if countStatus(got, protocol.EntityStatusWolfShake) != 1 || countStatus(got, protocol.EntityStatusWolfStopShake) != 0 {
		t.Errorf("a wolf out of the water drew events %v, want one shake", got)
	}
	if got := wolfEvents(t, srv, c, id, 60); len(got) != 0 {
		t.Errorf("a wolf that shook dry drew events %v, want none", got)
	}
}

func TestAWolfInTheRainStartsAndStopsItsShake(t *testing.T) {
	t.Parallel()
	for _, roofed := range []bool{false, true} {
		srv, c, id := wolfYard(t)
		if roofed {
			srv.SetBlock(8, 66, 8, servertest.MustState(t, "minecraft:stone", nil))
		}
		srv.SetWeatherState(true, false, 100000, 100000, 0)
		got := wolfEvents(t, srv, c, id, 30)
		if roofed && len(got) != 0 {
			t.Errorf("a wolf under a roof drew events %v, want none", got)
		}
		if !roofed && (countStatus(got, protocol.EntityStatusWolfShake) == 0 || countStatus(got, protocol.EntityStatusWolfStopShake) == 0) {
			t.Errorf("a wolf in the rain drew events %v, want a shake and its stop", got)
		}
	}
}
