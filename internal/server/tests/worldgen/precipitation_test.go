package worldgen

import (
	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	precipSeed      = int64(12)
	precipTickSpeed = 60000
	precipPasses    = 6
	precipSnowRule  = 5
	precipRoofY     = 70
)

var (
	precipPond   = [2]int32{4, 9}
	precipStream = int32(11) // z of the flowing-water row beside the pond, x over precipPond
	precipProbeX = [2]int32{2, 14}
	precipProbeZ = [2]int32{2, 2}
)

func precipSceneColumn(x, z int32) bool {
	if x >= precipPond[0] && x <= precipPond[1] && z >= precipPond[0] && z <= precipPond[1] {
		return true
	}
	if z == precipStream && x >= precipPond[0] && x <= precipPond[1] {
		return true
	}
	if (x == precipProbeX[0] || x == precipProbeX[1]) && (z == precipProbeZ[0] || z == precipProbeZ[1]) {
		return true
	}
	return x >= 11 && x <= 13 && z >= 4 && z <= 6
}

func TestColdRainLaysSnowFreezesWaterAndFillsCauldrons(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.ViewDistance = 2
	servertest.SnowyFlatWorld(t, cfg)

	srv, c := servertest.Join(t, cfg, "Snowbound")
	srv.StopTick()

	srv.SetWeatherState(true, false, 100000, 100000, 0)
	for range 120 {
		srv.TickWeather()
	}
	if !srv.IsRaining() {
		t.Fatal("the world is not raining")
	}
	servertest.SeedPhysics(t, srv, precipSeed)
	srv.SetGameRuleValue(world.RuleRandomTickSpeed.String(), precipTickSpeed)
	srv.SetGameRuleValue(world.RuleMaxSnowHeight.String(), precipSnowRule)

	water := servertest.BlockStateWith(t, "minecraft:water", "level=0")
	for x := precipPond[0]; x <= precipPond[1]; x++ {
		for z := precipPond[0]; z <= precipPond[1]; z++ {
			if !srv.SetBlock(x, 63, z, water) {
				t.Fatalf("the pond at (%d, 63, %d) did not dig", x, z)
			}
		}
	}
	flowing := servertest.BlockStateWith(t, "minecraft:water", "level=1")
	for x := precipPond[0]; x <= precipPond[1]; x++ {
		if !srv.SetBlock(x, 63, precipStream, flowing) {
			t.Fatalf("the stream at (%d, 63, %d) did not dig", x, precipStream)
		}
	}
	cauldron := registry.BlockStates["minecraft:cauldron"]
	for x := int32(11); x <= 13; x++ {
		for z := int32(4); z <= 6; z++ {
			if !srv.SetBlock(x, 64, z, cauldron) {
				t.Fatalf("the cauldron at (%d, 64, %d) did not stand", x, z)
			}
		}
	}
	slab := registry.MustState("minecraft:stone_slab", map[string]string{"type": "bottom"})
	for cx := int32(-10); cx <= 10; cx++ {
		for cz := int32(-10); cz <= 10; cz++ {
			if !srv.ChunkLoadedInDimension(world.DimensionName, cx*16+8, cz*16+8) {
				continue
			}
			for lx := range int32(16) {
				for lz := range int32(16) {
					x, z := cx*16+lx, cz*16+lz
					if precipSceneColumn(x, z) {
						continue
					}
					srv.SetBlock(x, precipRoofY, z, slab)
				}
			}
		}
	}

	for range precipPasses {
		srv.TickRandomTicks(1)
		c.ReadTicks(srv, 0, func(int32, []byte) bool { return false })
	}

	ice := registry.BlockStates["minecraft:ice"]
	for x := precipPond[0]; x <= precipPond[1]; x++ {
		for z := precipPond[0]; z <= precipPond[1]; z++ {
			if got := srv.BlockAt(x, 63, z); got != ice {
				t.Errorf("the pond at (%d, 63, %d) = %d, want frozen ice", x, z, got)
			}
		}
	}

	for x := precipPond[0]; x <= precipPond[1]; x++ {
		if got := srv.BlockAt(x, 63, precipStream); got != flowing {
			t.Errorf("the stream at (%d, 63, %d) = %d, want flowing water %d", x, precipStream, got, flowing)
		}
	}

	filled := 0
	for x := int32(11); x <= 13; x++ {
		for z := int32(4); z <= 6; z++ {
			state := srv.BlockAt(x, 64, z)
			name, props, ok := registry.BlockStateName(state)
			if !ok {
				t.Fatalf("the cauldron at (%d, 64, %d) reads no state", x, z)
			}
			switch name {
			case "minecraft:cauldron":
			case "minecraft:powder_snow_cauldron":
				filled++
				if level := propsLevel(t, props, "level"); level < 1 || level > 3 {
					t.Errorf("the cauldron at (%d, %d) filled to level %d, want one to three", x, z, level)
				}
			default:
				t.Errorf("the cauldron at (%d, 64, %d) became %s %s, want powder snow or the empty cauldron", x, z, name, props)
			}
		}
	}
	if filled < 6 {
		t.Errorf("%d of 9 cauldrons filled, want most of them: the tenth-part chance had dozens of visits each", filled)
	}

	for i := range precipProbeX {
		state := srv.BlockAt(precipProbeX[i], 64, precipProbeZ[i])
		name, props, _ := registry.BlockStateName(state)
		if name != "minecraft:snow" {
			t.Errorf("probe (%d, 64, %d) = %s %s, want a snow pile", precipProbeX[i], precipProbeZ[i], name, props)
			continue
		}
		if layers := propsLevel(t, props, "layers"); layers != precipSnowRule {
			t.Errorf("the snow pile at (%d, 64, %d) reached %d layers, want the game rule's %d",
				precipProbeX[i], precipProbeZ[i], layers, precipSnowRule)
		}
	}

	c.Disconnect()
}

