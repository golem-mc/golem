package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// catGiftSeed makes the cat's gift roll succeed and sends its teleport
// to the east of the fence.
const catGiftSeed = 10

// catMorningGift ties a tame cat to a fence knot five blocks east of the bed,
// puts its owner to sleep, wakes them with the night's skip and returns the
// gift item the client is sent.
func catMorningGift(t *testing.T, seed int64) (servertest.ItemDrop, bool) {
	t.Helper()
	const name = "Sleeper"
	srv, c := servertest.Join(t, servertest.MobTestConfig(), name, servertest.NoTimeSync)
	servertest.HoldTicks(t, srv)
	srv.SetBlock(10, 64, 1, stateOf(t, "minecraft:oak_fence", nil))
	servertest.StandSleepBed(t, srv)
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
	srv.SeedMob(cat.EntityID, seed)
	for range 101 {
		srv.TickSleeping()
	}
	servertest.RunTicks(t, srv, 1)
	for id, data := range c.Packets(servertest.ExpectTimeout / 10) {
		if id != protocol.IDPlaySpawnEntity {
			continue
		}
		if d := servertest.ParseItemSpawn(data); d.EntityID != 0 {
			return d, true
		}
	}
	return servertest.ItemDrop{}, false
}

// TestALeashedCatsMorningGiftStartsAtItsHolder: the gift of a cat tied to a
// fence five blocks from the bed lands beyond the cells a teleport from the
// cat's own block could reach.
// vanilla: CatRelaxOnOwnerGoal.giveMorningGift
func TestALeashedCatsMorningGiftStartsAtItsHolder(t *testing.T) {
	t.Parallel()
	drop, ok := catMorningGift(t, catGiftSeed)
	if !ok {
		t.Fatal("no gift item reached the client after the owner woke")
	}
	// The cat stands by the bed (cell x 6): a teleport from there reaches
	// cell 11 and the gift lies at most a block behind the body, x 12.
	if drop.X <= 6+5+1 {
		t.Errorf("the gift lies at x %v, within reach of the cat's own block", drop.X)
	}
}
