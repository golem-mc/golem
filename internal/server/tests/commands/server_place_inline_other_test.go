package commands

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestPlaceInlineOtherFeatures runs inline non-lake definitions: a nested
// replace_single_block rule and a fill_layer, then a malformed one.
func TestPlaceInlineOtherFeatures(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelType = "minecraft:flat"
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)

	success := func(x, y, z int64) []byte {
		var want protocol.Buffer
		want.PutText(protocol.Text{
			Translate: "commands.place.feature.success.inline",
			With:      []protocol.Text{servertest.NumberText(x), servertest.NumberText(y), servertest.NumberText(z)},
		})
		want.PutBool(false)
		return want.Bytes()
	}

	c.ChatCommand("setblock 48 -52 24 minecraft:stone")
	c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	c.ChatCommand(`place feature {type:replace_single_block,targets:[{target:{predicate_type:"minecraft:tag_match",tag:"minecraft:base_stone_overworld"},state:{Name:"minecraft:furnace",Properties:{lit:"true"}}}]} 48 -52 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(48, -52, 24)) {
		t.Fatalf("replace_single_block answered %q", got)
	}
	wantBlock(t, srv, 48, -52, 24, "minecraft:furnace", map[string]string{"lit": "true", "facing": "north"})

	// The flat world is air from y=-60 up; layer 10 above the bottom is -54.
	c.ChatCommand(`place feature {type:fill_layer,height:10,state:{Name:"minecraft:glass"}} 48 -52 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(48, -52, 24)) {
		t.Fatalf("fill_layer answered %q", got)
	}
	wantBlock(t, srv, 48, -54, 24, "minecraft:glass", nil)
	wantBlock(t, srv, 63, -54, 39, "minecraft:glass", nil)

	// block_match and a random_block_match chance above 1 replace the origin block.
	c.ChatCommand(`place feature {type:replace_single_block,targets:[{target:{predicate_type:"minecraft:block_match",block:"minecraft:furnace"},state:{Name:"minecraft:gold_block"}}]} 48 -52 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(48, -52, 24)) {
		t.Fatalf("block_match answered %q", got)
	}
	wantBlock(t, srv, 48, -52, 24, "minecraft:gold_block", nil)
	c.ChatCommand(`place feature {type:replace_single_block,targets:[{target:{predicate_type:"minecraft:random_block_match",block:"minecraft:gold_block",probability:2.0f},state:"minecraft:iron_block"}]} 48 -52 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(48, -52, 24)) {
		t.Fatalf("random_block_match answered %q", got)
	}
	wantBlock(t, srv, 48, -52, 24, "minecraft:iron_block", nil)

	// A negative state-match chance falls through to the unprefixed block_match.
	c.ChatCommand(`place feature {type:replace_single_block,targets:[{target:{predicate_type:"random_blockstate_match",block_state:"iron_block",probability:-0.5f},state:"emerald_block"},{target:{predicate_type:"block_match",block:"iron_block"},state:"diamond_block"}]} 48 -52 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(48, -52, 24)) {
		t.Fatalf("unprefixed block_match answered %q", got)
	}
	wantBlock(t, srv, 48, -52, 24, "minecraft:diamond_block", nil)

	// spring_feature places a fluid when surrounded by the configured valid rocks and holes.
	c.ChatCommand("fill 44 -53 23 46 -51 25 minecraft:stone")
	c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	c.ChatCommand("setblock 45 -52 24 minecraft:air")
	c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	c.ChatCommand("setblock 46 -52 24 minecraft:air")
	c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	c.ChatCommand(`place feature {type:spring_feature,state:{id:"minecraft:water"},requires_block_below:1b,rock_count:4,hole_count:1,valid_blocks:"stone"} 45 -52 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(45, -52, 24)) {
		t.Fatalf("spring_feature answered %q", got)
	}
	wantBlock(t, srv, 45, -52, 24, "minecraft:water", map[string]string{"level": "0"})

	wantBlock(t, srv, 46, -52, 24, "minecraft:air", nil)
	servertest.RunTicks(t, srv, 1)
	wantBlock(t, srv, 46, -52, 24, "minecraft:water", map[string]string{"level": "1"})

	// Reversed geode corners still enclose the filling provider's center.
	c.ChatCommand(`place feature {type:geode,blocks:{filling_provider:{id:"minecraft:glass"},inner_layer_provider:{id:"minecraft:gold_block"},alternate_inner_layer_provider:{id:"minecraft:diamond_block"},middle_layer_provider:{id:"minecraft:emerald_block"},outer_layer_provider:{id:"minecraft:obsidian"},inner_placements:[{id:"minecraft:amethyst_cluster"}],cannot_replace:"#minecraft:features_cannot_replace",invalid_blocks:"#minecraft:geode_invalid_blocks"},layers:{},crack:{generate_crack_chance:0.0d},outer_wall_distance:1,distribution_points:1,point_offset:1,min_gen_offset:4,max_gen_offset:-3,invalid_blocks_threshold:10} 36 -52 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(36, -52, 24)) {
		t.Fatalf("geode answered %q", got)
	}
	wantBlock(t, srv, 37, -51, 25, "minecraft:glass", nil)

	// Put a narrow stone floor across the generation write boundary (x=32)
	// and past the region's 5x5 proto cache (x=16).
	c.ChatCommand("fill 14 14 23 32 15 25 minecraft:stone")
	c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	c.ChatCommand("setblock 48 15 24 minecraft:stone")
	c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	c.ChatCommand("setblock 48 16 24 minecraft:water")
	c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	c.ChatCommand(`place feature {type:underwater_magma,floor_search_range:2,placement_radius_around_floor:34,placement_probability_per_valid_position:1.0f} 48 16 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(48, 16, 24)) {
		t.Fatalf("underwater_magma answered %q", got)
	}
	wantBlock(t, srv, 31, 15, 24, "minecraft:magma_block", nil)
	wantBlock(t, srv, 15, 15, 24, "minecraft:magma_block", nil)

	// A malformed definition fails before the unloaded position is checked.
	for name, def := range map[string]string{
		"spring boolean":         `{type:spring_feature,state:{id:water},valid_blocks:"stone",requires_block_below:"oops"}`,
		"missing prioritize_tip": `{type:block_column,layers:[],direction:"up",allowed_placement:{type:"true"}}`,
		"column_count":           `{type:stepped_column_cluster,block:{id:stone},continue_through:{type:"true"},can_replace:{type:"true"},cannot_place_on:"#minecraft:air",cluster_reach:1,column_count:151,column_reach:1,height:3}`,
		"disk radius":            `{type:disk,half_height:1,radius:9,target:{type:"true"},state_provider:{id:stone}}`,
		"geode wall":             `{type:geode,blocks:{filling_provider:{id:"minecraft:air"},inner_layer_provider:{id:"minecraft:stone"},alternate_inner_layer_provider:{id:"minecraft:stone"},middle_layer_provider:{id:"minecraft:stone"},outer_layer_provider:{id:"minecraft:stone"},inner_placements:[{id:"minecraft:stone"}],cannot_replace:"bedrock",invalid_blocks:"air"},layers:{},crack:{},outer_wall_distance:21,invalid_blocks_threshold:1}`,
	} {
		c.ChatCommand("place feature " + def + " 100000 -52 24")
		got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
		if !bytes.Contains(got, []byte("argument.resource_or_id.failed_to_parse")) {
			t.Fatalf("%s answered %q, want a decode error", name, got)
		}
		c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	}

	// A zero-reach cluster stacks its columns on the origin; each starts one step off it, where the floor is.
	c.ChatCommand("fill 49 -52 23 51 -48 25 minecraft:air")
	c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	c.ChatCommand("fill 49 -53 23 51 -53 25 minecraft:stone")
	c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	c.ChatCommand(`place feature {type:stepped_column_cluster,block:{id:stone},continue_through:{type:"true"},can_replace:{type:matching_blocks,blocks:"minecraft:air"},cannot_place_on:"#minecraft:leaves",cluster_reach:0,column_count:5,column_reach:1,height:3} 50 -52 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(50, -52, 24)) {
		t.Fatalf("stepped_column_cluster answered %q", got)
	}
	wantBlock(t, srv, 51, -52, 24, "minecraft:stone", nil)
	wantBlock(t, srv, 51, -50, 24, "minecraft:stone", nil)

	// A malformed definition fails while decoding, before the position is checked.
	c.ChatCommand(`place feature {type:fill_layer,height:5000,state:{Name:"minecraft:glass"}} 100000 -52 24`)
	got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	want := servertest.CommandErrorMessageForTest("argument.resource_or_id.failed_to_parse", "placed feature: fill_layer: height out of range")
	if !bytes.Equal(got, want) {
		t.Fatalf("oversized fill_layer answered %q, want a feature decode error", got)
	}
	c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	c.ChatCommand(`place feature {type:no_such_feature} 48 -52 24`)
	got = c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	if bytes.Equal(got, success(48, -52, 24)) {
		t.Fatal("unknown feature type was accepted")
	}
}
