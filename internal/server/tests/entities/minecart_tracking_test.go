package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func spawnOf(id int32) func(packetID int32, data []byte) bool {
	return func(packetID int32, data []byte) bool {
		return packetID == protocol.IDPlaySpawnEntity && protocol.NewReader(data).ReadVarInt() == id
	}
}

func cartBesideWatcher(t *testing.T, srv *server.Server, c *servertest.Client) int32 {
	t.Helper()
	c.Settle()
	cart := srv.SpawnMinecart(2.5, 64, 2.5)
	if cart == 0 {
		t.Fatal("the cart never stood up")
	}
	if !c.ReadTicks(srv, 20, spawnOf(cart)) {
		t.Fatal("the player beside the cart was not shown it")
	}
	return cart
}

func TestAMinecartIsShownAgainToAPlayerWhoRejoinsBesideIt(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	connect().Join("Holder")
	c := connect().Join("Watcher")
	cart := cartBesideWatcher(t, srv, c)
	c.Disconnect()

	back := connect()
	back.Login("Watcher")
	back.Configure()
	shown := spawnOf(cart)
	var inJoin bool
	back.ReadJoin(func(id int32, data []byte) {
		inJoin = inJoin || shown(id, data)
	})
	back.MarkLoaded()
	if !inJoin && !back.ReadTicks(srv, 20, shown) {
		t.Fatal("the player who rejoined beside the cart was not shown it again")
	}
}
