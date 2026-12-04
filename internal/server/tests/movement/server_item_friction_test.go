package movement

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
)

// The ground an item or an orb slides over decides how fast it slows: both
// ticks read Block.getFriction of the block below the feet and shrink the
// sideways drift by the air drag times it. The lanes here hold the ice
// family's 0.98 against stone's 0.6, and the slime block, whose 0.8 is
// outweighed by stepOn's cut to 0.4 + |vy|*0.2 of the drift each tick.
// vanilla: ItemEntity.tick, ExperienceOrb.tick, Block.getFriction, SlimeBlock.stepOn

// TestAnItemSlidesFurtherOnIceAndShorterOnSlimeThanOnStone launches a
// stack along three lanes that differ only in the block under them. On
// stone the 0.6 friction stops it within about a block; on ice it glides
// several; on slime it stops well short of stone (about 0.73 blocks against
// 1.21). The ice lane's speed is also checked tick by tick against the
// vanilla per-tick share 0.98 × 0.98.
func TestAnItemSlidesFurtherOnIceAndShorterOnSlimeThanOnStone(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Slider")
	srv.StopTick()

	stone := servertest.BlockState(t, "minecraft:stone")
	ice := servertest.BlockState(t, "minecraft:ice")
	slime := servertest.BlockState(t, "minecraft:slime_block")
	for x := int32(0); x <= 15; x++ {
		srv.SetBlock(x, 63, 20, stone)
		srv.SetBlock(x, 63, 24, ice)
		srv.SetBlock(x, 63, 28, slime)
	}

	const startX = 1.5
	stoneID := srv.SpawnItemEntityMotion(startX, 64+entity.ItemHalfSize, 20.5, "minecraft:stone", 1, 0.5, 0, 0)
	iceID := srv.SpawnItemEntityMotion(startX, 64+entity.ItemHalfSize, 24.5, "minecraft:stone", 1, 0.5, 0, 0)
	slimeID := srv.SpawnItemEntityMotion(startX, 64+entity.ItemHalfSize, 28.5, "minecraft:stone", 1, 0.5, 0, 0)
	if stoneID == 0 || iceID == 0 || slimeID == 0 {
		t.Fatal("the sliding items did not spawn")
	}

	// Ten ticks of the ice lane, the drift shrunk each by the air drag
	// times the ice's own friction.
	decay := float64(float32(0.98)) * float64(float32(rules.BlockFriction(ice)))
	srv.TickEntities(10)
	if _, got := itemSlide(t, srv, iceID); math.Abs(got-0.5*math.Pow(decay, 10)) > 1e-9 {
		t.Errorf("the ice item's drift after ten ticks = %v, want the vanilla %v", got, 0.5*math.Pow(decay, 10))
	}

	srv.TickEntities(30)
	stoneX, _ := itemSlide(t, srv, stoneID)
	iceX, _ := itemSlide(t, srv, iceID)
	slimeX, _ := itemSlide(t, srv, slimeID)
	if iceX-startX <= stoneX-startX {
		t.Errorf("the item slid %v blocks on ice but %v on stone, want ice further", iceX-startX, stoneX-startX)
	}
	if slimeX-startX >= 0.7*(stoneX-startX) {
		t.Errorf("the item slid %v blocks on slime but %v on stone, want slime under 0.7 of stone's", slimeX-startX, stoneX-startX)
	}
	if iceX-startX < 5 {
		t.Errorf("the item slid %v blocks on ice, want it gliding several", iceX-startX)
	}
}

// itemSlide is the x and sideways drift of the item with the given entity ID
// still in the overworld.
func itemSlide(t *testing.T, srv *server.Server, id int32) (x, vx float64) {
	t.Helper()
	for _, it := range srv.ItemsInDimension(world.DimensionName) {
		if it.ID == id {
			return it.X, it.VX
		}
	}
	t.Fatalf("item %d is gone", id)
	return 0, 0
}

