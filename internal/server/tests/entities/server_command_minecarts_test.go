package entities

import (
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/google/uuid"
)

func TestEntitySelectorsReachMinecarts(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Carter", servertest.OpsListing(t, "Carter"))

	srv.StopTick()

	cartID := srv.SpawnMinecart(1.5, 64, 0.5)
	if cartID == 0 {
		t.Fatal("SpawnMinecart came to nothing")
	}
	carts := srv.MinecartsInDimension(world.DimensionName)
	if len(carts) != 1 {
		t.Fatalf("minecarts in the overworld = %d, want 1", len(carts))
	}
	identity, err := uuid.Parse(carts[0].UUID)
	if err != nil {
		t.Fatalf("parse minecart identity: %v", err)
	}
	display := servertest.EntityDisplayComponent("minecraft:minecart", "entity.minecraft.minecart", identity)

	if got := srv.SelectedEntities("minecraft:minecart"); len(got) != 1 {
		t.Errorf("the selector resolved %d minecarts, want 1", len(got))
	}

	c.ChatCommand("tag @e[type=minecraft:minecart] add Horse")
	servertest.AwaitCommandFeedbackText(t, c, "commands.tag.add.success.single",
		protocol.Text{Text: "Horse"}, display)
	if got := srv.MinecartTags(cartID); len(got) != 1 || got[0] != "Horse" {
		t.Errorf("minecart tags = %v, want [Horse]", got)
	}

	c.ChatCommand("data get entity @e[type=minecraft:minecart,limit=1] Tags")
	servertest.AwaitCommandFeedbackText(t, c, "commands.data.entity.query",
		display, servertest.FeedbackArgsForTest("commands.data.entity.query", []string{`["Horse"]`})[0])

	c.ChatCommand("kill @e[type=minecraft:minecart]")
	servertest.AwaitCommandFeedbackText(t, c, "commands.kill.success.single", display)
	if _, _, _, _, ok := srv.MinecartState(cartID); ok {
		t.Error("the killed minecart is still in the world")
	}
	c.Disconnect()
}

func TestTeleportMovesMinecartsBySelector(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Mover", servertest.OpsListing(t, "Mover"))

	srv.StopTick()

	cartID := srv.SpawnMinecart(1.5, 64, 0.5)
	if cartID == 0 {
		t.Fatal("SpawnMinecart came to nothing")
	}
	before := srv.MinecartsInDimension(world.DimensionName)
	if len(before) != 1 {
		t.Fatalf("minecarts in the overworld = %d, want 1", len(before))
	}

	c.ChatCommand("tp @e[type=minecraft:minecart] 3.5 64 7.5")
	servertest.PollUntil(t, 10*time.Second, func() bool {
		got := srv.SelectedEntities("minecraft:minecart")
		return len(got) == 1 && got[0].Position().X == 3.5
	})
	for range 3 { // the cart's movement period
		srv.RunTick()
	}
	data, ok := servertest.ReadUntil(t, c, servertest.ExpectTimeout, protocol.IDPlayTeleportEntity)
	if !ok {
		t.Fatal("no teleport entity arrived for the minecart")
	}
	r := protocol.NewReader(data)
	if id := r.ReadVarInt(); id != cartID {
		t.Fatalf("teleported entity = %d, want the minecart's %d", id, cartID)
	}
	r.ReadVarInt() // position path
	if x, y, z := r.ReadF64(), r.ReadF64(), r.ReadF64(); x != 3.5 || y != 64 || z != 7.5 {
		t.Errorf("the minecart stands at (%v, %v, %v), want (3.5, 64, 7.5)", x, y, z)
	}

	c.ChatCommand("execute as @e[type=minecraft:minecart] in minecraft:the_nether run tp @s 0.5 64 0.5")
	servertest.PollUntil(t, 10*time.Second, func() bool {
		return len(srv.MinecartsInDimension(world.NetherName)) == 1
	})
	nether := srv.MinecartsInDimension(world.NetherName)
	if len(nether) != 1 {
		t.Fatalf("minecarts in the nether = %d, want 1", len(nether))
	}
	if nether[0].UUID != before[0].UUID {
		t.Errorf("the crossed cart's identity = %v, want the cart's %v", nether[0].UUID, before[0].UUID)
	}
	if got := srv.MinecartsInDimension(world.DimensionName); len(got) != 0 {
		t.Errorf("minecarts left in the overworld = %d, want none", len(got))
	}
	c.Disconnect()
}

