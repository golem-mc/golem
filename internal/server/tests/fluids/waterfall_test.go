package fluids

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestWaterfallDragsAnItemDownOnlyBesideAWall(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Dropper")
	srv.StopTick() // the columns stay as built: no fluid tick spreads them

	falling, ok := registry.FindState("minecraft:water", map[string]string{"level": "8"})
	if !ok {
		t.Fatal("the block registry has no falling water state")
	}
	stone := servertest.BlockState(t, "minecraft:stone")
	const freeX, wallX = 4, 8
	for y := int32(66); y <= 72; y++ {
		for _, set := range []bool{
			srv.SetBlock(freeX, y, 0, falling),
			srv.SetBlock(wallX, y, 0, falling),
			srv.SetBlock(wallX+1, y, 0, stone),
		} {
			if !set {
				t.Fatal("the columns' chunk is not loaded")
			}
		}
	}

	const startY = 71.0
	free := srv.SpawnItemEntity(freeX+0.5, startY+entity.ItemHalfSize, 0.5, "minecraft:stone", 1)
	walled := srv.SpawnItemEntity(wallX+0.5, startY+entity.ItemHalfSize, 0.5, "minecraft:stone", 1)
	srv.TickEntities(10)

	_, freeY, _ := itemFeet(t, srv, free)
	_, walledY, _ := itemFeet(t, srv, walled)
	if walledY >= freeY {
		t.Errorf("after 10 ticks the item beside the wall is at %v and the free one at %v, want the wall's current to have carried it further down", walledY, freeY)
	}
	if freeY < startY-0.1 {
		t.Errorf("the item in the free-standing column fell to %v from %v, want no current dragging it down", freeY, startY)
	}
}
