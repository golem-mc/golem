package commands

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestPlaceInlineNestedFeatureCodecs(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelType = "minecraft:flat"
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)

	const tree = `{type:tree,trunk_provider:{id:oak_log},trunk_placer:{type:straight_trunk_placer,base_height:4,height_rand_a:0,height_rand_b:0},foliage_provider:{id:oak_leaves},foliage_placer:{type:blob_foliage_placer,radius:2,offset:0,height:3},minimum_size:{type:two_layers_feature_size},decorators:[],below_trunk_provider:{id:dirt}}`
	const patch = `{type:vegetation_patch,replaceable:"grass_block",ground_state:{id:gold_block},vegetation_feature:{feature:{type:simple_block,to_place:{id:emerald_block}},placement:[]},surface:floor,depth:{type:very_biased_to_bottom,min_inclusive:1,max_inclusive:1},extra_bottom_block_chance:0,vertical_range:1,vegetation_chance:1,xz_radius:0,extra_edge_column_chance:0}`
	const large = `{type:large_dripstone,replaceable_blocks:"stone",column_radius:2,height_scale:1,max_column_radius_to_cave_height_ratio:0.5f,stalactite_bluntness:1,stalagmite_bluntness:1,wind_speed:0,min_radius_for_wind:0,min_bluntness_for_wind:0}`
	const pointed = `{type:speleothem,base_block:dripstone_block,pointed_block:pointed_dripstone,replaceable_blocks:"stone",chance_of_taller_generation:0}`
	const cluster = `{type:speleothem_cluster,base_block:dripstone_block,pointed_block:pointed_dripstone,replaceable_blocks:"stone",floor_to_ceiling_search_range:10,height:4,radius:2,max_stalagmite_stalactite_height_diff:2,height_deviation:1,speleothem_block_layer_thickness:1,density:1,wetness:1,chance_of_speleothem_at_max_distance_from_center:0.5f,max_distance_from_edge_affecting_chance_of_speleothem:1,max_distance_from_center_affecting_height_bias:1}`

	place := func(def string, x, y, z int64) {
		t.Helper()
		c.ChatCommand(fmt.Sprintf("place feature %s %d %d %d", def, x, y, z))
		got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
		var want protocol.Buffer
		want.PutText(protocol.Text{
			Translate: "commands.place.feature.success.inline",
			With:      []protocol.Text{servertest.NumberText(x), servertest.NumberText(y), servertest.NumberText(z)},
		})
		want.PutBool(false)
		if !bytes.Equal(got, want.Bytes()) {
			t.Fatalf("place feature %s answered %q, want inline success", def, got)
		}
	}

	for _, def := range []string{tree, patch, large, pointed, cluster} {
		c.ChatCommand("place feature " + def + " 100000 -60 24")
		got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
		if !bytes.Contains(got, []byte("argument.pos.unloaded")) {
			t.Errorf("valid feature %s answered %q, want unloaded position", def, got)
			if bytes.Contains(got, []byte("argument.resource_or_id.failed_to_parse")) {
				c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
			}
		}
	}

	// Probe an unloaded destination so a valid definition fails with the unloaded
	// position error. Malformed fields must fail during argument decoding.
	for _, tc := range []struct{ name, def, from, to string }{
		{"missing soil", tree, ",below_trunk_provider:{id:dirt}", ""},
		{"trunk height", tree, "base_height:4", "base_height:33"},
		{"foliage radius", tree, "radius:2", "radius:17"},
		{"minimum size", tree, "type:two_layers_feature_size", "type:two_layers_feature_size,lower_size:17"},
		{"decorator directions", tree, "decorators:[]", "decorators:[{type:attached_to_logs,probability:1,block_provider:{id:stone},directions:[]}]"},
		{"patch depth", patch, "min_inclusive:1,max_inclusive:1", "min_inclusive:1,max_inclusive:129"},
		{"patch holder", patch, `replaceable:"grass_block"`, "replaceable:1"},
		{"patch missing tag", patch, `replaceable:"grass_block"`, `replaceable:"#test:missing"`},
		{"patch chance", patch, "vegetation_chance:1", "vegetation_chance:2"},
		{"waterlogged patch search", strings.Replace(patch, "type:vegetation_patch", "type:waterlogged_vegetation_patch", 1), "vertical_range:1", "vertical_range:0"},
		{"dripstone radius", large, "column_radius:2", "column_radius:{type:uniform,min_inclusive:4,max_inclusive:3}"},
		{"dripstone scale", large, "height_scale:1", "height_scale:{type:uniform,min_inclusive:0,max_exclusive:21}"},
		{"pointed chance", pointed, "chance_of_taller_generation:0", "chance_of_taller_generation:-1"},
		{"cluster wetness", cluster, "wetness:1", "wetness:{type:clamped_normal,mean:1,deviation:0,min:2,max:1}"},
	} {
		def := strings.Replace(tc.def, tc.from, tc.to, 1)
		c.ChatCommand("place feature " + def + " 100000 -60 24")
		got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
		if !bytes.Contains(got, []byte("argument.resource_or_id.failed_to_parse")) {
			t.Errorf("%s answered %q, want a decode error", tc.name, got)
			continue
		}
		c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	}

	place(tree, 48, -60, 24)
	wantBlock(t, srv, 48, -60, 24, "minecraft:oak_log", nil)
	wantBlock(t, srv, 48, -57, 24, "minecraft:oak_log", nil)

	place(patch, 56, -60, 24)
	wantBlock(t, srv, 56, -61, 24, "minecraft:gold_block", nil)
	wantBlock(t, srv, 56, -60, 24, "minecraft:emerald_block", nil)

	c.ChatCommand("setblock 52 -61 24 minecraft:stone")
	c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	place(pointed, 52, -60, 24)
	wantBlock(t, srv, 52, -61, 24, "minecraft:dripstone_block", nil)
	wantBlock(t, srv, 52, -60, 24, "minecraft:pointed_dripstone", map[string]string{"vertical_direction": "up", "thickness": "tip"})
}
