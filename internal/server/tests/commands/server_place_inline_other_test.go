package commands

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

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
	c.ChatCommand(`place feature {type:replace_single_block,targets:[{target:{predicate_type:"minecraft:tag_match",tag:"minecraft:base_stone_overworld"},state:{id:"minecraft:furnace",properties:{lit:"true"}}}]} 48 -52 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(48, -52, 24)) {
		t.Fatalf("replace_single_block answered %q", got)
	}
	wantBlock(t, srv, 48, -52, 24, "minecraft:furnace", map[string]string{"lit": "true", "facing": "north"})

	c.ChatCommand(`place feature {type:fill_layer,height:10,state:{id:"minecraft:glass"}} 48 -52 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(48, -52, 24)) {
		t.Fatalf("fill_layer answered %q", got)
	}
	wantBlock(t, srv, 48, -54, 24, "minecraft:glass", nil)
	wantBlock(t, srv, 63, -54, 39, "minecraft:glass", nil)

	c.ChatCommand(`place feature {type:replace_single_block,targets:[{target:{predicate_type:"minecraft:block_match",block:"minecraft:furnace"},state:{id:"minecraft:gold_block"}}]} 48 -52 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(48, -52, 24)) {
		t.Fatalf("block_match answered %q", got)
	}
	wantBlock(t, srv, 48, -52, 24, "minecraft:gold_block", nil)
	c.ChatCommand(`place feature {type:replace_single_block,targets:[{target:{predicate_type:"minecraft:random_block_match",block:"minecraft:gold_block",probability:2.0f},state:"minecraft:iron_block"}]} 48 -52 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(48, -52, 24)) {
		t.Fatalf("random_block_match answered %q", got)
	}
	wantBlock(t, srv, 48, -52, 24, "minecraft:iron_block", nil)

	c.ChatCommand(`place feature {type:replace_single_block,targets:[{target:{predicate_type:"random_blockstate_match",block_state:"iron_block",probability:-0.5f},state:"emerald_block"},{target:{predicate_type:"block_match",block:"iron_block"},state:"diamond_block"}]} 48 -52 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(48, -52, 24)) {
		t.Fatalf("unprefixed block_match answered %q", got)
	}
	wantBlock(t, srv, 48, -52, 24, "minecraft:diamond_block", nil)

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
	servertest.RunTicks(t, srv, 4)
	wantBlock(t, srv, 46, -52, 24, "minecraft:air", nil)
	servertest.RunTicks(t, srv, 1)
	wantBlock(t, srv, 46, -52, 24, "minecraft:water", map[string]string{"level": "1"})

	c.ChatCommand(`place feature {type:geode,blocks:{filling_provider:{id:"minecraft:glass"},inner_layer_provider:{id:"minecraft:gold_block"},alternate_inner_layer_provider:{id:"minecraft:diamond_block"},middle_layer_provider:{id:"minecraft:emerald_block"},outer_layer_provider:{id:"minecraft:obsidian"},inner_placements:[{id:"minecraft:amethyst_cluster"}],cannot_replace:"#minecraft:features_cannot_replace",invalid_blocks:"#minecraft:geode_invalid_blocks"},layers:{},crack:{generate_crack_chance:0.0d},outer_wall_distance:1,distribution_points:1,point_offset:1,min_gen_offset:4,max_gen_offset:-3,invalid_blocks_threshold:10} 36 -52 24`)
	if got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat); !bytes.Equal(got, success(36, -52, 24)) {
		t.Fatalf("geode answered %q", got)
	}
	wantBlock(t, srv, 37, -51, 25, "minecraft:glass", nil)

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

	c.ChatCommand(`place feature {type:fill_layer,height:5000,state:{id:"minecraft:glass"}} 100000 -52 24`)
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

func TestPlaceInlineFeatureKeysFollowVanilla(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelType = "minecraft:flat"
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)

	for i, tc := range []struct {
		def    string
		placed bool
	}{
		{`{type:"minecraft:simple_block",to_place:{id:"minecraft:stone"},foo:1}`, true},
		{`{type:"minecraft:simple_block",config:{to_place:{id:"minecraft:stone"}}}`, false},
		{`{type:"minecraft:spring_feature",state:{Name:"minecraft:water",Properties:{falling:"true"}},valid_blocks:["minecraft:stone"]}`, false},
		{`{type:"minecraft:block_predicate_filter",predicate:{type:"minecraft:would_survive",state:{Name:"minecraft:dandelion"}},feature:{feature:{type:"minecraft:simple_block",to_place:{id:"minecraft:stone"}},placement:[]}}`, false},
	} {
		x := int64(48 + 4*i)
		c.ChatCommand(fmt.Sprintf("place feature %s %d -52 24", tc.def, x))
		got := c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
		if tc.placed {
			wantBlock(t, srv, int32(x), -52, 24, "minecraft:stone", nil)
			continue
		}
		if bytes.Contains(got, []byte("commands.place.feature.success")) {
			t.Fatalf("case %d was accepted", i)
		}
		c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
		wantBlock(t, srv, int32(x), -52, 24, "minecraft:air", nil)
	}
}

func TestPlaceInlineBlockPredicates(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelType = "minecraft:flat"
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)

	glass := `{id:"minecraft:glass"}`
	rules := `{type:"minecraft:rule_based",rules:[{if_true:{type:"minecraft:matching_blocks",blocks:"minecraft:stone",offset:[0,-1,0]},then:` + glass + `}]}`
	for i, tc := range []struct {
		name, pred, place string
		placed            bool
	}{
		{name: "unobstructed", pred: `{type:"minecraft:unobstructed"}`, placed: true},
		{name: "unobstructed ignores offset", pred: `{type:"minecraft:unobstructed",offset:[0,5,0]}`, placed: true},
		{name: "fluid tag", pred: `{type:"minecraft:matching_fluids",fluids:"#minecraft:water",offset:[1,0,0]}`, placed: true},
		{name: "no rule matches", place: rules},
		{name: "plains", pred: `{type:"minecraft:matching_biomes",biomes:"minecraft:plains"}`, placed: true},
		{name: "desert", pred: `{type:"minecraft:matching_biomes",biomes:"minecraft:desert"}`},
		{name: "height in range", pred: `{type:"minecraft:height_range",min_inclusive:{absolute:-64},max_inclusive:{absolute:-60}}`, placed: true},
		{name: "height out of range", pred: `{type:"minecraft:height_range",min_inclusive:{absolute:0},max_inclusive:{absolute:10}}`},
	} {
		x := int64(40 + 4*i)
		pred, place := tc.pred, tc.place
		if pred == "" {
			pred = `{type:"minecraft:true"}`
		}
		if place == "" {
			place = glass
		}
		c.ChatCommand(fmt.Sprintf("setblock %d -60 24 minecraft:water", x+1))
		c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
		c.ChatCommand(fmt.Sprintf(`place feature {type:"minecraft:sequence",features:[{feature:{type:"minecraft:simple_block",to_place:%s},placement:[{type:"minecraft:block_predicate_filter",predicate:%s}]}]} %d -60 24`, place, pred, x))
		if tc.placed {
			z := int64(24)
			y := int64(-60)
			servertest.ExpectFeedbackSoon(t, c, nil, "commands.place.feature.success.inline",
				protocol.Text{Number: &x}, protocol.Text{Number: &y}, protocol.Text{Number: &z})
			wantBlock(t, srv, int32(x), -60, 24, "minecraft:glass", nil)
		} else {
			servertest.AwaitCommandFailure(t, c, "commands.place.feature.failed")
			wantBlock(t, srv, int32(x), -60, 24, "minecraft:air", nil)
		}
	}
}
