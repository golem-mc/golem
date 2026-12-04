package commands

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

// replyKey is the translation key of a command's one reply line; a failure
// wraps its message in the line's extra.
func replyKey(out []protocol.Text) string {
	if len(out) != 1 {
		return fmt.Sprintf("%d lines", len(out))
	}
	if len(out[0].Extra) == 1 {
		return out[0].Extra[0].Translate
	}
	return out[0].Translate
}

const missingPath = "arguments.nbtpath.nothing_found"

// vanilla: BlockEntity.loadWithComponents, BlockEntity.saveWithFullMetadata
func TestDataMergeBlockDropsUnreadKeys(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Start(t, servertest.BlockTestConfig())
	servertest.HoldTicks(t, srv)
	// Keeps chunk (0,0) loaded with no player in it.
	if got := replyKey(srv.RunRconLine("forceload add 0 0 15 15")); got != "commands.forceload.added.single" {
		t.Fatalf("forceload: %q", got)
	}
	// kept is the value a query returns for a key the class reads.
	kept := map[string]string{"CustomName": `"zz"`, "lock": `{items: "minecraft:stick"}`, "LootTable": `"minecraft:chests/simple_dungeon"`, "Items": "3"}
	kinds := []struct {
		block string
		keeps map[string]bool
	}{
		{"lectern", nil},
		{"bell", nil},
		{"white_banner", map[string]bool{"CustomName": true}},
		{"skeleton_skull", nil},
		{"beehive", nil},
		{"vault", nil},
		{"chest", map[string]bool{"CustomName": true, "lock": true, "LootTable": true, "Items": true}},
	}
	tags := []struct{ key, query, tag string }{
		{"CustomName", "CustomName", `{CustomName:"zz"}`},
		{"lock", "lock", `{lock:{items:"minecraft:stick"}}`},
		{"LootTable", "LootTable", `{LootTable:"minecraft:chests/simple_dungeon",LootTableSeed:5L}`},
		// An untouched chest already saves an empty Items list.
		{"Items", "Items[0].count", `{Items:[{Slot:0b,id:"minecraft:stone",count:3}]}`},
	}
	// One position per case, all in chunk (0,0).
	n := 0
	for _, k := range kinds {
		for _, tg := range tags {
			x, z := n%16, 1+n/16
			n++
			t.Run(k.block+"/"+tg.key, func(t *testing.T) {
				place := srv.RunRconLine(fmt.Sprintf("setblock %d 64 %d minecraft:%s", x, z, k.block))
				if len(place) != 1 || place[0].Translate != "commands.setblock.success" {
					t.Fatalf("setblock: %+v", place)
				}
				merged := srv.RunRconLine(fmt.Sprintf("data merge block %d 64 %d %s", x, z, tg.tag))
				if len(merged) != 1 || merged[0].Translate != "commands.data.block.modified" {
					t.Fatalf("data merge: %+v", merged)
				}
				out := srv.RunRconLine(fmt.Sprintf("data get block %d 64 %d %s", x, z, tg.query))
				if len(out) != 1 {
					t.Fatalf("data get: %+v", out)
				}
				if !k.keeps[tg.key] {
					if got := replyKey(out); got != missingPath {
						t.Fatalf("%s after %s: reply %q, want %q", k.block, tg.key, got, missingPath)
					}
					return
				}
				if got := replyKey(out); got != "commands.data.block.query" {
					t.Fatalf("%s after %s: reply %q, want a value", k.block, tg.key, got)
				}
				if got := out[0].With[len(out[0].With)-1].Plain(); got != kept[tg.key] {
					t.Fatalf("%s after %s: value %s, want %s", k.block, tg.key, got, kept[tg.key])
				}
			})
		}
	}
}

// A command-loaded banner has no keepPacked, the chunk file's bookkeeping; a
// brushable block's hit_direction is read but never saved.
// vanilla: LevelChunk.getBlockEntityNbtForSaving, BrushableBlockEntity.saveAdditional
func TestDataMergeBlockKeepPackedAndHitDirection(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Start(t, servertest.BlockTestConfig())
	servertest.HoldTicks(t, srv)
	if got := replyKey(srv.RunRconLine("forceload add 0 0 15 15")); got != "commands.forceload.added.single" {
		t.Fatalf("forceload: %q", got)
	}
	run := func(want, line string) {
		t.Helper()
		out := srv.RunRconLine(line)
		if replyKey(out) != want {
			t.Fatalf("%s: %+v, want %s", line, out, want)
		}
	}
	run("commands.setblock.success", "setblock 2 64 2 minecraft:white_banner")
	run("commands.data.block.modified", "data merge block 2 64 2 {keepPacked:1b}")
	run(missingPath, "data get block 2 64 2 keepPacked")

	run("commands.setblock.success", `setblock 4 64 2 minecraft:suspicious_sand[dusted=3]{item:{id:"minecraft:diamond",count:1},hit_direction:2}`)
	run("commands.data.block.query", "data get block 4 64 2 item.id")
	run(missingPath, "data get block 4 64 2 hit_direction")
}

// A command-loaded brushable block tells its watchers the brushed face as a
// byte, and the hidden item unless a loot table loads.
// vanilla: BrushableBlockEntity.getUpdateTag, BrushableBlockEntity.loadAdditional
func TestSetblockBrushableUpdateCarriesHitDirection(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = config.MinDistance
	cfg.SimulationDistance = config.MinDistance
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)
	cases := []struct {
		name, tag string
		z         int
		item      bool
	}{
		{"direction", `{item:{id:"minecraft:diamond",count:1},hit_direction:2}`, 3, true},
		// The byte codec keeps the low 8 bits: 2^32 + 2 is north.
		{"narrowed", `{item:{id:"minecraft:diamond",count:1},hit_direction:4294967298L}`, 4, true},
		{"loot table", `{LootTable:"minecraft:archaeology/desert_pyramid",item:{id:"minecraft:diamond",count:1},hit_direction:2}`, 5, false},
	}
	for _, tc := range cases {
		c.ChatCommand(fmt.Sprintf("setblock 2 64 %d minecraft:suspicious_sand[dusted=3]%s", tc.z, tc.tag))
		r := protocol.NewReader(c.ExpectWithinTicks(srv, 1, protocol.IDPlayBlockEntityData))
		if x, y, z := r.ReadPosition(); x != 2 || y != 64 || z != int32(tc.z) {
			t.Errorf("%s: update position = (%d, %d, %d), want (2, 64, %d)", tc.name, x, y, z, tc.z)
		}
		r.ReadVarInt()
		tag, _, err := nbt.DecodeNetwork(r.Rest())
		if err != nil {
			t.Fatalf("%s: update tag: %v", tc.name, err)
		}
		data, _ := tag.(nbt.Compound)
		if got, ok := nbt.Get[nbt.Byte](data, "hit_direction"); !ok || got != 2 {
			t.Errorf("%s: hit_direction = %#v, want 2b: %v", tc.name, data["hit_direction"], data)
		}
		_, hasItem := data["item"]
		if hasItem != tc.item {
			t.Errorf("%s: update has item = %v, want %v: %v", tc.name, hasItem, tc.item, data)
		}
		if tc.item {
			item, _ := nbt.Get[nbt.Compound](data, "item")
			if id, _ := nbt.Get[nbt.String](item, "id"); id != "minecraft:diamond" {
				t.Errorf("%s: item id = %q, want minecraft:diamond: %v", tc.name, id, data)
			}
		}
	}
}
