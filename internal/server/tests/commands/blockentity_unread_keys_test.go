package commands

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: BlockEntity.loadWithComponents, BlockEntity.saveWithFullMetadata
func TestDataMergeBlockDropsUnreadKeys(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Alice")
	servertest.HoldTicks(t, srv)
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
	tags := []struct{ key, tag string }{
		{"CustomName", `{CustomName:"zz"}`},
		{"lock", `{lock:{items:"minecraft:stick"}}`},
		{"LootTable", `{LootTable:"minecraft:chests/simple_dungeon",LootTableSeed:5L}`},
		{"Items", `{Items:[{Slot:0b,id:"minecraft:stone",count:3}]}`},
	}
	for i, k := range kinds {
		for j, tg := range tags {
			t.Run(k.block+"/"+tg.key, func(t *testing.T) {
				x := 2 + 2*(i*len(tags)+j)
				srv.RunRconLine(fmt.Sprintf("setblock %d 64 4 minecraft:%s", x, k.block))
				srv.RunRconLine(fmt.Sprintf("data merge block %d 64 4 %s", x, tg.tag))
				out := srv.RunRconLine(fmt.Sprintf("data get block %d 64 4 %s", x, tg.key))
				if len(out) != 1 {
					t.Fatalf("data get: %+v", out)
				}
				has := out[0].Translate == "commands.data.block.query"
				text := out[0].Translate
				if has != k.keeps[tg.key] {
					t.Fatalf("%s after %s: key present=%v, want %v: %s", k.block, tg.key, has, k.keeps[tg.key], text)
				}
			})
		}
	}
}
