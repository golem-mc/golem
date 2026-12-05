package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestAxolotlFoodReturnsWaterBucket(t *testing.T) {
	t.Parallel()
	srv, c := squidTests(t)
	id := summonSquid(t, c, "minecraft:axolotl", fishType(t, "minecraft:axolotl"), pondCentreX, pondNorth)
	hotbarFish(t, srv, "minecraft:tropical_fish_bucket")
	c.UseOn(id)
	c.Settle()
	if held := srv.InventorySlot("Striker", player.HotbarSlot); held.ItemID != servertest.MustItemID(t, "minecraft:water_bucket") || held.Count != 1 {
		t.Fatalf("fed hand=%+v, want water bucket", held)
	}
}
