package mobs

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

const witherBuilder = "Summoner"

func witherScene(t *testing.T, difficulty uint8) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c, _ := servertest.JoinAs(t, servertest.HostileTestConfig(), witherBuilder)
	c.Settle()
	srv.StopTick()
	srv.SetSpawning(false)
	srv.SetDifficulty(difficulty)
	srv.SetGameRule("mob_griefing", false)
	sand := servertest.MustState(t, "minecraft:soul_sand", nil)
	skull := servertest.MustState(t, "minecraft:wither_skeleton_skull", nil)
	for _, cell := range [][3]int32{{2, 64, 3}, {1, 65, 3}, {2, 65, 3}, {3, 65, 3}} {
		srv.SetBlock(cell[0], cell[1], cell[2], sand)
	}
	srv.SetBlock(1, 66, 3, skull)
	srv.SetBlock(3, 66, 3, skull)
	srv.GiveSlot(witherBuilder, player.HotbarSlot, protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:wither_skeleton_skull"), Count: 1})
	c.Settle()
	return srv, c
}

func witherSummoned(t *testing.T, srv *server.Server, c *servertest.Client) servertest.SpawnedMob {
	t.Helper()
	typeID, _ := registry.EntityTypeID("minecraft:wither")
	c.PlaceBlock(2, 65, 3, protocol.FaceTop)
	return c.ExpectMobSpawn(typeID)
}

func TestTheThirdSkullOnTheSoulSandTSummonsAnInvulnerableWither(t *testing.T) {
	t.Parallel()
	srv, c := witherScene(t, 2)
	wither := witherSummoned(t, srv, c)
	if wither.X != 2.5 || wither.Y != 64.55 || wither.Z != 3.5 {
		t.Errorf("the wither stands at (%v, %v, %v), want the stem's foot (2.5, 64.55, 3.5)", wither.X, wither.Y, wither.Z)
	}
	if wither.WitherInvul != 220 {
		t.Errorf("Invul = %d, want 220", wither.WitherInvul)
	}
	if wither.Health != 100 {
		t.Errorf("health = %v, want a third of 300", wither.Health)
	}
	for _, cell := range [][3]int32{{1, 66, 3}, {2, 66, 3}, {3, 66, 3}, {1, 65, 3}, {2, 65, 3}, {3, 65, 3}, {2, 64, 3}} {
		if got := srv.BlockAt(cell[0], cell[1], cell[2]); got != 0 {
			t.Errorf("pattern cell %v still holds state %d, want air", cell, got)
		}
	}
	srv.TickMobs(1)
	var added bool
	c.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlayBossEvent {
			return
		}
		r := protocol.NewReader(data)
		r.ReadUUID()
		if r.ReadVarInt() != protocol.BossEventAdd {
			return
		}
		added = true
		if !bytes.Contains(data, []byte("entity.minecraft.wither")) {
			t.Errorf("the bar title is not the translatable wither name: %q", data)
		}
		if tail := data[len(data)-3:]; tail[0] != 5 || tail[1] != 0 || tail[2] != 1 {
			t.Errorf("the bar ends colour %d overlay %d flags %#x, want purple 5, progress 0, darken 1", tail[0], tail[1], tail[2])
		}
	})
	if !added {
		t.Error("no Boss Event ADD arrived")
	}
}

func TestNoWitherRisesInPeaceful(t *testing.T) {
	t.Parallel()
	srv, c := witherScene(t, 0)
	c.PlaceBlock(2, 65, 3, protocol.FaceTop)
	c.Settle()
	if n := srv.MobCount(); n != 0 {
		t.Errorf("mob count = %d, want none", n)
	}
}

func TestTheWitherBlastsWhenItsInvulnerabilityEndsThenShootsSkulls(t *testing.T) {
	t.Parallel()
	srv, c := witherScene(t, 2)
	witherSummoned(t, srv, c)
	c.MoveTo(14.5, 64, 3.5, 0, 0)
	c.Settle()
	var blast, spawned bool
	var heard1023, heard1024 bool
	var blastTick, skullTick int
	collect := func(tick int) func(id int32, data []byte) {
		return func(id int32, data []byte) {
			switch id {
			case protocol.IDPlayExplosion:
				if !blast {
					blast, blastTick = true, tick
				}
			case protocol.IDPlayWorldEvent:
				switch protocol.NewReader(data).ReadI32() {
				case protocol.WorldEventWitherSpawn:
					heard1023 = true
				case protocol.WorldEventWitherShoot:
					heard1024 = true
				}
			case protocol.IDPlaySpawnEntity:
				r := protocol.NewReader(data)
				r.ReadVarInt()
				r.ReadUUID()
				if r.ReadVarInt() == int32(protocol.EntityTypeWitherSkull) && !spawned {
					spawned, skullTick = true, tick
				}
			}
		}
	}
	for tick := range 219 {
		srv.TickMobs(1)
		c.SettleAndCollect(collect(tick))
	}
	if blast || heard1023 {
		t.Fatal("the blast came before the 220th tick")
	}
	srv.TickMobs(1)
	c.SettleAndCollect(collect(219))
	if !blast || !heard1023 {
		t.Fatalf("after 220 ticks: explosion %v, level event 1023 %v, want both", blast, heard1023)
	}
	for tick := range 60 {
		srv.TickMobs(1)
		servertest.DriveTargetTicks(srv, 1)
		c.SettleAndCollect(collect(220 + tick))
		if spawned {
			break
		}
	}
	if !spawned {
		t.Fatalf("no wither skull spawned within 60 ticks of the blast (blast at %d)", blastTick)
	}
	if !heard1024 {
		t.Error("the launch's level event 1024 was never heard")
	}
	_ = skullTick
}

