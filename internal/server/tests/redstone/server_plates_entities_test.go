package redstone

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

var plateEntityCases = []struct {
	plate string
	prop  string
	want  string
}{
	{"minecraft:oak_pressure_plate", "powered", "true"},
	{"minecraft:stone_pressure_plate", "powered", "false"},
	{"minecraft:light_weighted_pressure_plate", "power", "1"},
}

func TestPrimedTNTPressesPlates(t *testing.T) {
	t.Parallel()
	for _, tc := range plateEntityCases {
		t.Run(tc.plate, func(t *testing.T) {
			t.Parallel()
			srv, _ := plateServer(t, tc.plate)
			if srv.SpawnTNT(plateX+0.5, plateY, plateZ+0.5, 600) == 0 {
				t.Fatal("SpawnTNT came to nothing")
			}
			expectPlateSettles(t, srv, tc.prop, tc.want)
		})
	}
}

func TestBoatPressesPlates(t *testing.T) {
	t.Parallel()
	for _, tc := range plateEntityCases {
		t.Run(tc.plate, func(t *testing.T) {
			t.Parallel()
			srv, _ := plateServer(t, tc.plate)
			if srv.SpawnBoat(plateX+0.5, plateY, plateZ+0.5, "minecraft:oak_boat") == 0 {
				t.Fatal("SpawnBoat came to nothing")
			}
			expectPlateSettles(t, srv, tc.prop, tc.want)
		})
	}
}

func TestArmorStandPressesEveryPlate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		plate, prop, want, nbt string
	}{
		{"minecraft:oak_pressure_plate", "powered", "true", ""},
		{"minecraft:stone_pressure_plate", "powered", "true", ""},
		{"minecraft:light_weighted_pressure_plate", "power", "1", ""},
		{"minecraft:stone_pressure_plate", "powered", "false", " {Marker:1b}"},
		{"minecraft:oak_pressure_plate", "powered", "false", " {NoGravity:1b}"},
	}
	for _, tc := range cases {
		t.Run(tc.plate+tc.nbt, func(t *testing.T) {
			t.Parallel()
			srv, c := plateServer(t, tc.plate)
			c.ChatCommand(fmt.Sprintf("summon minecraft:armor_stand %d.5 %d %d.5%s", plateX, plateY, plateZ, tc.nbt))
			c.Settle()
			servertest.AwaitTicks(t, srv, 10)
			if got := plateProps(srv)[tc.prop]; got != tc.want {
				t.Errorf("%s = %q, want %q", tc.prop, got, tc.want)
			}
		})
	}
}

func TestHoldOnlyEntitiesKeepAPlateDown(t *testing.T) {
	t.Parallel()
	for _, kind := range []struct{ id, nbt string }{
		{"area_effect_cloud", ""},
		{"evoker_fangs", " {Warmup:1000}"},
		{"eye_of_ender", ""},
		{"armor_stand", " {NoGravity:1b}"},
		{"cushion", ""},
	} {
		t.Run(kind.id, func(t *testing.T) {
			t.Parallel()
			srv, c := plateServer(t, "minecraft:oak_pressure_plate")
			c.ChatCommand(fmt.Sprintf("summon minecraft:item %d.5 %d %d.5 {Age:5960,Item:{id:\"minecraft:stick\",count:1}}", plateX, plateY, plateZ))
			c.ChatCommand(fmt.Sprintf("summon minecraft:%s %d.5 %d %d.5%s", kind.id, plateX, plateY, plateZ, kind.nbt))
			c.Settle()
			servertest.AwaitTicks(t, srv, 60)
			expectPlateSettles(t, srv, "powered", "true")
		})
	}
}

func TestBatDoesNotPressPlates(t *testing.T) {
	t.Parallel()
	for _, plate := range []string{"minecraft:oak_pressure_plate", "minecraft:stone_pressure_plate"} {
		t.Run(plate, func(t *testing.T) {
			t.Parallel()
			srv, c := plateServer(t, plate)
			c.ChatCommand(fmt.Sprintf("summon minecraft:bat %d.5 %d %d.5 {NoAI:1b}", plateX, plateY, plateZ))
			c.Settle()
			servertest.AwaitTicks(t, srv, 10)
			if got := plateProps(srv)["powered"]; got != "false" {
				t.Errorf("powered = %q, want false", got)
			}
		})
	}
}

func TestSnowballBreakingOnPlatePressesIt(t *testing.T) {
	t.Parallel()
	for _, tc := range plateEntityCases {
		t.Run(tc.plate, func(t *testing.T) {
			t.Parallel()
			srv, c := plateServer(t, tc.plate)
			c.ChatCommand(fmt.Sprintf("summon minecraft:snowball %d.5 %d %d.5 {Motion:[0.0d,-0.6d,0.0d]}", plateX, plateY+3, plateZ))
			c.Settle()
			servertest.AwaitTicks(t, srv, 10)
			if got := plateProps(srv)[tc.prop]; got != tc.want {
				t.Errorf("%s = %q, want %q", tc.prop, got, tc.want)
			}
		})
	}
}
