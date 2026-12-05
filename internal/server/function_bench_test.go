package server

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golem-mc/golem/plugin"
)

func BenchmarkFunctionLines(b *testing.B) {
	lines := map[string]string{
		"score":                         "scoreboard players add #c x 1",
		"execute_if_score":              "execute if score #c x matches 1.. run scoreboard players add #c x 1",
		"execute_as_facing_nearest":     "execute as @e[type=marker,tag=t] at @s facing entity @e[type=marker,tag=t,limit=1,sort=nearest] feet run tp @s ~ ~ ~ ~ ~",
		"execute_as_tp":                 "execute as @e[type=marker,tag=t] at @s run tp @s ~ ~ ~",
		"execute_as_tellraw_score":      `execute as @e[type=marker,tag=t] run tellraw @a {"score":{"name":"@s","objective":"x"}}`,
		"execute_as_score":              "execute as @e[type=marker,tag=t] at @s run scoreboard players add @s x 1",
		"execute_if_block_tag":          "execute as @e[type=marker,tag=t] at @s if block ~ ~-1 ~ #minecraft:dirt run scoreboard players add @s x 1",
		"execute_as_positioned_local":   "execute as @e[type=marker,tag=t] at @s positioned ^ ^ ^0.25 if block ~ ~ ~ air run scoreboard players add @s x 1",
		"execute_as_particle":           "execute as @e[type=marker,tag=t] at @s run particle minecraft:dust{color:[1.0,0.0,0.0],scale:1.0} ~ ~1 ~ 0 0 0 0 1",
		"execute_as_store_data":         "execute as @e[type=marker,tag=t] store result score @s x run data get entity @s Pos[0]",
		"execute_as_store_marker_data":  "execute as @e[type=marker,tag=t] store result entity @s data.v int 1 run scoreboard players get #c x",
		"execute_as_get_marker_data":    "execute as @e[type=marker,tag=t] store result score @s x run data get entity @s data.x",
		"execute_as_modify_from_marker": "execute as @e[type=marker,tag=t] run data modify storage zz:s v set from entity @s data.x",
		"execute_as_nbt_marker_data":    "execute as @e[type=marker,tag=t,nbt={data:{x:1}}] run scoreboard players add @s x 1",
		"execute_as_store_rotation":     "execute as @e[type=marker,tag=t] store result score @s x run data get entity @s Rotation[0]",
		"execute_as_if_entity_near":     "execute as @e[type=marker,tag=t] at @s if entity @e[type=marker,tag=t,distance=..2] run scoreboard players add @s x 1",
		"execute_as_players_pos":        "execute as @a store result score @s x run data get entity @s Pos[1]",
		"execute_as_merge_display":      "execute as @e[type=item_display,tag=t] run data merge entity @s {transformation:{translation:[0f,1f,0f],left_rotation:[0f,0f,0f,1f],scale:[1f,1f,1f],right_rotation:[0f,0f,0f,1f]},start_interpolation:0,interpolation_duration:2}",
		"macro_call":                    `execute as @e[type=marker,tag=t] run function zz:m {x:1,o:"x"}`,
		"execute_as_setblock_toggle":    "execute as @e[type=marker,tag=t] at @s run setblock ~ ~3 ~ stone\nexecute as @e[type=marker,tag=t] at @s run setblock ~ ~3 ~ air",
		"execute_as_if_items":           "execute as @e[type=armor_stand,tag=t] if items entity @s armor.head minecraft:diamond_helmet run scoreboard players add @s x 1",
		"execute_as_players_if_items":   "execute as @a if items entity @s container.* minecraft:stone run scoreboard players add @s x 1",
		"execute_if_items_block":        "execute if items block 0 -50 0 container.* minecraft:diamond run scoreboard players add #c x 1",
		"tellraw_players":               `tellraw @a {"text":"hi"}`,
		"xp_add_players":                "xp add @a 1 points",
		"item_replace_players":          "item replace entity @a weapon.mainhand with stone",
		"summon_kill":                   "summon marker ~ ~ ~ {Tags:[\"z\"]}\nkill @e[type=marker,tag=z]",
	}
	for _, name := range []string{"score", "execute_if_score", "execute_as_tp", "execute_as_facing_nearest", "execute_as_score", "execute_as_if_entity_near", "execute_as_tellraw_score", "execute_as_positioned_local", "execute_as_particle", "execute_as_store_data", "execute_as_store_marker_data", "execute_as_store_rotation", "execute_as_get_marker_data", "execute_as_modify_from_marker", "execute_as_nbt_marker_data", "execute_as_players_pos", "execute_as_merge_display", "execute_if_block_tag", "execute_as_if_items", "execute_as_players_if_items", "execute_if_items_block", "execute_as_setblock_toggle", "summon_kill", "macro_call", "xp_add_players", "item_replace_players", "tellraw_players"} {
		b.Run(name, func(b *testing.B) {
			s, w := newTrackerBenchServer(b)
			s.mu.Lock()
			clear(s.clients)
			s.mu.Unlock()
			if name == "execute_as_players_pos" || name == "item_replace_players" {
				addBlockBenchPlayers(b, s, w, 20, -2, 2)
			}
			logger := slog.Default()
			slog.SetDefault(slog.New(slog.DiscardHandler))
			b.Cleanup(func() { slog.SetDefault(logger) })
			dir := filepath.Join(s.levelDir, "datapacks", "p")
			fnDir := filepath.Join(dir, "data", "zz", "function")
			if err := os.MkdirAll(fnDir, 0o755); err != nil {
				b.Fatal(err)
			}
			meta := `{"pack":{"pack_format":101,"description":"bench"}}`
			if err := os.WriteFile(filepath.Join(dir, "pack.mcmeta"), []byte(meta), 0o644); err != nil {
				b.Fatal(err)
			}
			body := strings.Repeat(lines[name]+"\n", 1000)
			if name == "execute_as_setblock_toggle" {
				body = strings.Repeat(lines[name]+"\n", 500)
				s.backstopMu.Lock()
				s.tickRunning = true
				s.backstopMu.Unlock()
				b.Cleanup(func() {
					s.backstopMu.Lock()
					s.tickRunning = false
					s.backstopMu.Unlock()
				})
			}
			if err := os.WriteFile(filepath.Join(fnDir, "t.mcfunction"), []byte(body), 0o644); err != nil {
				b.Fatal(err)
			}
			if name == "macro_call" {
				macro := "$scoreboard players add @s $(o) $(x)\n"
				if err := os.WriteFile(filepath.Join(fnDir, "m.mcfunction"), []byte(macro), 0o644); err != nil {
					b.Fatal(err)
				}
			}
			for _, c := range []string{"scoreboard objectives add x dummy", "scoreboard players set #c x 1", "reload"} {
				s.RunRconLine(c)
			}
			if name == "execute_as_if_items" {
				for i := range 20 {
					s.RunRconLine(fmt.Sprintf("summon armor_stand %d -60 0 {Tags:[\"t\"]}", i))
				}
				s.RunRconLine("item replace entity @e[type=armor_stand] armor.head with diamond_helmet")
			} else if strings.HasPrefix(name, "execute_as") || name == "execute_if_block_tag" || name == "macro_call" {
				for i := range 20 {
					x, z := i, 0
					if name == "execute_as_if_entity_near" {
						x, z = i%5, i/5
					}
					s.RunRconLine(fmt.Sprintf("summon marker %d -60 %d {Tags:[\"t\"],data:{x:1,o:\"x\",l:[1,2,3]}}", x, z))
				}
			}
			if name == "execute_as_players_if_items" {
				addBlockBenchPlayers(b, s, w, 20, -2, 2)
			}
			if name == "xp_add_players" {
				addBlockBenchPlayers(b, s, w, 20, 0, 0)
			}
			if name == "execute_if_items_block" {
				s.RunRconLine("setblock 0 -50 0 chest")
				s.RunRconLine("item replace block 0 -50 0 container.* with diamond 3")
			}
			if name == "execute_as_merge_display" {
				for range 20 {
					s.RunRconLine(`summon item_display ~ ~ ~ {Tags:["t"],item:{id:"minecraft:diamond",count:1}}`)
				}
			}
			if name == "tellraw_players" {
				addBlockBenchPlayers(b, s, w, 20, -2, 2)
			}
			b.ReportAllocs()
			b.ResetTimer()
			start := time.Now()
			for range b.N {
				s.RunRconLine("function zz:t")
				s.relightWG.Wait()
			}
			b.ReportMetric(float64(time.Since(start).Nanoseconds())/float64(b.N)/1000, "ns/line")
		})
	}
}