func propsLevel(t *testing.T, props, key string) int {
	t.Helper()
	return propInt(t, registry.ParseStateProps(props)[key])
}

func propInt(t *testing.T, raw string) int {
	t.Helper()
	value, err := strconv.Atoi(raw)
	if err != nil {
		t.Fatalf("state property %q is no integer", raw)
	}
	return value
}

func TestClearWeatherFreezesExposedWaterOnly(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.ViewDistance = 2
	cfg.SimulationDistance = config.MinDistance
	servertest.SnowyFlatWorld(t, cfg)

	srv, c := servertest.Join(t, cfg, "ClearSky")
	srv.StopTick()
	srv.SetWeatherState(false, false, 100000, 100000, 0)
	if srv.IsRaining() {
		t.Fatal("the world is raining")
	}
	servertest.SeedPhysics(t, srv, precipSeed)
	srv.SetGameRuleValue(world.RuleRandomTickSpeed.String(), precipTickSpeed)
	srv.SetGameRuleValue(world.RuleMaxSnowHeight.String(), precipSnowRule)

	water := servertest.BlockStateWith(t, "minecraft:water", "level=0")
	for x := precipPond[0]; x <= precipPond[1]; x++ {
		for z := precipPond[0]; z <= precipPond[1]; z++ {
			if !srv.SetBlock(x, 63, z, water) {
				t.Fatalf("the pond at (%d, 63, %d) did not dig", x, z)
			}
		}
	}
	cauldron := registry.BlockStates["minecraft:cauldron"]
	if !srv.SetBlock(12, 64, 6, cauldron) {
		t.Fatal("the cauldron did not stand")
	}

	for range precipPasses {
		srv.TickRandomTicks(1, world.ChunkPos{})
		c.ReadTicks(srv, 0, func(int32, []byte) bool { return false })
	}

	ice := registry.BlockStates["minecraft:ice"]
	for x := precipPond[0]; x <= precipPond[1]; x++ {
		for z := precipPond[0]; z <= precipPond[1]; z++ {
			if got := srv.BlockAt(x, 63, z); got != ice {
				t.Errorf("the pond at (%d, 63, %d) = %d, want ice", x, z, got)
			}
		}
	}
	if got := srv.BlockAt(12, 64, 6); got != cauldron {
		t.Errorf("the dry cauldron = %d, want it empty (%d)", got, cauldron)
	}
	for i := range precipProbeX {
		if got := srv.BlockAt(precipProbeX[i], 64, precipProbeZ[i]); got != 0 {
			t.Errorf("dry ground at (%d, 64, %d) = %d, want air", precipProbeX[i], precipProbeZ[i], got)
		}
	}
	c.Disconnect()
}
