package commands

import (
	"fmt"
	"testing"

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
				want := missingPath
				if k.keeps[tg.key] {
					want = "commands.data.block.query"
				}
				if got := replyKey(out); got != want {
					t.Fatalf("%s after %s: reply %q, want %q", k.block, tg.key, got, want)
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

// A command-loaded brushable block tells its watchers the brushed face and the
// hidden item.
// vanilla: BrushableBlockEntity.getUpdateTag
func TestSetblockBrushableUpdateCarriesHitDirection(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	srv, c := servertest.Dial(t, cfg, servertest.OpsListing(t, "Testificate"))
	c.Login("Testificate")
	c.Configure()
	c.SpawnedAt()
	c.SkipJoin()
	servertest.HoldTicks(t, srv)
	c.ChatCommand(`setblock 2 64 3 minecraft:suspicious_sand[dusted=3]{item:{id:"minecraft:diamond",count:1},hit_direction:2}`)
	r := protocol.NewReader(c.ExpectWithinTicks(srv, 1, protocol.IDPlayBlockEntityData))
	if x, y, z := r.ReadPosition(); x != 2 || y != 64 || z != 3 {
		t.Errorf("update position = (%d, %d, %d), want (2, 64, 3)", x, y, z)
	}
	r.ReadVarInt()
	tag, _, err := nbt.DecodeNetwork(r.Rest())
	if err != nil {
		t.Fatalf("update tag: %v", err)
	}
	data, _ := tag.(nbt.Compound)
	if got, ok := nbt.Get[nbt.Int](data, "hit_direction"); !ok || got != 2 {
		t.Errorf("hit_direction = %v, want 2: %v", data["hit_direction"], data)
	}
	item, _ := nbt.Get[nbt.Compound](data, "item")
	if id, _ := nbt.Get[nbt.String](item, "id"); id != "minecraft:diamond" {
		t.Errorf("item id = %q, want minecraft:diamond: %v", id, data)
	}
}
