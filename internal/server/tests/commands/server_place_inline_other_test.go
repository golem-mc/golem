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
