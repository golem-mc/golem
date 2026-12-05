package servertest

import (
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/registry"
)

const GrowthTickSpeed = 4000

func LayComparatorScene(t *testing.T, c *Client, srv *server.Server, x, y, z int32) {
	t.Helper()
	stone, _ := registry.FindState("minecraft:stone", nil)
	for _, sx := range []int32{x - 1, x, x + 1} {
		srv.SetBlock(sx, y-1, z, stone)
	}
	wire, _ := registry.FindState("minecraft:redstone_wire", nil)
	if !srv.SetBlock(x+1, y, z, wire) {
		t.Fatal("the wire's chunk is not loaded")
	}
	Setblock(t, c, x, y, z, "minecraft:comparator[facing=west,mode=compare,powered=false]")
	c.Settle()
}

func WirePowerAt(srv *server.Server, x, y, z int32) string {
	state := srv.BlockAt(x, y, z)
	name, _, ok := registry.BlockStateName(state)
	if !ok || name != "minecraft:redstone_wire" {
		return ""
	}
	return registry.StateValue(state, registry.PropPower)
}

func ExpectWirePower(t *testing.T, srv *server.Server, x, y, z int32, want string) {
	t.Helper()
	deadline := time.Now().Add(ExpectTimeout)
	for {
		got := WirePowerAt(srv, x, y, z)
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the wire at (%d, %d, %d) carries power %q, want %q", x, y, z, got, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func ObserverPowerAt(srv *server.Server, x, y, z int32) (observer, powered bool) {
	name, props := StateProps(srv.BlockAt(x, y, z))
	if name != "minecraft:observer" {
		return false, false
	}
	return true, props["powered"] == "true"
}

func LampLitAt(srv *server.Server, x, y, z int32) bool {
	name, props := StateProps(srv.BlockAt(x, y, z))
	return name == "minecraft:redstone_lamp" && props["lit"] == "true"
}

func (c *Client) AwaitAirUpdates(cells ...[3]int32) {
	c.T.Helper()
	want := make(map[[3]int32]bool, len(cells))
	for _, p := range cells {
		want[p] = true
	}
	var held []PushedPacket
	for id, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		matched := false
		for _, ch := range BlockChangesIn(c.T, id, data) {
			if p := [3]int32{ch.X, ch.Y, ch.Z}; want[p] && ch.State == 0 {
				delete(want, p)
				matched = true
			}
		}
		if matched {
			if len(want) == 0 {
				c.Unread(held...)
				return
			}
			continue
		}
		held = append(held, PushedPacket{Id: id, Data: data})
	}
	c.Unread(held...)
	c.T.Fatalf("no air block update for %d cell(s) within %s", len(want), ExpectTimeout)
}

const PlateX, PlateY, PlateZ = 12, 64, 0

func PlateServer(t *testing.T, plate string) (*server.Server, *Client) {
	t.Helper()
	return PlateServerWith(t, BlockState(t, plate))
}

func PlateServerWith(t *testing.T, state uint16) (*server.Server, *Client) {
	t.Helper()
	srv, c, _ := JoinAs(t, BlockTestConfig(), "Plater", OpsListing(t, "Plater"))
	srv.StopTick()
	if !srv.SetBlock(PlateX, PlateY, PlateZ, state) {
		t.Fatalf("could not place state %d", state)
	}
	return srv, c
}

func PlateProps(srv *server.Server) map[string]string {
	_, props := StateProps(srv.BlockAt(PlateX, PlateY, PlateZ))
	return props
}

func ExpectPlateSettles(t *testing.T, srv *server.Server, prop, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for PlateProps(srv)[prop] != want {
		if time.Now().After(deadline) {
			t.Fatalf("plate %s = %q, want %q", prop, PlateProps(srv)[prop], want)
		}
		time.Sleep(10 * time.Millisecond)
	}
	AwaitTicks(t, srv, 25)
	if got := PlateProps(srv)[prop]; got != want {
		t.Fatalf("plate %s = %q after settling, want %q", prop, got, want)
	}
}

func ExpectSoundEvent(t *testing.T, c *Client, sound string) {
	t.Helper()
	want, ok := registry.SoundEventID(sound)
	if !ok {
		t.Fatalf("no sound event %s", sound)
	}
	for id, data := range c.Packets(ExpectTimeout) {
		if id == protocol.IDPlaySoundEffect && protocol.NewReader(data).ReadVarInt()-1 == want {
			return
		}
	}
	t.Fatalf("no %s arrived", sound)
}
