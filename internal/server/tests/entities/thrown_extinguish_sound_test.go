package entities

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

func TestNeverOnFireProjectilesDouseSilently(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Tester", servertest.OpsListing(t, "Tester"))
	servertest.HoldTicks(t, srv)
	standCommandText(t, c, "fill 2 63 2 8 67 4 stone hollow", "commands.fill.success")
	standCommandText(t, c, "fill 3 64 3 7 66 3 water", "commands.fill.success")
	c.ChatCommand("weather rain 6000")
	c.ExpectCommandFeedback("commands.weather.set.rain")
	srv.WaitRelights()
	servertest.RunTicks(t, srv, 100)

	const y, waterZ, rainZ = 65, 3, 8
	cases := []struct {
		kind   string
		x, z   int32
		sounds int
	}{
		{"shulker_bullet", 3, waterZ, 0},
		{"wither_skull", 5, waterZ, 0},
		{"snowball", 7, waterZ, 1},
		{"shulker_bullet", 3, rainZ, 0},
		{"wither_skull", 5, rainZ, 0},
		{"snowball", 7, rainZ, 1},
	}
	for i, tc := range cases {
		if wantRain := tc.z == rainZ; srv.RainingAtInDimension(world.DimensionName, tc.x, y, tc.z) != wantRain {
			t.Fatalf("rain at (%d, %d, %d): want %t", tc.x, y, tc.z, wantRain)
		}
		c.ChatCommand(fmt.Sprintf(`summon %s %d.5 %d %d.5 {Fire:50s,NoGravity:1b,Motion:[0d,0d,0d],Tags:["douse%d"]}`, tc.kind, tc.x, y, tc.z, i))
	}
	c.Settle()
	heard, _, _ := servertest.CollectSoundsTicks(c, srv, 1)
	fizzles := make(map[[3]int32]int)
	for _, s := range heard {
		if s.Name == "minecraft:entity.generic.extinguish_fire" {
			fizzles[[3]int32{s.X, s.Y, s.Z}]++
		}
	}

	for i, tc := range cases {
		pos := [3]int32{tc.x*8 + 4, y * 8, tc.z*8 + 4}
		if got := fizzles[pos]; got != tc.sounds {
			t.Errorf("%s at (%d.5, %d, %d.5) played %d extinguish sounds, want %d", tc.kind, tc.x, y, tc.z, got, tc.sounds)
		}
		delete(fizzles, pos)
		cmd := fmt.Sprintf("data get entity @e[tag=douse%d,limit=1] Fire", i)
		if fire := standCommandText(t, c, cmd, "commands.data.entity.query").With[1].Plain(); fire != "0s" {
			t.Errorf("%s at (%d.5, %d, %d.5) Fire = %q, want 0s", tc.kind, tc.x, y, tc.z, fire)
		}
	}
	if len(fizzles) != 0 {
		t.Errorf("extinguish sounds at unexpected positions (eighths of a block): %v", fizzles)
	}
}

func TestWaterSplashPotionPutsOutABurningArmorStand(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Tester", servertest.OpsListing(t, "Tester"))
	servertest.HoldTicks(t, srv)
	standCommandText(t, c, "fill 2 63 2 8 63 8 barrier", "commands.fill.success")
	c.ChatCommand(`summon minecraft:armor_stand 5.5 64 5.5 {Fire:100s,Tags:["splashed"]}`)
	c.Settle()
	c.ChatCommand(`summon splash_potion 5.5 66.1 5.5 {Item:{id:"minecraft:splash_potion",count:1,components:{"minecraft:potion_contents":{potion:"minecraft:water"}}},Motion:[0.0,-0.6,0.0]}`)
	heard, _, _ := servertest.CollectSoundsTicks(c, srv, 30)
	fizzled := false
	for _, s := range heard {
		fizzled = fizzled || s.Name == "minecraft:entity.generic.extinguish_fire"
	}
	if !fizzled {
		t.Error("the doused armor stand's fizz was not heard")
	}
	fire := standCommandText(t, c, "data get entity @e[tag=splashed,limit=1] Fire", "commands.data.entity.query").With[1].Plain()
	if fire != "0s" {
		t.Errorf("armor stand Fire = %s, want 0s", fire)
	}
}
