package entities

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func TestAMovingMobIsToldAboutOnVanillasSchedule(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher")
	servertest.HoldTicks(t, srv)

	mobID := srv.SpawnMob("minecraft:cow", 5.5, 74, 5.5)
	c.ExpectWithinTicks(srv, 2, protocol.IDPlaySpawnEntity)

	seen := c.CountEntityMovement(srv, mobID, 40)
	if seen.Positions < 2 {
		t.Errorf("the falling cow was told about %d times, want the fall's half dozen or so", seen.Positions)
	}
	if seen.Positions > 10 {
		t.Errorf("the falling cow was told about %d times, want at most one every third tick of its seventeen-tick fall, not one a tick",
			seen.Positions)
	}
}

func TestAnItemIsToldAboutOnItsOwnRhythm(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Dropper") // creative, so the drop is nobody's to pick back up
	c.Settle()
	servertest.HoldTicks(t, srv)

	stone, ok := registry.ItemID("minecraft:stone")
	if !ok {
		t.Fatal("the item registry has no minecraft:stone")
	}
	c.SetCreativeSlot(36, protocol.ItemStack{ItemID: stone, Count: 1})
	servertest.DropHeld(c, 0, 64, 0)

	drop := servertest.ParseItemSpawn(c.ExpectWithinTicks(srv, 2, protocol.IDPlaySpawnEntity))
	c.ReadDropStack(&drop)
	if drop.EntityID == 0 {
		t.Fatal("the dropped stone was not spawned")
	}

	c.WaitForFirstMovement(srv, drop.EntityID, 2)

	seen := c.CountEntityMovement(srv, drop.EntityID, 100)
	if seen.Positions > 6 {
		t.Errorf("the item was told about %d times in a hundred ticks, want at most one every twentieth tick (%d movement ticks in the window)",
			seen.Positions, 100/20)
	}
}

func isAnimalSpawn(id int32, data []byte) bool {
	if id != protocol.IDPlaySpawnEntity {
		return false
	}
	r := protocol.NewReader(data)
	r.ReadVarInt() // entity ID
	r.ReadUUID()
	switch r.ReadVarInt() {
	case protocol.EntityTypeChicken, protocol.EntityTypeCow,
		protocol.EntityTypePig, protocol.EntityTypeSheep:
		return true
	}
	return false
}

func expectNoMobSpawn(t *testing.T, c *servertest.Client, srv *server.Server, n int) {
	t.Helper()
	c.ExpectNoneWithinTicks(srv, n, isAnimalSpawn)
}

func waitForMobSpawn(t *testing.T, c *servertest.Client, srv *server.Server, n int) []byte {
	t.Helper()
	var got []byte
	if !c.ReadTicks(srv, n, func(id int32, data []byte) bool {
		if isAnimalSpawn(id, data) {
			got = data
			return true
		}
		return false
	}) {
		t.Fatalf("no mob spawn arrived within %d ticks", n)
	}
	return got
}

func TestAMobBeyondItsTrackingRangeIsNotShown(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance = 4

	srv, connect := servertest.Start(t, cfg)
	wanderer := connect().Join("Wanderer")

	wanderer.MoveToGround(120.5, 64, 5.5, true)
	wanderer.Settle()

	watcher := connect().Join("Watcher")

	mobID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	watcher.ExpectMobSpawn(protocol.EntityTypeCow)

	expectNoMobSpawn(t, wanderer, srv, 20)

	wanderer.MoveToGround(40.5, 64, 5.5, true)
	data := waitForMobSpawn(t, wanderer, srv, 100)
	brought := protocol.NewReader(data)
	if got := brought.ReadVarInt(); got != mobID {
		t.Errorf("the spawn brought to the player has entity %d, want the cow's %d", got, mobID)
	} else if brought.ReadUUID() == (uuid.UUID{}) {
		t.Error("the spawn brought to the player carried no identity")
	} else if got := brought.ReadVarInt(); got != protocol.EntityTypeCow {
		t.Errorf("the spawn brought to the player is of type %d, want the cow's %d", got, protocol.EntityTypeCow)
	}

	wanderer.MoveToGround(120.5, 64, 5.5, true)
	servertest.AwaitRemovalsOfTicks(t, wanderer, srv, 1200, mobID)
}

func expectNoPairingChange(t *testing.T, srv *server.Server, c *servertest.Client, n int, ids ...int32) {
	t.Helper()
	check := func(id int32, data []byte) {
		t.Helper()
		switch id {
		case protocol.IDPlayRemoveEntities:
			for _, gone := range servertest.RemovedIDs(t, data) {
				if slices.Contains(ids, gone) {
					t.Fatalf("entity %d was removed, want the pairing kept", gone)
				}
			}
		case protocol.IDPlaySpawnEntity:
			if spawned := protocol.NewReader(data).ReadVarInt(); slices.Contains(ids, spawned) {
				t.Fatalf("entity %d was spawned again, want the pairing kept", spawned)
			}
		}
	}
	c.SettleAndCollect(check)
	c.ReadTicks(srv, n, func(id int32, data []byte) bool {
		check(id, data)
		return false
	})
}

func awaitSpawnAt(t *testing.T, c *servertest.Client, id int32) (float64, bool) {
	t.Helper()
	for packetID, data := range c.Packets(servertest.ExpectTimeout) {
		t.Helper()
		if packetID != protocol.IDPlaySpawnEntity {
			continue
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != id {
			continue
		}
		r.ReadUUID()
		r.ReadVarInt()
		return r.ReadF64(), true
	}
	return 0, false
}

func expectNoPacketWithin(t *testing.T, srv *server.Server, c *servertest.Client, n int, unwanted int32) {
	t.Helper()
	c.ExpectNoneWithinTicks(srv, n, servertest.PacketIs(unwanted))
}

func TestAShulkerBulletIsToldAboutEveryThirdTick(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
	srv.SetSpawning(false)
	srv.SetDifficulty(rules.DifficultyNormal) // Peaceful discards a bullet
	servertest.HoldTicks(t, srv)

	c.ChatCommand("summon minecraft:shulker_bullet 5.5 100 5.5")
	id := protocol.NewReader(c.ExpectWithinTicks(srv, 2, protocol.IDPlaySpawnEntity)).ReadVarInt()

	if seen := c.CountEntityMovement(srv, id, 30); seen.Positions < 8 {
		t.Errorf("the bullet was told about %d times in 30 ticks, want one every third tick", seen.Positions)
	}
}

func TestADropKeyThrowIsShownInTheTickItIsThrown(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalConfig(), "Thrower")
	servertest.HoldTicks(t, srv)
	srv.GiveSlot("Thrower", player.HotbarSlot, protocol.ItemStack{ItemID: servertest.MustItem("minecraft:diamond"), Count: 2})
	c.DropKey(false)
	c.AwaitSpawn(protocol.EntityTypeItem)
}