// orbSlide is the x of the orb with the given entity ID still in the
// overworld.
func orbSlide(t *testing.T, srv *server.Server, id int32) float64 {
	t.Helper()
	x, _, _, ok := srv.OrbPos(id)
	if !ok {
		t.Fatalf("orb %d is gone", id)
	}
	return x
}

func TestAnOrbClearingADirtPathEdgeKeepsTheFrictionOfTheBlockBelowIt(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Slider")
	servertest.HoldTicks(t, srv)

	const edgeZ, stayZ, slimeZ = 24, 26, 28
	for x := int32(0); x <= 3; x++ {
		srv.SetBlock(x, 62, stayZ, servertest.BlockState(t, "minecraft:blue_ice"))
		srv.SetBlock(x, 63, stayZ, servertest.BlockState(t, "minecraft:dirt_path"))
		srv.SetBlock(x, 64, stayZ, 0)
		stone := servertest.BlockState(t, "minecraft:stone")
		if x == 0 {
			srv.SetBlock(x, 62, edgeZ, servertest.BlockState(t, "minecraft:blue_ice"))
			srv.SetBlock(x, 63, edgeZ, servertest.BlockState(t, "minecraft:dirt_path"))
		} else {
			srv.SetBlock(x, 62, edgeZ, stone)
			srv.SetBlock(x, 63, edgeZ, 0)
		}
		srv.SetBlock(x, 64, edgeZ, 0)
	}

	for x := int32(0); x <= 3; x++ {
		srv.SetBlock(x, 63, slimeZ, 0)
		srv.SetBlock(x, 64, slimeZ, 0)
	}
	srv.SetBlock(0, 63, slimeZ, servertest.BlockState(t, "minecraft:slime_block"))

	edge := srv.SpawnOrbMotion(0.8, 63.9375, edgeZ+0.5, 1, 0.5, 0, 0)
	stay := srv.SpawnOrbMotion(0.8, 63.9375, stayZ+0.5, 1, 0.5, 0, 0)
	slime := srv.SpawnOrbMotion(0.8, 64, slimeZ+0.5, 1, 0.5, 0, 0)
	if edge == 0 || stay == 0 || slime == 0 {
		t.Fatal("an orb did not spawn")
	}
	servertest.RunTicks(t, srv, 1)
	edgeX, stayX, slimeX := orbSlide(t, srv, edge), orbSlide(t, srv, stay), orbSlide(t, srv, slime)
	servertest.RunTicks(t, srv, 1)
	for name, tc := range map[string]struct{ step, want float64 }{
		"clearing the edge": {orbSlide(t, srv, edge) - edgeX, 0.48461},
		"on the path":       {orbSlide(t, srv, stay) - stayX, 0.48461},
		"off slime":         {orbSlide(t, srv, slime) - slimeX, 0.1568},
	} {
		if math.Abs(tc.step-tc.want) > 0.002 {
			t.Errorf("the orb %s moved %v on the second tick, want %v", name, tc.step, tc.want)
		}
	}
}

func TestAnItemSlowsOnADirtPathOverSoulSand(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Slider")
	servertest.HoldTicks(t, srv)
	soulSand := servertest.BlockState(t, "minecraft:soul_sand")
	path := servertest.BlockState(t, "minecraft:dirt_path")
	for _, tc := range []struct {
		name string
		x    float64
		z    int32
	}{
		{"along path", 1.25, 2},
		{"off edge", 1.75, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv.SetBlock(1, 63, tc.z, soulSand)
			srv.SetBlock(1, 64, tc.z, path)
			id := srv.SpawnItemEntityMotion(tc.x, 64+15.0/16+entity.ItemHalfSize, float64(tc.z)+0.5, "minecraft:stone", 1, 0.5, 0, 0)

			servertest.RunTicks(t, srv, 1)

			const want = 0.5 * 0.4 * 0.98 * 0.6
			if _, got := itemSlide(t, srv, id); math.Abs(got-want) > 1e-6 {
				t.Errorf("item X velocity after one tick = %.6f, want %.6f", got, want)
			}
		})
	}
}
