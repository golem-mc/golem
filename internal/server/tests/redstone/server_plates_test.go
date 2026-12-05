package redstone

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/registry"
)

const plateX, plateY, plateZ = 12, 64, 0

var plateItems = []string{
	"minecraft:stone", "minecraft:dirt", "minecraft:cobblestone", "minecraft:oak_planks",
	"minecraft:sand", "minecraft:gravel", "minecraft:glass", "minecraft:oak_log",
	"minecraft:birch_log", "minecraft:bricks", "minecraft:white_wool", "minecraft:orange_wool",
	"minecraft:magenta_wool", "minecraft:light_blue_wool", "minecraft:yellow_wool", "minecraft:lime_wool",
}

func plateServer(t *testing.T, plate string) (*server.Server, *servertest.Client) {
	t.Helper()
	return plateServerWith(t, servertest.BlockState(t, plate))
}

func plateServerWith(t *testing.T, state uint16) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c, _ := servertest.JoinAs(t, servertest.BlockTestConfig(), "Plater", servertest.OpsListing(t, "Plater"))
	servertest.HoldTicks(t, srv)
	if !srv.SetBlock(plateX, plateY, plateZ, state) {
		t.Fatalf("could not place state %d", state)
	}
	return srv, c
}

func plateProps(srv *server.Server) map[string]string {
	_, props := servertest.StateProps(srv.BlockAt(plateX, plateY, plateZ))
	return props
}

func expectPlateSettles(t *testing.T, srv *server.Server, prop, want string) {
	t.Helper()
	servertest.UntilTicks(t, srv, 200, fmt.Sprintf("plate %s = %q", prop, want), func() bool {
		return plateProps(srv)[prop] == want
	})
	servertest.AwaitTicks(t, srv, 25)
	if got := plateProps(srv)[prop]; got != want {
		t.Fatalf("plate %s = %q after settling, want %q", prop, got, want)
	}
}

func TestItemsPressPlates(t *testing.T) {
	t.Parallel()
	cases := []struct {
		plate string
		items int
		stack int
		prop  string
		want  string
	}{
		{"minecraft:light_weighted_pressure_plate", 1, 1, "power", "1"},
		{"minecraft:light_weighted_pressure_plate", 2, 1, "power", "2"},
		{"minecraft:light_weighted_pressure_plate", 15, 1, "power", "15"},
		{"minecraft:light_weighted_pressure_plate", 16, 1, "power", "15"},
		{"minecraft:light_weighted_pressure_plate", 1, 64, "power", "1"},
		{"minecraft:heavy_weighted_pressure_plate", 1, 1, "power", "1"},
		{"minecraft:heavy_weighted_pressure_plate", 11, 1, "power", "2"},
		{"minecraft:oak_pressure_plate", 1, 1, "powered", "true"},
		{"minecraft:stone_pressure_plate", 1, 1, "powered", "false"},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%s/%dx%d", tc.plate, tc.items, tc.stack), func(t *testing.T) {
			t.Parallel()
			srv, _ := plateServer(t, tc.plate)
			for _, item := range plateItems[:tc.items] {
				if srv.SpawnItemEntity(plateX+0.5, plateY+0.125, plateZ+0.5, item, tc.stack) == 0 {
					t.Fatalf("could not spawn %s", item)
				}
			}
			expectPlateSettles(t, srv, tc.prop, tc.want)
		})
	}
}

func TestSpectatorDoesNotPressPlate(t *testing.T) {
	t.Parallel()
	srv, c := plateServer(t, "minecraft:oak_pressure_plate")
	c.ChatCommand("gamemode spectator")
	c.Settle()
	c.MoveTo(plateX+0.5, plateY, plateZ+0.5, 0, 0)
	c.Settle()
	servertest.AwaitTicks(t, srv, 5)
	if got := plateProps(srv)["powered"]; got != "false" {
		t.Fatalf("spectator pressed the plate: powered = %q", got)
	}
	c.ChatCommand("gamemode creative")
	c.Settle()
	servertest.AwaitTicks(t, srv, 40)
	expectPlateSettles(t, srv, "powered", "true")
}

func TestPlateClickSounds(t *testing.T) {
	t.Parallel()
	for plate, sound := range map[string]string{
		"minecraft:light_weighted_pressure_plate": "minecraft:block.metal_pressure_plate.click_on",
		"minecraft:oak_pressure_plate":            "minecraft:block.wooden_pressure_plate.click_on",
	} {
		t.Run(plate, func(t *testing.T) {
			t.Parallel()
			want, ok := registry.SoundEventID(sound)
			if !ok {
				t.Fatalf("no sound event %s", sound)
			}
			srv, c := plateServer(t, plate)
			srv.SpawnItemEntity(plateX+0.5, plateY+0.125, plateZ+0.5, "minecraft:stone", 1)
			heard := c.ReadTicks(srv, 5, func(id int32, data []byte) bool {
				if id != protocol.IDPlaySoundEffect {
					return false
				}
				r := protocol.NewReader(data)
				if got := r.ReadVarInt() - 1; got != want {
					t.Fatalf("sound = %d, want %d (%s)", got, want, sound)
				}
				if got := r.ReadVarInt(); got != protocol.SoundCategoryBlock {
					t.Errorf("category = %d, want blocks", got)
				}
				r.ReadI32()
				r.ReadI32()
				r.ReadI32()
				if vol, pitch := r.ReadF32(), r.ReadF32(); vol != 1 || pitch != 1 {
					t.Errorf("volume, pitch = %v, %v, want 1, 1", vol, pitch)
				}
				return true
			})
			if !heard {
				t.Fatalf("no click sound for %s", plate)
			}
		})
	}
}

func TestArrowsPressPlates(t *testing.T) {
	t.Parallel()
	cases := []struct {
		plate, prop, pressed, released string
	}{
		{"minecraft:oak_pressure_plate", "powered", "true", "false"},
		{"minecraft:light_weighted_pressure_plate", "power", "1", "0"},
		{"minecraft:stone_pressure_plate", "powered", "false", "false"},
	}
	for _, tc := range cases {
		t.Run(tc.plate, func(t *testing.T) {
			t.Parallel()
			srv, c := plateServer(t, tc.plate)
			srv.SpawnStuckArrow("disallowed", plateX+0.5, plateY+0.05, plateZ+0.5)
			expectPlateSettles(t, srv, tc.prop, tc.pressed)
			c.ChatCommand("kill @e[type=minecraft:arrow]")
			c.Settle()
			expectPlateSettles(t, srv, tc.prop, tc.released)
		})
	}
}

func TestArrowPressesWoodenButton(t *testing.T) {
	t.Parallel()
	for button, pressed := range map[string]string{
		"minecraft:oak_button":   "true",
		"minecraft:stone_button": "false",
	} {
		t.Run(button, func(t *testing.T) {
			t.Parallel()
			srv, c := plateServerWith(t, servertest.BlockStateWith(t, button, "face=floor,facing=north,powered=false"))
			srv.SpawnStuckArrow("disallowed", plateX+0.5, plateY+0.05, plateZ+0.5)
			expectPlateSettles(t, srv, "powered", pressed)
			c.ChatCommand("kill @e[type=minecraft:arrow]")
			c.Settle()
			expectPlateSettles(t, srv, "powered", "false")
		})
	}
}
