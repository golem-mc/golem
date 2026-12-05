package network

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

const loadingGraceTicks = 60

func runOutTheLoadingGrace(t *testing.T, srv *server.Server) {
	t.Helper()
	for range loadingGraceTicks {
		srv.TickSurvival()
	}
}

func TestALoadingPlayerCannotMove(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, connect := servertest.Start(t, cfg)
	srv.StopTick()

	mover := connect()
	mover.Login("Mover")
	mover.Configure()
	mover.EnterWorldLoading("Mover")
	spawn := srv.PlayerPosition("Mover")

	mover.MoveToGround(3.5, 64, 3.5, true)
	mover.SendPosition(4.5, 64, 4.5, true)
	mover.SendRotation(90, 10, false)
	mover.SendMovementFlags(true)
	mover.Settle()
	if got := srv.PlayerPosition("Mover"); got != spawn {
		t.Errorf("position behind the loading screen = %v, want the spawn %v", got, spawn)
	}

	mover.MarkLoaded()
	mover.MoveToGround(5.5, 64, 5.5, true)
	mover.Settle()
	if got := srv.PlayerPosition("Mover"); got.X != 5.5 || got.Y != 64 || got.Z != 5.5 {
		t.Errorf("position after Player Loaded = %v, want (5.5, 64, 5.5)", got)
	}

	later := connect()
	later.Login("Later")
	later.Configure()
	later.EnterWorldLoading("Later")
	runOutTheLoadingGrace(t, srv)

	later.SendRotation(45, 5, false)
	later.SendMovementFlags(true)
	later.SendPosition(6.5, 64, 6.5, true)
	later.Settle()
	if got := srv.PlayerPosition("Later"); got.X != 6.5 || got.Y != 64 || got.Z != 6.5 {
		t.Errorf("position after the grace ran out = %v, want (6.5, 64, 6.5)", got)
	}
	if got := srv.PlayerPosition("Later"); got.Yaw != 45 || !got.OnGround {
		t.Errorf("rotation and on-ground after the grace = (%v, %v), want (45, true)",
			got.Yaw, got.OnGround)
	}
}

func TestALoadingPlayerCannotPlace(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	srv, connect := servertest.Start(t, cfg)
	srv.StopTick()

	placer := connect()
	placer.Login("Placer")
	placer.Configure()
	placer.EnterWorldLoading("Placer")
	stone, ok := registry.ItemID("minecraft:stone")
	if !ok {
		t.Fatal("the item registry has no stone")
	}
	placer.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: stone, Count: 1})

	placer.PlaceBlock(0, 64, 3, protocol.FaceTop)
	placer.Settle()
	if got := srv.BlockAt(0, 64, 3); got != 0 {
		t.Errorf("block after a placement behind the loading screen = %d, want the spot still empty", got)
	}
	placer.ExpectNothing(srv)

	placer.MarkLoaded()
	placer.PlaceBlock(0, 64, 3, protocol.FaceTop)
	placer.SettleKeeping()
	srv.TickSurvival()
	if change := placer.ExpectBlockChange(); change.State != uint16(stone) {
		t.Errorf("block after a loaded placement = %d, want stone (%d)", change.State, stone)
	}
	if got := srv.BlockAt(0, 64, 3); got != uint16(stone) {
		t.Errorf("block after a loaded placement in the world = %d, want stone (%d)", got, stone)
	}

	later := connect()
	later.Login("Later")
	later.Configure()
	later.EnterWorldLoading("Later")
	later.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: stone, Count: 1})
	runOutTheLoadingGrace(t, srv)

	later.PlaceBlock(0, 64, 4, protocol.FaceTop)
	later.SettleKeeping()
	srv.TickSurvival()
	if change := later.ExpectBlockChange(); change.State != uint16(stone) {
		t.Errorf("block after a placement past the grace = %d, want stone (%d)", change.State, stone)
	}
	if got := srv.BlockAt(0, 64, 4); got != uint16(stone) {
		t.Errorf("block after a placement past the grace in the world = %d, want stone (%d)", got, stone)
	}
}

func awaitRespawnSequence(t *testing.T, c *servertest.Client) {
	t.Helper()
	if _, ok := servertest.ReadUntil(t, c, servertest.ExpectTimeout, protocol.IDPlayRespawn); !ok {
		t.Fatal("no Respawn arrived")
	}
	c.Expect(protocol.IDPlaySetHealth)
	c.Expect(protocol.IDPlaySetExperience)
	c.Expect(protocol.IDPlayAbilities)
	if pos := servertest.ExpectTeleport(t, c); pos.X != 0.5 || pos.Y != 64 || pos.Z != 0.5 {
		t.Errorf("respawn = %v, want the world spawn (0.5, 64, 0.5)", pos)
	}
	c.Expect(protocol.IDPlayInitializeBorder)
	c.Expect(protocol.IDPlayUpdateTime)
	c.Expect(protocol.IDPlaySpawnPosition)
	c.Expect(protocol.IDPlayGameEvent)
}

func TestDeathKeepsTheLoadingGateClosed(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Doomed"))
	srv.StopTick()

	c := connect()
	entityID := c.JoinAs("Doomed")

	c.ChatCommand("kill")
	killMessage := protocol.Text{
		Translate: "death.attack.genericKill",
		With:      []protocol.Text{servertest.PlayerDisplayComponent("Doomed")},
	}
	servertest.ExpectDeathSequence(t, c, entityID, killMessage)

	c.MarkLoaded()
	c.BreakBlock(0, 63, 5)
	c.Settle()
	if got := srv.BlockAt(0, 63, 5); got == 0 {
		t.Error("a dig behind the death screen broke the block")
	}
	c.ExpectNothing(srv)

	c.Send(protocol.IDPlayClientCommandIn, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.ClientCommandPerformRespawn)
	})
	awaitRespawnSequence(t, c)

	srv.GiveSlot("Doomed", player.HotbarSlot, servertest.EnchantedStack(t, "minecraft:diamond_pickaxe", "minecraft:efficiency", 5))

	c.BreakBlock(0, 63, 5)
	c.Settle()
	if got := srv.BlockAt(0, 63, 5); got == 0 {
		t.Error("a dig behind the respawn's loading screen broke the block")
	}
	c.ExpectNothing(srv)

	c.MarkLoaded()
	c.MoveToGround(0.5, 64, 0.5, true)
	c.BreakBlock(0, 63, 5)
	c.SettleKeeping()
	srv.TickSurvival()
	if change := c.ExpectBlockChange(); change.State != 0 {
		t.Errorf("block after the loaded dig = %d, want air", change.State)
	}
	if got := srv.BlockAt(0, 63, 5); got != 0 {
		t.Errorf("block after the loaded dig in the world = %d, want air", got)
	}
}
