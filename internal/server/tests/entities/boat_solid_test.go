package entities

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
)

func TestADroppedItemRestsOnABoatHull(t *testing.T) {
	t.Parallel()
	srv, _, _ := servertest.BoatPlayer(t, "survival", "Dropper", 0)
	if srv.SpawnBoat(2.5, 64, 2.5, "minecraft:oak_boat") == 0 {
		t.Fatal("SpawnBoat came to nothing")
	}
	id := srv.SpawnItemEntity(2.5, 66, 2.5, "minecraft:dirt", 1)
	rest := 64 + rules.BoatHeight + entity.ItemHalfSize

	servertest.HoldTicks(t, srv)
	servertest.UntilTicks(t, srv, 200, "the item at rest", func() bool {
		for _, it := range srv.ItemsInDimension(world.DimensionName) {
			if it.ID == id {
				return it.VY == 0 && math.Abs(it.Y-rest) <= 0.01
			}
		}
		return false
	})
	var where *server.TestItem
	if items := srv.ItemsInDimension(world.DimensionName); len(items) > 0 {
		for i := range items {
			if items[i].ID == id {
				where = &items[i]
				break
			}
		}
	}
	if where == nil {
		t.Fatal("the dropped item is gone from the world")
	}
	if math.Abs(where.Y-rest) > 0.005 {
		t.Errorf("the item rests at y=%v, want the hull's top %v plus half its box %v",
			where.Y, 64+rules.BoatHeight, entity.ItemHalfSize)
	}
	if math.Abs(where.X-2.5) > 0.05 || math.Abs(where.Z-2.5) > 0.05 {
		t.Errorf("the item drifted to (%v %v), want where it was dropped over the hull", where.X, where.Z)
	}
}

func TestACowFallingOnAFloatingBoatStandsOnTheDeck(t *testing.T) {
	t.Parallel()
	for _, dim := range []string{world.DimensionName, world.NetherName, world.EndName} {
		t.Run(dim, func(t *testing.T) {
			t.Parallel()
			srv, _ := servertest.Start(t, servertest.BlockTestConfig())
			defer srv.HoldChunkInDimension(dim, 2, 2)()
			water := servertest.MustState(t, "minecraft:water", nil)
			air := servertest.MustState(t, "minecraft:air", nil)
			stone := servertest.MustState(t, "minecraft:stone", nil)
			for x := int32(0); x <= 4; x++ {
				for z := int32(0); z <= 4; z++ {
					if dim != world.DimensionName {
						srv.SetBlockInDimension(dim, x, 63, z, stone)
						for y := int32(64); y <= 70; y++ {
							srv.SetBlockInDimension(dim, x, y, z, air)
						}
					}
					srv.SetBlockInDimension(dim, x, 63, z, water)
				}
			}
			boat := srv.SpawnBoatInDimension(dim, 2.5, 63.5, 2.5, "minecraft:oak_boat")
			if boat == 0 {
				t.Fatalf("no boat stood in %s", dim)
			}
			cow := srv.SpawnMobInDimension("minecraft:cow", dim, 2.5, 67, 2.5)
			if cow == 0 {
				t.Fatalf("no cow stood in %s", dim)
			}

			deckOf := func() (float64, bool) {
				_, by, _, _, _, ok := srv.BoatState(boat)
				return by + rules.BoatHeight, ok
			}
			mobY := func() (float64, bool) {
				for _, m := range srv.MobsInDimension(dim) {
					if m.ID == cow {
						return m.Y, true
					}
				}
				return 0, false
			}
			var cowY float64
			servertest.HoldTicks(t, srv)
			for range 60 {
				servertest.RunTicks(t, srv, 1)
				if len(srv.BoatPassengerIDs(boat)) > 0 {
					t.Fatalf("the cow was taken into a seat in %s, want it left standing on the deck", dim)
				}
				y, ok := mobY()
				if !ok {
					t.Fatalf("the cow is gone from %s", dim)
				}
				cowY = y
			}
			if deck, ok := deckOf(); !ok || math.Abs(cowY-deck) > 0.02 {
				t.Fatalf("the cow rests at y=%v in %s, want the deck %v", cowY, dim, deck)
			}
		})
	}
}

func TestABoatFallingOnABodyRestsOnItsTop(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Start(t, servertest.BlockTestConfig())
	defer srv.HoldChunkInDimension(world.DimensionName, 2, 2)()
	srv.StopTick()
	golem := srv.SpawnMob("minecraft:iron_golem", 2.5, 64, 2.5)
	if golem == 0 {
		t.Fatal("SpawnMob came to nothing")
	}
	srv.SetMobNoAI(golem)
	boat := srv.SpawnBoat(2.5, 70, 2.5, "minecraft:oak_boat")
	if boat == 0 {
		t.Fatal("SpawnBoat came to nothing")
	}

	top := 64 + 2.7
	srv.TickBoats(150)
	for range 40 {
		srv.TickBoats(1)
		_, y, _, _, _, ok := srv.BoatState(boat)
		if !ok {
			t.Fatal("the boat is gone from the world")
		}
		if math.Abs(y-top) > 0.02 {
			t.Fatalf("the boat rests at y=%v, want the body's top %v", y, top)
		}
	}
}