func BenchmarkFunctionStorageLines(b *testing.B) {
	lines := map[string]string{
		"if_data":          "execute if data storage zz:s v run scoreboard players add #c x 1",
		"store":            "execute store result storage zz:s v int 1 run scoreboard players get #c x",
		"modify_set":       "data modify storage zz:s w set value 1",
		"get":              "data get storage zz:s v",
		"function_with":    "function zz:m with storage zz:s args",
		"store_storage_as": "execute as @e[type=marker,tag=t] store result storage zz:s v int 1 run scoreboard players get @s x",
		"append_remove": "data modify storage zz:s big append value {a:1}\n" +
			"data remove storage zz:s big[-1]",
		"store_index": "execute store result storage zz:s big[0].score int 1 run scoreboard players get #c x\n" +
			"execute store result storage zz:s big[0].score int 2 run scoreboard players get #c x",
	}
	for _, name := range []string{"if_data", "store", "modify_set", "get", "function_with", "store_storage_as", "append_remove", "store_index"} {
		for _, n := range []int{0, 100, 1000} {
			b.Run(fmt.Sprintf("%s/N=%d", name, n), func(b *testing.B) {
				s, _ := newTrackerBenchServer(b)
				s.mu.Lock()
				clear(s.clients)
				s.mu.Unlock()
				logger := slog.Default()
				slog.SetDefault(slog.New(slog.DiscardHandler))
				b.Cleanup(func() { slog.SetDefault(logger) })
				dir := filepath.Join(s.levelDir, "datapacks", "p")
				fnDir := filepath.Join(dir, "data", "zz", "function")
				if err := os.MkdirAll(fnDir, 0o755); err != nil {
					b.Fatal(err)
				}
				meta := `{"pack":{"pack_format":101,"description":"bench"}}`
				if err := os.WriteFile(filepath.Join(dir, "pack.mcmeta"), []byte(meta), 0o644); err != nil {
					b.Fatal(err)
				}
				line := lines[name] + "\n"
				body := strings.Repeat(line, 1000/strings.Count(line, "\n"))
				if err := os.WriteFile(filepath.Join(fnDir, "t.mcfunction"), []byte(body), 0o644); err != nil {
					b.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(fnDir, "m.mcfunction"), []byte("$return $(v)\n"), 0o644); err != nil {
					b.Fatal(err)
				}
				for _, c := range []string{"scoreboard objectives add x dummy", "scoreboard players set #c x 1", "reload", `data merge storage zz:s {v:1,args:{v:1}}`} {
					s.RunRconLine(c)
				}
				if name == "store_storage_as" {
					for i := range 20 {
						s.RunRconLine(fmt.Sprintf("summon marker %d -60 0 {Tags:[\"t\"]}", i))
					}
					s.RunRconLine("scoreboard players set @e[type=marker,tag=t] x 1")
				}
				for i := range n {
					s.RunRconLine(fmt.Sprintf(`data modify storage zz:s big append value {id:"entry_%d",score:%d,pos:[1.0d,2.0d,3.0d],tags:["a","b","c"]}`, i, i))
				}
				b.ReportAllocs()
				b.ResetTimer()
				start := time.Now()
				for range b.N {
					s.RunRconLine("function zz:t")
				}
				b.ReportMetric(float64(time.Since(start).Nanoseconds())/float64(b.N)/1000, "ns/line")
			})
		}
	}
}

