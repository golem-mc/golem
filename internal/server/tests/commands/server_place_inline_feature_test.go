package commands

import (
	"bytes"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

const inlineWaterLake = `{type:lake,fluid:{id:water},barrier:{id:air},can_place_feature:{type:"true"},can_replace_with_air_or_fluid:{type:"true"},can_replace_with_barrier:{type:"true"}}`

func TestPlaceInlineWaterLake(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelType = "minecraft:flat"
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand("fillbiome 36 -60 12 59 -45 35 minecraft:snowy_plains")
	c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)

	var want protocol.Buffer
	want.PutText(protocol.Text{
		Translate: "commands.place.feature.success.inline",
		With:      []protocol.Text{servertest.NumberText(48), servertest.NumberText(-52), servertest.NumberText(24)},
	})
	want.PutBool(false)

	// A shallow roll can miss one half of the grid. Try fresh stone if it does.
	for range 4 {
		c.ChatCommand("fill 40 -56 16 55 -49 31 minecraft:stone")
		c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
		// The corner cannot touch the lake's rim, but the freeze pass visits it.
		c.ChatCommand("setblock 40 -52 16 minecraft:water")
		c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
		c.ChatCommand("place feature " + inlineWaterLake + " 48 -52 24")
		got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
		if !bytes.Equal(got, want.Bytes()) {
			if bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.place.feature.failed")) {
				t.Fatal("place feature refused the inline lake with commands.place.feature.failed")
			}
			t.Fatalf("place feature answered %q, want %q with coordinates", got, "commands.place.feature.success.inline")
		}
		wantBlock(t, srv, 40, -52, 16, "minecraft:ice", nil)
		wantBlock(t, srv, 40, -56, 16, "minecraft:stone", nil)

		var water, cavity bool
		for x := int32(40); x <= 55; x++ {
			for z := int32(16); z <= 31; z++ {
				for y := int32(-56); y <= -49; y++ {
					block := registry.BlockOf(srv.BlockAt(x, y, z))
					water = water || y < -52 && block == registry.BlockWater
					cavity = cavity || y >= -52 && block == registry.BlockCaveAir
				}
			}
		}
		if water && cavity {
			if !c.ReadTicks(srv, 1, func(id int32, data []byte) bool {
				for _, change := range servertest.BlockChangesIn(t, id, data) {
					if change.X >= 40 && change.X <= 55 && change.Z >= 16 && change.Z <= 31 &&
						change.Y >= -52 && change.Y <= -49 && registry.BlockOf(change.State) == registry.BlockCaveAir {
						return true
					}
				}
				return false
			}) {
				t.Fatal("the client received no cave air updates")
			}
			return
		}
	}
	t.Fatal("inline water lakes left no water below a carved cavity")
}

func TestPlaceInlineLakeRefusals(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelType = "minecraft:flat"
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)

	c.ChatCommand(`place feature {type:lake, fluid:{id:water}, barrier:{id:air}, can_place_feature:{type:volume_match, min:[I;0,0,0], max:[I;17,0,0], match:{type:"true"}}, can_replace_with_air_or_fluid:{type:"true"}, can_replace_with_barrier:{type:"true"}} 48 -52 24`)
	got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	want := servertest.CommandErrorMessageForTest("argument.resource_or_id.failed_to_parse",
		"placed feature: max coordinates must be within 16 blocks")
	if !bytes.Equal(got, want) {
		t.Fatalf("out-of-range lake predicate answered %q, want a feature decode error", got)
	}
	c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat) // parse error context

	const noiseFields = `seed:0,noise:{firstOctave:0,amplitudes:[1.0]},scale:1.0`
	const threshold = `{type:noise_threshold,` + noiseFields + `,threshold:0.0,high_chance:1.0,default_state:{id:water}`
	const randomized = `{type:randomized_int,source:{id:water},property:level,values:`
	for _, tc := range []struct {
		name, fluid, message string
	}{
		{"empty noise states", `{type:noise,` + noiseFields + `,states:[]}`, "state list must not be empty"},
		{"empty low states", threshold + `,low_states:[],high_states:[{id:water}]}`, "state list must not be empty"},
		{"empty high states", threshold + `,low_states:[{id:water}],high_states:[]}`, "state list must not be empty"},
		{"reversed uniform", randomized + `{type:uniform,min_inclusive:2,max_inclusive:1}}`, "max_inclusive must be at least min_inclusive"},
		{"reversed clamped normal", randomized + `{type:clamped_normal,mean:0.0,deviation:1.0,min_inclusive:2,max_inclusive:1}}`, "max_inclusive must be at least min_inclusive"},
		{"reversed biased to bottom", randomized + `{type:biased_to_bottom,min_inclusive:2,max_inclusive:1}}`, "max_inclusive must be at least min_inclusive"},
		{"reversed clamped", randomized + `{type:clamped,source:1,min_inclusive:2,max_inclusive:1}}`, "max_inclusive must be at least min_inclusive"},
		{"reversed trapezoid", randomized + `{type:trapezoid,min:2,max:1,plateau:0}}`, "max must be at least min"},
		{"oversized plateau", randomized + `{type:trapezoid,min:0,max:2,plateau:3}}`, "plateau must not exceed the span"},
		{"empty distribution", randomized + `{type:weighted_list,distribution:[]}}`, "invalid total int provider weight 0"},
		{"zero total weight", randomized + `{type:weighted_list,distribution:[{data:0,weight:0}]}}`, "invalid total int provider weight 0"},
		{"negative weight", randomized + `{type:weighted_list,distribution:[{data:0,weight:-1},{data:1,weight:2}]}}`, "weight must be non-negative"},
		{"overflowing total weight", randomized + `{type:weighted_list,distribution:[{data:0,weight:2147483647},{data:1,weight:1}]}}`, "invalid total int provider weight 2147483648"},
	} {
		lake := strings.Replace(inlineWaterLake, "{id:water}", tc.fluid, 1)
		c.ChatCommand("place feature " + lake + " 48 -52 24")
		got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
		want := servertest.CommandErrorMessageForTest("argument.resource_or_id.failed_to_parse", "placed feature: "+tc.message)
		if !bytes.Equal(got, want) {
			t.Fatalf("%s: inline lake answered %q, want %q", tc.name, got, want)
		}
		c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat) // parse error context
	}

	c.ChatCommand("place feature " + strings.ReplaceAll(inlineWaterLake, ",", ", ") + " 100000 -52 24")
	got = c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	want = servertest.CommandErrorMessageForTest("argument.pos.unloaded")
	if !bytes.Equal(got, want) {
		t.Fatalf("unloaded inline lake answered %q, want argument.pos.unloaded", got)
	}

	// An unloaded position lets us check the codec accepts this plateau without placing a lake.
	lake := strings.Replace(inlineWaterLake, "{id:water}", randomized+`{type:trapezoid,min:0,max:2,plateau:-1}}`, 1)
	c.ChatCommand("place feature " + lake + " 100000 -52 24")
	got = c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	if !bytes.Equal(got, want) {
		t.Fatalf("negative plateau answered %q, want argument.pos.unloaded", got)
	}
}
