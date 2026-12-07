package combat

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

func TestPlayerCombatPackets(t *testing.T) {
	t.Parallel()
	const name = "Prey"
	srv, c := servertest.Join(t, servertest.CombatTestConfig(), name, servertest.OpsListing(t, name))
	servertest.HoldTicks(t, srv)
	zombie := srv.SpawnMob("minecraft:zombie", 4.5, 64, 0.5)
	srv.SetMobNoAI(zombie)
	srv.SetDayTime(18000)
	hit := func(amount float64) {
		t.Helper()
		if !srv.HurtByEntity(name, amount, zombie) {
			t.Fatal("the zombie's hit did not land")
		}
	}
	expectEnd := func(duration int32) {
		t.Helper()
		var want protocol.Buffer
		want.PutVarInt(duration)
		if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlayCombatEnd); !bytes.Equal(got, want.Bytes()) {
			t.Fatalf("combat end = % x, want duration %d (% x)", got, duration, want.Bytes())
		}
	}

	srv.SpawnBoat(6.5, 64, 0.5, "minecraft:oak_boat")
	c.ChatCommand("damage @s 1 minecraft:generic by @e[type=oak_boat,limit=1]")
	c.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlayCombatEnter))
	if got := srv.PlayerHealth(name); got != 19 {
		t.Fatalf("health after damage from boat = %v, want 19", got)
	}
	age := int(srv.StatValue(name, "minecraft:custom", "minecraft:play_time"))
	servertest.RunTicks(t, srv, 39-age%20)
	hit(1)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlayCombatEnter); len(got) != 0 {
		t.Fatalf("combat enter = % x, want empty", got)
	}
	servertest.RunTicks(t, srv, 300)
	c.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlayCombatEnd, protocol.IDPlayCombatEnter))
	servertest.RunTicks(t, srv, 1)
	expectEnd(301)

	hit(1)
	c.ExpectWithinTicks(srv, 0, protocol.IDPlayCombatEnter)
	servertest.RunTicks(t, srv, 20)
	hit(1)
	servertest.RunTicks(t, srv, 301)
	c.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlayCombatEnd, protocol.IDPlayCombatEnter))
	hit(100)
	expectEnd(321)
	c.ExpectWithinTicks(srv, 0, protocol.IDPlayCombatEnter)
	c.ExpectWithinTicks(srv, 0, protocol.IDPlayCombatDeath)
	expectEnd(0)
}

func TestChangingDimensionEndsPlayerCombat(t *testing.T) {
	t.Parallel()
	const name = "Prey"
	srv, c := servertest.Join(t, servertest.NetherTestConfig(t, servertest.CombatTestConfig()), name)
	servertest.HoldTicks(t, srv)
	cow := srv.SpawnMob("minecraft:cow", 4.5, 64, 0.5)
	if !srv.HurtByEntity(name, 1, cow) {
		t.Fatal("the mob's hit did not land")
	}
	c.ExpectWithinTicks(srv, 0, protocol.IDPlayCombatEnter)
	servertest.RunTicks(t, srv, 3)
	srv.MovePlayerToDimension(name, world.NetherName, 0, 70, 0)
	c.ExpectWithinTicks(srv, 0, protocol.IDPlayRespawn)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlayCombatEnd); !bytes.Equal(got, []byte{3}) {
		t.Fatalf("combat end = % x, want duration 3", got)
	}
	c.ExpectWithinTicks(srv, 0, protocol.IDPlaySyncPosition)
}