func BenchmarkFunctionBlockLines(b *testing.B) {
	b.Run("get_items_count", func(b *testing.B) {
		s, _ := newTrackerBenchServer(b)
		s.mu.Lock()
		clear(s.clients)
		s.mu.Unlock()
		logger := slog.Default()
		slog.SetDefault(slog.New(slog.DiscardHandler))
		b.Cleanup(func() { slog.SetDefault(logger) })

		dir := filepath.Join(s.levelDir, "datapacks", "p")
		fnDir := filepath.Join(dir, "data", "zz", "function")
		if err := os.MkdirAll(fnDir, 0o755); err != nil {
			b.Fatal(err)
		}
		meta := `{"pack":{"pack_format":101,"description":"bench"}}`
		if err := os.WriteFile(filepath.Join(dir, "pack.mcmeta"), []byte(meta), 0o644); err != nil {
			b.Fatal(err)
		}
		const lines = 1000
		body := strings.Repeat("execute store result score #c x run data get block 3 -60 3 Items[0].count\n", lines)
		if err := os.WriteFile(filepath.Join(fnDir, "t.mcfunction"), []byte(body), 0o644); err != nil {
			b.Fatal(err)
		}
		s.RunRconLine("scoreboard objectives add x dummy")
		s.RunRconLine("reload")
		s.RunRconLine("setblock 3 -60 3 minecraft:chest")
		for i := range 27 {
			s.RunRconLine(fmt.Sprintf("item replace block 3 -60 3 container.%d with minecraft:stone 64", i))
		}
		s.relightWG.Wait()
		s.RunRconLine("function zz:t")
		if score, ok := s.scoreboard.Score("#c", "x"); !ok || score.Value != 64 {
			b.Fatalf("stored item count = %d (present: %t), want 64", score.Value, ok)
		}

		b.ReportAllocs()
		for b.Loop() {
			s.RunRconLine("function zz:t")
		}
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/lines, "ns/line")
	})
}

