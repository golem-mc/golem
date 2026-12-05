package growth

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

var (
	crimsonForestSweep = [4]int32{32, 32, 127, 127} // x0, z0, x1, z1
	warpedForestSweep  = [4]int32{240, 256, 335, 351}
)

func startForestNether(t *testing.T) *server.Server {
	t.Helper()

	cfg := config.Default()
	cfg.OnlineMode = false

	srv, _ := servertest.Start(t, cfg)
	return srv
}

type forestCover struct {
	plants                                map[string]int
	vines, warts, wartFloors, wartPatches int
	heldPlants, heldVines, heldWarts      int
	floors                                int
}

func sweepForestCover(t *testing.T, srv *server.Server, bounds [4]int32, forest string) forestCover {
	t.Helper()

	mustFind := func(name string) uint16 {
		s, ok := registry.FindState(name, nil)
		if !ok {
			t.Fatalf("the block registry has no %s", name)
		}
		return s
	}
	crimson, warped := mustFind("minecraft:crimson_nylium"), mustFind("minecraft:warped_nylium")
	netherrack := mustFind("minecraft:netherrack")
	var wart, vineBody uint16
	switch forest {
	case "crimson":
		wart = mustFind("minecraft:nether_wart_block")
		vineBody = mustFind("minecraft:weeping_vines_plant")
	case "warped":
		wart = mustFind("minecraft:warped_wart_block")
		vineBody = mustFind("minecraft:twisting_vines_plant")
	}
	stem := mustFind("minecraft:" + forest + "_stem")
	hangFrom := map[uint16]bool{netherrack: true, wart: true}
	climbFrom := map[uint16]bool{netherrack: true, warped: true, wart: true, stem: true}
	rock := map[uint16]bool{
		netherrack:                              true,
		mustFind("minecraft:nether_quartz_ore"): true,
		mustFind("minecraft:nether_gold_ore"):   true,
		mustFind("minecraft:bedrock"):           true,
	}
	wartGround := map[uint16]bool{wart: true, stem: true}
	for s := range rock {
		wartGround[s] = true
	}

	caveAir := mustFind("minecraft:cave_air")
	open := func(s uint16) bool { return s == 0 || s == caveAir }

	var cover forestCover
	cover.plants = map[string]int{}
	for cz := world.ChunkOf(float64(bounds[1])); cz <= world.ChunkOf(float64(bounds[3])); cz++ {
		for cx := world.ChunkOf(float64(bounds[0])); cx <= world.ChunkOf(float64(bounds[2])); cx++ {
			release := srv.HoldChunkInDimension(world.NetherName, cx*16, cz*16)
			for x := range int32(16) {
				for z := range int32(16) {
					wx, wz := cx*16+x, cz*16+z
					for y := int32(1); y < 127; y++ {
						s := srv.BlockInDimension(world.NetherName, wx, y, wz)
						if s == 0 {
							continue
						}
						name, _, ok := registry.BlockStateName(s)
						if !ok {
							continue
						}
						switch {
						case isForestPlant(name):
							cover.plants[name]++
							if below := srv.BlockInDimension(world.NetherName, wx, y-1, wz); below == crimson || below == warped {
								cover.heldPlants++
							}
						case s == crimson || s == warped:
							if open(srv.BlockInDimension(world.NetherName, wx, y+1, wz)) {
								cover.floors++
							}
						case isVineOf(name, forest):
							cover.vines++
							if forest == "crimson" {
								above := srv.BlockInDimension(world.NetherName, wx, y+1, wz)
								if hangFrom[above] || above == vineBody {
									cover.heldVines++
								}
							} else if below := srv.BlockInDimension(world.NetherName, wx, y-1, wz); climbFrom[below] || below == vineBody {
								cover.heldVines++
							}
						case s == wart:
							cover.warts++
							if open(srv.BlockInDimension(world.NetherName, wx, y+1, wz)) &&
								rock[srv.BlockInDimension(world.NetherName, wx, y-1, wz)] {
								cover.wartFloors++
							}
							rim := wx == bounds[0] || wx == bounds[2] || wz == bounds[1] || wz == bounds[3]
							if rim || touchesAny(srv, wartGround, wx, y, wz) {
								cover.heldWarts++
							}
							if srv.BlockInDimension(world.NetherName, wx+1, y, wz) == wart ||
								srv.BlockInDimension(world.NetherName, wx-1, y, wz) == wart ||
								srv.BlockInDimension(world.NetherName, wx, y, wz+1) == wart ||
								srv.BlockInDimension(world.NetherName, wx, y, wz-1) == wart {
								cover.wartPatches++
							}
						}
					}
				}
			}
			release()
		}
	}
	return cover
}

func touchesAny(srv *server.Server, set map[uint16]bool, x, y, z int32) bool {
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			for dz := int32(-1); dz <= 1; dz++ {
				if (dx != 0 || dy != 0 || dz != 0) && set[srv.BlockInDimension(world.NetherName, x+dx, y+dy, z+dz)] {
					return true
				}
			}
		}
	}
	return false
}

