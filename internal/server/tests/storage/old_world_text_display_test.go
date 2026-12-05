package storage

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

func TestAnEntityFromAnOldWorldLoadsUpgraded(t *testing.T) {
	pos := nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{nbt.Double(8.5), nbt.Double(30), nbt.Double(8.5)}}
	tests := []struct {
		name        string
		dataVersion int32
		entity      nbt.Compound
		query       string
		wantErr     string
		ok          func(got string) bool
	}{
		{"text display", 4189, nbt.Compound{
			"id":   nbt.String("minecraft:text_display"),
			"Pos":  pos,
			"text": nbt.String(`{"text":"Hi","color":"blue","clickEvent":{"action":"open_url","value":"https://x.y"}}`),
			"UUID": nbt.IntArray{1, 2, 3, 5},
		}, "data get entity @e[type=text_display,limit=1] text", "text = %s, want a component with click_event",
			func(got string) bool {
				return strings.Contains(got, "click_event") && strings.Contains(got, "https://x.y") && !strings.Contains(got, `clickEvent`)
			}},
		{"falling anvil", 3955, nbt.Compound{
			"id":  nbt.String("minecraft:falling_block"),
			"Pos": pos,
			"BlockState": nbt.Compound{
				"Name":       nbt.String("minecraft:anvil"),
				"Properties": nbt.Compound{"facing": nbt.String("east")},
			},
			"Time": nbt.Int(1), "NoGravity": nbt.Byte(1), "UUID": nbt.IntArray{1, 2, 3, 4},
		}, "data get entity @e[type=falling_block,limit=1] BlockState", "BlockState = %s, want an east-facing anvil",
			func(got string) bool {
				return strings.Contains(got, "minecraft:anvil") && strings.Contains(got, "east")
			}},
		{"unqualified armor stand", world.CurrentDataVersion, nbt.Compound{
			"id": nbt.String("armor_stand"), "Pos": pos, "UUID": nbt.IntArray{1, 2, 3, 6},
		}, "data get entity @e[type=armor_stand,limit=1] UUID", "got %.200s, want the saved UUID",
			func(got string) bool { return strings.Contains(got, "00000001-0000-0002-0000-000300000006") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.BlockTestConfig()
			level := t.TempDir()
			cfg.LevelName = level
			overworld := filepath.Join(level, "dimensions", "minecraft", "overworld")
			writeRegion0(t, filepath.Join(overworld, "region", "r.0.0.mca"), oldSignChunk(t))
			entities, err := nbt.Encode("", nbt.Compound{
				"DataVersion": nbt.Int(tt.dataVersion),
				"Position":    nbt.IntArray{0, 0},
				"Entities":    nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{tt.entity}},
			})
			if err != nil {
				t.Fatal(err)
			}
			writeRegion0(t, filepath.Join(overworld, "entities", "r.0.0.mca"), entities)

			srv, _ := servertest.Join(t, cfg, "Watcher")
			release := srv.HoldChunk(0, 0)
			defer release()
			var got string
			servertest.UntilTicks(t, srv, 20, "the entity loads", func() bool {
				got = fmt.Sprint(srv.RunLine(tt.query))
				return !strings.Contains(got, "argument.entity.notfound")
			})
			if !tt.ok(got) {
				t.Errorf(tt.wantErr, got)
			}
		})
	}
}