func BenchmarkEntityQueryLines(b *testing.B) {
	lines := []struct{ name, line string }{
		{"missing_type", "execute if entity @e[type=zombie]"},
		{"tagged_tp", "tp @e[type=armor_stand,tag=one,limit=1] 0 -60 0"},
		{"tagged_data", "data merge entity @e[type=armor_stand,tag=one,limit=1] {CustomNameVisible:0b}"},
		{"uuid", "execute as 00000001-0000-0002-0000-000300000004 run scoreboard players add #c x 1"},
		{"summon", "execute summon marker run kill @s"},
		{"other_kind", "execute if entity @e[type=marker,tag=b]"},
		{"nearest", "execute as @e[type=marker,limit=1,sort=nearest] run scoreboard players add #c x 1"},
	}
	for _, line := range lines {
		for _, n := range []int{1, 2000} {
			b.Run(fmt.Sprintf("%s/N=%d", line.name, n), func(b *testing.B) {
				s, _ := newTrackerBenchServer(b)
				s.mu.Lock()
				clear(s.clients)
				s.mu.Unlock()
				logger := slog.Default()
				slog.SetDefault(slog.New(slog.DiscardHandler))
				b.Cleanup(func() { slog.SetDefault(logger) })
				fnDir := filepath.Join(s.levelDir, "datapacks", "p", "data", "zz", "function")
				if err := os.MkdirAll(fnDir, 0o755); err != nil {
					b.Fatal(err)
				}
				meta := `{"pack":{"pack_format":101,"description":"bench"}}`
				if err := os.WriteFile(filepath.Join(fnDir, "..", "..", "..", "pack.mcmeta"), []byte(meta), 0o644); err != nil {
					b.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(fnDir, "t.mcfunction"), []byte(strings.Repeat(line.line+"\n", 1000)), 0o644); err != nil {
					b.Fatal(err)
				}
				for _, cmd := range []string{"scoreboard objectives add x dummy", "reload"} {
					s.RunRconLine(cmd)
				}
				for range n {
					if line.name == "other_kind" {
						s.RunRconLine(`summon item 0 -60 0 {Item:{id:"stone",count:1},PickupDelay:32767s,Age:-32768s}`)
						continue
					}
					s.RunRconLine("summon marker 0 -60 0")
				}
				if line.name == "other_kind" {
					s.RunRconLine(`summon marker 0 -60 0 {Tags:["b"]}`)
				}
				if line.name == "tagged_tp" || line.name == "tagged_data" {
					s.RunRconLine(`summon armor_stand 0 -60 0 {Tags:["one"],CustomNameVisible:1b}`)
				}
				if line.name == "uuid" {
					s.RunRconLine("summon husk 0 -60 0 {UUID:[I;1,2,3,4],NoAI:1b}")
				}
				b.ReportAllocs()
				b.ResetTimer()
				start := time.Now()
				for range b.N {
					s.RunRconLine("function zz:t")
				}
				b.ReportMetric(float64(time.Since(start).Nanoseconds())/float64(b.N)/1000, "ns/line")
			})
		}
	}
}

func BenchmarkFunctionLinesWithPlugin(b *testing.B) {
	s, _ := newTrackerBenchServer(b)
	s.mu.Lock()
	clear(s.clients)
	s.mu.Unlock()
	logger := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	b.Cleanup(func() { slog.SetDefault(logger) })
	dir := filepath.Join(s.levelDir, "datapacks", "p")
	fnDir := filepath.Join(dir, "data", "zz", "function")
	if err := os.MkdirAll(fnDir, 0o755); err != nil {
		b.Fatal(err)
	}
	meta := `{"pack":{"pack_format":101,"description":"bench"}}`
	if err := os.WriteFile(filepath.Join(dir, "pack.mcmeta"), []byte(meta), 0o644); err != nil {
		b.Fatal(err)
	}
	body := strings.Repeat("scoreboard players add #c x 1\n", 1000)
	if err := os.WriteFile(filepath.Join(fnDir, "t.mcfunction"), []byte(body), 0o644); err != nil {
		b.Fatal(err)
	}
	for _, c := range []string{"scoreboard objectives add x dummy", "scoreboard players set #c x 1", "reload"} {
		s.RunRconLine(c)
	}
	fixture := &registeredCommandBenchPlugin{}
	s.loadPlugins([]plugin.Registration{{Name: "bench", Plugin: fixture}})
	s.enablePlugins()
	if !fixture.registered {
		b.Fatal("benchmark command was not registered")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.runLine(s.consoleSource(), "function zz:t")
	}
}

func BenchmarkExecutePredicate(b *testing.B) {
	s, _ := newTrackerBenchServer(b)
	s.mu.Lock()
	clear(s.clients)
	s.mu.Unlock()
	logger := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	b.Cleanup(func() { slog.SetDefault(logger) })
	for i := range 20 {
		s.RunRconLine(fmt.Sprintf("summon marker %d -60 0 {Tags:[\"t\"]}", i))
	}
	const line = `execute as @e[type=marker,tag=t] if predicate {type:"minecraft:random_chance",chance:0.5}`
	for _, t := range s.RunRconLine(line) {
		if t.Color == "red" {
			b.Fatalf("command failed: %+v", t)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.RunRconLine(line)
	}
}