func isForestPlant(name string) bool {
	switch name {
	case "minecraft:crimson_roots", "minecraft:warped_roots",
		"minecraft:crimson_fungus", "minecraft:warped_fungus",
		"minecraft:nether_sprouts":
		return true
	}
	return false
}

func isVineOf(name, forest string) bool {
	switch forest {
	case "crimson":
		return name == "minecraft:weeping_vines" || name == "minecraft:weeping_vines_plant"
	default:
		return name == "minecraft:twisting_vines" || name == "minecraft:twisting_vines_plant"
	}
}

func withinPin(got int, want float64) bool {
	return float64(got) >= 0.85*want && float64(got) <= 1.15*want
}

func checkCover(t *testing.T, cover forestCover, wants map[string]int, vines, warts, wartFloors, wartPatches int) {
	t.Helper()

	for name, want := range wants {
		t.Logf("%s: %d (want ~%d)", name, cover.plants[name], want)
		if !withinPin(cover.plants[name], float64(want)) {
			t.Errorf("%s: %d over the forest's sweep, want about %d (the measured cover)",
				name, cover.plants[name], want)
		}
	}
	var plants int
	for _, n := range cover.plants {
		plants += n
	}
	if plants != cover.heldPlants {
		t.Errorf("%d of %d plants stand on something other than nylium, want all of them",
			cover.heldPlants, plants)
	}
	t.Logf("vines: %d of %d held, warts: %d of %d held (floors %d, beside a fellow %d)",
		cover.heldVines, cover.vines, cover.heldWarts, cover.warts, cover.wartFloors, cover.wartPatches)
	t.Logf("floors: %d nylium, wart floors %d (%.2f%% of forest floors)",
		cover.floors, cover.wartFloors, 100*float64(cover.wartFloors)/float64(cover.floors+cover.wartFloors))
	if !withinPin(cover.vines, float64(vines)) {
		t.Errorf("%d vine blocks over the forest's sweep, want about %d (the measured cover)",
			cover.vines, vines)
	}
	if cover.vines != cover.heldVines {
		t.Errorf("%d of %d vine blocks sit off the block that holds them", cover.heldVines, cover.vines)
	}
	if !withinPin(cover.warts, float64(warts)) {
		t.Errorf("%d wart blocks over the forest's sweep, want about %d (the measured cover)",
			cover.warts, warts)
	}
	if (cover.warts-cover.heldWarts)*200 > cover.warts {
		t.Errorf("%d of %d wart blocks float free of rock, stems and their own patch",
			cover.warts-cover.heldWarts, cover.warts)
	}
	if cover.wartFloors < wartFloors {
		t.Errorf("%d of the warts are floor patches, want at least %d", cover.wartFloors, wartFloors)
	}
	if cover.wartPatches < wartPatches {
		t.Errorf("%d of the warts grew beside a fellow, want at least %d grown together in patches",
			cover.wartPatches, wartPatches)
	}
	if cover.wartFloors*100 > cover.floors+cover.wartFloors {
		t.Errorf("%d of %d forest floors are wart patches (%.1f%%), want at most 1%%",
			cover.wartFloors, cover.floors+cover.wartFloors,
			100*float64(cover.wartFloors)/float64(cover.floors+cover.wartFloors))
	}
}

func TestNetherForestsGrowTheirCover(t *testing.T) {
	t.Parallel()
	srv := startForestNether(t)
	t.Run("CrimsonForestGrowsItsCover", func(t *testing.T) {
		t.Parallel()
		testCrimsonForestGrowsItsCover(t, srv)
	})
	t.Run("WarpedForestGrowsItsCover", func(t *testing.T) {
		t.Parallel()
		testWarpedForestGrowsItsCover(t, srv)
	})
}

func testCrimsonForestGrowsItsCover(t *testing.T, srv *server.Server) {
	cover := sweepForestCover(t, srv, crimsonForestSweep, "crimson")

	if got := cover.plants["minecraft:warped_fungus"]; got < 1 {
		t.Errorf("%d warped fungi strayed into the crimson forest, want the vegetation's one-in-99 stray", got)
	}
	checkCover(t, cover, map[string]int{
		"minecraft:crimson_roots":  832,
		"minecraft:crimson_fungus": 106,
	}, 724, 7760, 2, 5800)
}

func testWarpedForestGrowsItsCover(t *testing.T, srv *server.Server) {
	cover := sweepForestCover(t, srv, warpedForestSweep, "warped")

	if got := cover.plants["minecraft:crimson_roots"] + cover.plants["minecraft:crimson_fungus"]; got < 1 {
		t.Errorf("%d crimson strays over the warped forest, want the vegetation's one-in-100 strays", got)
	}
	checkCover(t, cover, map[string]int{
		"minecraft:warped_roots":   1549,
		"minecraft:nether_sprouts": 1265,
		"minecraft:warped_fungus":  242,
	}, 709, 15753, 0, 11800) // Vanilla 26.3 seed 0, chunks 15,16..20,21: 709 vines.
}