func TestATeleportedCartKeepsItsRiderThroughASweep(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.CrossingTestConfig(t), "Ferryman", servertest.OpsListing(t, "Ferryman"))

	servertest.CartRails(t, srv, 3, 6)
	cartID := srv.SpawnMinecart(3.5, 64.0625, 1.5)
	if cartID == 0 {
		t.Fatal("SpawnMinecart came to nothing")
	}
	c.MoveTo(3.5, 64, 2.5, 0, 60)
	c.Settle()
	c.UseOn(cartID)
	if riders := servertest.AwaitPassengersFor(c, cartID); len(riders) != 1 {
		t.Fatalf("the cart holds %v, want the rider aboard", riders)
	}

	release := srv.HoldChunkSenders()
	t.Cleanup(release)
	srv.CartBoardBetween(func() {
		for range 3 {
			select {
			case <-srv.TickEnded():
			case <-time.After(servertest.ExpectTimeout):
				return
			}
		}
	})
	c.ChatCommand("execute as @e[type=minecraft:minecart] in minecraft:the_nether run tp @s 8 40 8")
	servertest.UntilTicks(t, srv, 100, "the rider seated on the nether's cart", func() bool {
		nether := srv.MinecartsInDimension(world.NetherName)
		if len(nether) != 1 {
			return false
		}
		_, seated := srv.MinecartRider(nether[0].ID)
		return seated
	})
	release()
}

func TestATeleportedCartCarriesItsRiderAcross(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	srv, c := servertest.Join(t, cfg, "Ferryman", servertest.OpsListing(t, "Ferryman"))

	servertest.CartRails(t, srv, 3, 6)
	cartID := srv.SpawnMinecart(3.5, 64.0625, 1.5)
	if cartID == 0 {
		t.Fatal("SpawnMinecart came to nothing")
	}
	before := srv.MinecartsInDimension(world.DimensionName)
	if len(before) != 1 {
		t.Fatalf("minecarts in the overworld = %d, want 1", len(before))
	}
	identity, err := uuid.Parse(before[0].UUID)
	if err != nil {
		t.Fatalf("parse minecart identity: %v", err)
	}
	display := servertest.EntityDisplayComponent("minecraft:minecart", "entity.minecraft.minecart", identity)

	c.MoveTo(3.5, 64, 2.5, 0, 60)
	c.Settle()
	c.UseOn(cartID)
	if riders := servertest.AwaitPassengersFor(c, cartID); len(riders) != 1 {
		t.Fatalf("the cart holds %v, want the rider aboard", riders)
	}

	c.ChatCommand("data merge entity @e[type=minecraft:minecart,limit=1] {NoGravity:1b,FlippedRotation:1b}")
	servertest.AwaitCommandFeedbackText(t, c, "commands.data.entity.modified", display)

	c.ChatCommand("execute as @e[type=minecraft:minecart] in minecraft:the_nether run tp @s 8 40 8")
	servertest.PollUntil(t, 20*time.Second, func() bool {
		nether := srv.MinecartsInDimension(world.NetherName)
		if len(nether) != 1 {
			return false
		}
		_, seated := srv.MinecartRider(nether[0].ID)
		return seated
	})
	nether := srv.MinecartsInDimension(world.NetherName)
	if len(nether) != 1 {
		t.Fatalf("minecarts in the nether = %d, want 1", len(nether))
	}
	if nether[0].UUID != before[0].UUID {
		t.Errorf("the crossed cart's identity = %v, want the cart's %v", nether[0].UUID, before[0].UUID)
	}
	if got := srv.MinecartsInDimension(world.DimensionName); len(got) != 0 {
		t.Errorf("minecarts left in the overworld = %d, want none", len(got))
	}
	if rider, ok := srv.MinecartRider(nether[0].ID); !ok || rider != "Ferryman" {
		t.Errorf("the crossed cart's rider = %q (%v), want Ferryman still aboard", rider, ok)
	}
	if riders := srv.MinecartPassengerIDs(nether[0].ID); len(riders) != 1 {
		t.Errorf("passengers after the crossing = %v, want the rider remounted", riders)
	}
	if _, ok := servertest.ReadUntil(t, c, servertest.ExpectTimeout, protocol.IDPlayRespawn); !ok {
		t.Fatal("no respawn arrived for the carried crossing")
	}
	if _, ok := servertest.ReadUntilViewSent(t, c); !ok {
		t.Fatal("the nether never arrived around the crossing")
	}

	c.ChatCommand("data get entity @e[type=minecraft:minecart,limit=1] NoGravity")
	servertest.AwaitCommandFeedbackText(t, c, "commands.data.entity.query",
		display, servertest.FeedbackArgsForTest("commands.data.entity.query", []string{"1b"})[0])
	c.ChatCommand("data get entity @e[type=minecraft:minecart,limit=1] FlippedRotation")
	servertest.AwaitCommandFeedbackText(t, c, "commands.data.entity.query",
		display, servertest.FeedbackArgsForTest("commands.data.entity.query", []string{"1b"})[0])
}
