package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func witherBox(t *testing.T) (*server.Server, *servertest.Client, int32) {
	t.Helper()
	srv, c := witherScene(t, 2)
	srv.SetGameRule("mob_griefing", true)
	srv.SetPlayerGameMode(witherBuilder, 1)
	stone := servertest.MustState(t, "minecraft:stone", nil)
	for x := int32(7); x <= 9; x++ {
		for z := int32(7); z <= 9; z++ {
			for y := int32(64); y <= 67; y++ {
				if x != 8 || z != 8 {
					srv.SetBlock(x, y, z, stone)
				}
			}
		}
	}
	srv.SetBlock(9, 65, 9, servertest.MustState(t, "minecraft:bedrock", nil))
	id := srv.SpawnMob("minecraft:wither", 8.5, 64, 8.5)
	c.MoveTo(11.5, 64, 8.5, 90, 0)
	c.Settle()
	for range 20 {
		srv.TickSurvival()
	}
	return srv, c, id
}

func TestAHitWitherBreaksTheStoneAroundItTwentyTicksLater(t *testing.T) {
	t.Parallel()
	srv, c, id := witherBox(t)
	c.Attack(id)
	c.Settle()
	broke := false
	tick := func() {
		srv.PlaceMob(id, 8.5, 64, 8.5)
		srv.TickMobs(1)
		srv.PlaceMob(id, 8.5, 64, 8.5)
		c.SettleAndCollect(func(pid int32, data []byte) {
			if pid == protocol.IDPlayWorldEvent && protocol.NewReader(data).ReadI32() == protocol.WorldEventWitherBreak {
				broke = true
			}
		})
	}
	for range 19 {
		tick()
	}
	if broke || srv.BlockAt(7, 64, 7) == 0 {
		t.Fatalf("after 19 ticks: broke %v, corner air %v, want the box standing", broke, srv.BlockAt(7, 64, 7) == 0)
	}
	tick()
	if !broke {
		t.Error("level event 1022 was not sent on the 20th tick")
	}
	for _, cell := range [][3]int32{{7, 64, 7}, {9, 67, 7}, {8, 66, 9}, {7, 65, 8}} {
		if got := srv.BlockAt(cell[0], cell[1], cell[2]); got != 0 {
			t.Errorf("stone at %v is state %d, want air", cell, got)
		}
	}
	if got := srv.BlockAt(9, 65, 9); got != servertest.MustState(t, "minecraft:bedrock", nil) {
		t.Errorf("bedrock cell is state %d, want it kept", got)
	}
}

func TestAKilledWitherDropsALongLivedNetherStar(t *testing.T) {
	t.Parallel()
	srv, c := witherDeathScene(t)
	id := srv.SpawnMob("minecraft:wither", 8.5, 64, 8.5)
	srv.KillMob(id)
	srv.TickMobs(1)
	c.Settle()
	star := servertest.ExpectOneDroppedItem(t, srv, "minecraft:nether_star")
	if star.Age > entity.ItemExtendedAge+5 {
		t.Errorf("nether star age %d, want about %d", star.Age, entity.ItemExtendedAge)
	}
}

func TestACowKilledByAWitherSkullLeavesAWitherRose(t *testing.T) {
	t.Parallel()
	srv, c := witherDeathScene(t)
	wither := srv.SpawnMob("minecraft:wither", 30.5, 80, 30.5)
	srv.SetBlock(8, 63, 8, servertest.MustState(t, "minecraft:dirt", nil))
	cow := srv.SpawnMob("minecraft:cow", 8.5, 64, 8.5)
	c.Settle()
	srv.HurtMobByMob(cow, wither, 1000, "minecraft:wither_skull")
	srv.TickMobs(1)
	c.Settle()
	if got, want := srv.BlockAt(8, 64, 8), servertest.MustState(t, "minecraft:wither_rose", nil); got != want {
		t.Errorf("the cow's cell is state %d, want a wither rose (%d)", got, want)
	}
}

func witherDeathScene(t *testing.T) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c, _ := servertest.JoinAs(t, servertest.HostileTestConfig(), witherBuilder)
	servertest.HoldTicks(t, srv)
	srv.SetSpawning(false)
	srv.SetGameRule("mob_griefing", true)
	return srv, c
}
