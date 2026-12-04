package movement

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func TestAnItemSlidesFurtherOnIceAndShorterOnSlimeThanOnStone(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Slider")
	servertest.HoldTicks(t, srv)

	stone := servertest.BlockState(t, "minecraft:stone")
	ice := servertest.BlockState(t, "minecraft:ice")
	slime := servertest.BlockState(t, "minecraft:slime_block")
	blueIce := servertest.BlockState(t, "minecraft:blue_ice")
	path := servertest.BlockState(t, "minecraft:dirt_path")
	for x := int32(0); x <= 15; x++ {
		srv.SetBlock(x, 63, 20, stone)
		srv.SetBlock(x, 63, 24, ice)
		srv.SetBlock(x, 63, 28, slime)
	}
	srv.SetBlock(1, 62, 32, blueIce)
	srv.SetBlock(1, 63, 32, path)
	srv.SetBlock(2, 62, 32, stone)
	srv.SetBlock(2, 63, 32, servertest.BlockState(t, "minecraft:air"))
	srv.SetBlock(1, 62, 36, blueIce)
	srv.SetBlock(1, 63, 36, path)
	srv.SetBlock(1, 62, 40, blueIce)
	srv.SetBlock(1, 63, 40, path)
	srv.SetBlock(2, 63, 40, path)
	srv.SetBlock(1, 63, 44, registry.BlockRedstoneOre.DefaultState())
	srv.SetBlock(2, 63, 44, servertest.BlockState(t, "minecraft:air"))

	const startX = 1.5
	stoneID := srv.SpawnItemEntityMotion(startX, 64+entity.ItemHalfSize, 20.5, "minecraft:stone", 1, 0.5, 0, 0)
	iceID := srv.SpawnItemEntityMotion(startX, 64+entity.ItemHalfSize, 24.5, "minecraft:stone", 1, 0.5, 0, 0)
	slimeID := srv.SpawnItemEntityMotion(startX, 64+entity.ItemHalfSize, 28.5, "minecraft:stone", 1, 0.5, 0, 0)
	pathID := srv.SpawnItemEntityMotion(1.9, 63.9375+entity.ItemHalfSize, 32.5, "minecraft:stone", 1, 0.5, 0, 0)
	pathStayID := srv.SpawnItemEntityMotion(1.4, 63.9375+entity.ItemHalfSize, 36.5, "minecraft:stone", 1, 0.1, 0, 0)
	gateID := srv.SpawnItemEntityMotion(1.95, 63.9375+entity.ItemHalfSize, 40.5, "minecraft:stone", 1, 0.01, 0, 0)
	oreID := srv.SpawnItemEntityMotion(1.9, 64+entity.ItemHalfSize, 44.5, "minecraft:stone", 1, 0.5, 0, 0)
	if stoneID == 0 || iceID == 0 || slimeID == 0 || pathID == 0 || pathStayID == 0 || gateID == 0 || oreID == 0 {
		t.Fatal("the sliding items did not spawn")
	}

	decay := float64(float32(0.98)) * float64(float32(rules.BlockFriction(ice)))
	servertest.RunTicks(t, srv, 1)
	blueIceDecay := float64(float32(0.98)) * float64(float32(rules.BlockFriction(blueIce)))
	if _, got := itemSlide(t, srv, pathID); math.Abs(got-0.5*blueIceDecay) > 1e-9 {
		t.Errorf("the item that cleared the path's edge drifts %v, want the blue ice under the path's %v", got, 0.5*blueIceDecay)
	}
	if _, got := itemSlide(t, srv, pathStayID); math.Abs(got-0.1*blueIceDecay) > 1e-9 {
		t.Errorf("the item over the path drifts %v, want the blue ice under the path's %v", got, 0.1*blueIceDecay)
	}
	if x, _ := itemSlide(t, srv, oreID); x < 2+entity.ItemHalfSize {
		t.Errorf("the item over the redstone ore is at x=%v, want it past the ore's edge", x)
	}
	if got, want := srv.BlockAt(1, 63, 44), servertest.BlockStateWith(t, "minecraft:redstone_ore", "lit=true"); got != want {
		t.Errorf("the redstone ore the item left = %d, want lit (%d)", got, want)
	}
	gateX, _ := itemSlide(t, srv, gateID)
	srv.SetBlock(1, 64, 40, servertest.BlockState(t, "minecraft:oak_fence_gate"))
	servertest.RunTicks(t, srv, 1)
	if x, got := itemSlide(t, srv, gateID); x < 2 || math.Abs(got-(x-gateX)*blueIceDecay) > 1e-9 {
		t.Errorf("the item pushed out of a gate into the stone-backed column at x=%v drifts %v after moving %v, want the blue ice's %v of it", x, got, x-gateX, blueIceDecay)
	}
	servertest.RunTicks(t, srv, 8)
	if _, got := itemSlide(t, srv, iceID); math.Abs(got-0.5*math.Pow(decay, 10)) > 1e-9 {
		t.Errorf("the ice item's drift after ten ticks = %v, want the vanilla %v", got, 0.5*math.Pow(decay, 10))
	}

	servertest.RunTicks(t, srv, 30)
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

	const edgeZ, stayZ, slimeZ, oreZ = 24, 26, 28, 30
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
		srv.SetBlock(x, 63, oreZ, 0)
		srv.SetBlock(x, 64, oreZ, 0)
	}
	srv.SetBlock(0, 63, slimeZ, servertest.BlockState(t, "minecraft:slime_block"))
	srv.SetBlock(0, 63, oreZ, registry.BlockRedstoneOre.DefaultState())

	edge := srv.SpawnOrbMotion(0.8, 63.9375, edgeZ+0.5, 1, 0.5, 0, 0)
	stay := srv.SpawnOrbMotion(0.8, 63.9375, stayZ+0.5, 1, 0.5, 0, 0)
	slime := srv.SpawnOrbMotion(0.8, 64, slimeZ+0.5, 1, 0.5, 0, 0)
	ore := srv.SpawnOrbMotion(0.8, 64, oreZ+0.5, 1, 0.5, 0, 0)
	if edge == 0 || stay == 0 || slime == 0 || ore == 0 {
		t.Fatal("an orb did not spawn")
	}
	servertest.RunTicks(t, srv, 1)
	if x := orbSlide(t, srv, ore); x < 1.25 {
		t.Fatalf("the orb over the redstone ore is at x %v, want it clear of the block", x)
	}
	if got, want := srv.BlockAt(0, 63, oreZ), servertest.BlockStateWith(t, "minecraft:redstone_ore", "lit=true"); got != want {
		t.Errorf("the redstone ore the orb cleared is %s, want it lit", srv.BlockNameAt(0, 63, oreZ))
	}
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
	t.Run("feet just under the air above it", func(t *testing.T) {
		srv.SetBlock(1, 63, 6, soulSand)
		srv.RunLine(`summon minecraft:item 1.25 64.999998993 6.5 {NoGravity:1b,PickupDelay:32767s,Motion:[0.5d,0.0d,0.0d],Item:{id:"minecraft:emerald",count:1}}`)

		servertest.RunTicks(t, srv, 1)

		for _, it := range srv.ItemsInDimension(world.DimensionName) {
			if it.Item == "minecraft:emerald" {
				if want := 0.5 * float64(float32(0.98)); math.Abs(it.VX-want) > 1e-6 {
					t.Errorf("item X velocity after one tick = %.6f, want the air's %.6f", it.VX, want)
				}
				return
			}
		}
		t.Fatal("the emerald did not spawn")
	})
}
