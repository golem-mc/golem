package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

// TestALeashedCatsMorningGiftStartsAtItsHolder: the gift of a cat tied to a
// fence five blocks from the bed lands beyond the cells a teleport from the
// cat's own block could reach.
// vanilla: CatRelaxOnOwnerGoal.giveMorningGift
func TestALeashedCatsMorningGiftStartsAtItsHolder(t *testing.T) {
	t.Parallel()
	const name = "Sleeper"
	srv, c := servertest.Join(t, servertest.MobTestConfig(), name, servertest.NoTimeSync)
	servertest.HoldTicks(t, srv)
	srv.SetBlock(10, 64, 1, stateOf(t, "minecraft:oak_fence", nil))
	giveLead(t, srv, name, 1)
	c.MoveTo(6.5, 64, 2.5, 0, 0)
	c.Settle()
	cat := spawnCat(t, srv, c, 6.5, 3.5)
	srv.SetMobOwner(cat.EntityID, protocol.OfflineUUID(name))
	c.UseOn(cat.EntityID)
	c.ExpectLinkPacket()
	c.UseBlock(10, 64, 1)
	c.ExpectKnotSpawn()
	c.ExpectLinkPacket()

	drop := wakeToCatGift(t, srv, c, name, cat.EntityID)
	// The cat stands by the bed (cell x 6): a teleport from there reaches
	// cell 11 and the gift lies at most a block behind the body, x 12.
	if drop.X <= 6+5+1 {
		t.Errorf("the gift lies at x %v, within reach of the cat's own block", drop.X)
	}
}

// vanilla: CatRelaxOnOwnerGoal.giveMorningGift
func TestALeashedCatsMorningGiftUsesHolderInAnotherDimension(t *testing.T) {
	t.Parallel()
	const (
		owner, holder = "Sleeper", "Herder"
		holderBlockX  = 20
	)
	srv, connect := servertest.Start(t, servertest.MobTestConfig(), servertest.NoTimeSync)
	c := connect().Join(owner)
	herder := connect().Join(holder)
	servertest.HoldTicks(t, srv)
	herder.MoveTo(6.5, 64, 2.5, 0, 0)
	herder.Settle()
	c.Settle()
	cat := spawnCat(t, srv, c, 6.5, 3.5)
	herder.ExpectMobSpawn(protocol.EntityTypeCat)
	srv.SetMobOwner(cat.EntityID, protocol.OfflineUUID(owner))
	giveLead(t, srv, holder, 1)
	herder.UseOn(cat.EntityID)
	if mob, heldBy := herder.ExpectLinkPacket(); mob != cat.EntityID || heldBy != herder.PlayerEntityID {
		t.Fatalf("leash link = (%d, %d), want (%d, %d)", mob, heldBy, cat.EntityID, herder.PlayerEntityID)
	}

	srv.MovePlayerToDimension(holder, world.NetherName, holderBlockX+0.5, 64, 1.5)
	if got := srv.PlayerDimension(holder); got != world.NetherName {
		t.Fatalf("holder's dimension = %q, want %q", got, world.NetherName)
	}
	drop := wakeToCatGift(t, srv, c, owner, cat.EntityID)
	if got, ok := srv.MobLeashHolder(cat.EntityID); !ok || got != herder.PlayerEntityID {
		t.Fatalf("cat's holder after waking = %d (%v), want %d", got, ok, herder.PlayerEntityID)
	}
	// The teleport reaches five blocks from the holder's X, and the body
	// offset adds at most one more. This range excludes the cat's own reach.
	if drop.X < holderBlockX-6 || drop.X > holderBlockX+6 {
		t.Errorf("gift x = %v, want within six blocks of the holder's x %d", drop.X, holderBlockX)
	}
}

func wakeToCatGift(t *testing.T, srv *server.Server, c *servertest.Client, name string, catID int32) servertest.ItemDrop {
	t.Helper()
	// The seed makes the gift roll succeed.
	const catGiftSeed = 10
	servertest.StandSleepBed(t, srv)
	servertest.SetNight(t, srv)
	c.MoveTo(6.5, 64, 0.5, 0, 0)
	c.Settle()
	c.UseBlock(servertest.SleepBedHeadX, servertest.SleepBedHeadY, servertest.SleepBedHeadZ)
	c.Settle()
	if !srv.Sleeping(name) {
		t.Fatal("the bed click did not put the owner to sleep")
	}
	// The goal starts while the owner sleeps; the wake below ends it.
	servertest.RunTicks(t, srv, 3)
	srv.SeedMob(catID, catGiftSeed)
	for range 101 - srv.SleepTicks(name) {
		srv.TickSleeping()
	}
	var drop servertest.ItemDrop
	if !c.ReadTicks(srv, 2, func(id int32, data []byte) bool {
		if id != protocol.IDPlaySpawnEntity {
			return false
		}
		if d := servertest.ParseItemSpawn(data); d.EntityID != 0 {
			drop = d
			return true
		}
		return false
	}) {
		t.Fatal("no gift item reached the client after the owner woke")
	}
	return drop
}