func witherHunt(t *testing.T, victim string) (srv *server.Server, c *servertest.Client, wither, other int32) {
	t.Helper()
	srv, c, _ = servertest.JoinAs(t, servertest.HostileTestConfig(), witherBuilder)
	c.Settle()
	srv.SetSpawning(false)
	srv.SetDifficulty(2)
	srv.SetGameRule("mob_griefing", false)
	srv.SetPlayerGameMode(witherBuilder, 1)
	servertest.HoldTicks(t, srv)
	srv.RunLine("summon minecraft:wither 6.5 64 6.5 {Invul:0}")
	wither = srv.MobIDsOfKind("minecraft:wither")[0]
	other = srv.SpawnMob(victim, 14.5, 64, 6.5)
	return srv, c, wither, other
}

func skullsWithin(t *testing.T, srv *server.Server, c *servertest.Client, n int) bool {
	t.Helper()
	var spawned bool
	for range n {
		servertest.RunTicks(t, srv, 1)
		c.SettleAndCollect(func(id int32, data []byte) {
			if id != protocol.IDPlaySpawnEntity {
				return
			}
			r := protocol.NewReader(data)
			r.ReadVarInt()
			r.ReadUUID()
			if r.ReadVarInt() == int32(protocol.EntityTypeWitherSkull) {
				spawned = true
			}
		})
	}
	return spawned
}

func TestAWitherShootsACowWithNoPlayerToHunt(t *testing.T) {
	t.Parallel()
	srv, c, _, _ := witherHunt(t, "minecraft:cow")
	if !skullsWithin(t, srv, c, 100) {
		t.Error("no wither skull spawned at a cow within 100 ticks")
	}
	srv2, c2, _, _ := witherHunt(t, "minecraft:zombie")
	if skullsWithin(t, srv2, c2, 100) {
		t.Error("a wither skull spawned with only a zombie in reach")
	}
}

func witherNear(t *testing.T, px float64, setup func(srv *server.Server)) (srv *server.Server, wither, player int32) {
	t.Helper()
	srv, c, player := servertest.JoinAs(t, servertest.HostileTestConfig(), witherBuilder)
	c.Settle()
	srv.SetSpawning(false)
	srv.SetDifficulty(2)
	srv.SetGameRule("mob_griefing", false)
	srv.SetPlayerGameMode(witherBuilder, 0)
	srv.RunLine(fmt.Sprintf("tp %s %v 64 6.5", witherBuilder, px))
	c.Settle()
	servertest.HoldTicks(t, srv)
	setup(srv)
	srv.RunLine("summon minecraft:wither 6.5 64 6.5 {Invul:0}")
	return srv, srv.MobIDsOfKind("minecraft:wither")[0], player
}

func TestAWitherTargetsANearerCowBeforeAFarPlayer(t *testing.T) {
	t.Parallel()
	var cow int32
	srv, wither, player := witherNear(t, 36.5, func(srv *server.Server) {
		cow = srv.SpawnMob("minecraft:cow", 12.5, 64, 6.5)
	})
	servertest.UntilTicks(t, srv, 20, "the wither to take a target", func() bool { return srv.MobTargetID(wither) != 0 })
	if got := srv.MobTargetID(wither); got != cow {
		t.Errorf("wither targets %d, want the cow %d (player %d)", got, cow, player)
	}
}

func TestAWitherDoesNotTargetAPlayerBehindAWall(t *testing.T) {
	t.Parallel()
	srv, wither, player := witherNear(t, 20.5, func(srv *server.Server) {
		srv.RunLine("fill 14 64 0 14 80 13 minecraft:stone")
	})
	servertest.RunTicks(t, srv, 60)
	if got := srv.MobTargetID(wither); got == player {
		t.Errorf("wither targets the player %d behind the wall", player)
	}
}
