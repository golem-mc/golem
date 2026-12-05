package commands

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestPackConditionsReadWeatherTimeAndScores(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackLoot(nil, nil, nil) })
	cfg := packWorld(t)
	data := filepath.Join(cfg.LevelName, "datapacks", "a", "data", "pk")
	gated := func(raining bool, item string) string {
		flag := "false"
		if raining {
			flag = "true"
		}
		return `{"rolls":1,"condition":{"type":"minecraft:weather_check","raining":` + flag +
			`},"entries":[{"type":"minecraft:item","name":"` + item + `"}]}`
	}
	writeFile(t, filepath.Join(data, "loot_table", "rainy.json"),
		`{"pools":[`+gated(true, "minecraft:diamond")+`,`+gated(false, "minecraft:stick")+`]}`)
	srv, c := joinPacks(t, cfg)
	servertest.HoldTicks(t, srv)

	says := func(command string, want bool) {
		t.Helper()
		c.ChatCommand(command)
		if want {
			if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest("Testificate", "hi")) {
				t.Errorf("%q said % X, want the tail's say", command, got)
			}
			return
		}
		if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.execute.conditional.fail")) {
			t.Errorf("%q answered % X, want the conditional failure", command, got)
		}
	}
	const raining = `execute if predicate {type:"minecraft:weather_check",raining:true}`

	says(raining, false)
	says(`execute if predicate {type:"minecraft:damage_source_properties"}`, false)
	says(`execute if predicate {type:"minecraft:damage_source_properties",predicate:{}}`, false)
	says(`execute if predicate {type:"minecraft:weather_check"} run say hi`, true)
	expectGave(t, c, "loot give @s loot pk:rainy", "minecraft:stick", 1)
	c.ChatCommand("weather rain 100000")
	servertest.FeedbackComponent(t, c)
	servertest.DrainWeather(c, srv, 25)
	if !srv.IsRaining() {
		t.Fatal("not raining 25 ticks after /weather rain")
	}
	says(raining+" run say hi", true)
	says(`execute if predicate {type:"minecraft:weather_check",raining:true,thundering:true}`, false)
	expectGave(t, c, "loot give @s loot pk:rainy", "minecraft:diamond", 1)

	const daytime = `execute if predicate {type:"minecraft:time_check",clock:"minecraft:overworld",period:24000,value:{min:0,max:12000}}`
	c.ChatCommand("time set 30000")
	servertest.FeedbackComponent(t, c)
	says(daytime+" run say hi", true)
	c.ChatCommand("time set 18000")
	servertest.FeedbackComponent(t, c)
	says(daytime, false)

	c.ChatCommand("scoreboard objectives add pts dummy")
	servertest.FeedbackComponent(t, c)
	const scored = `execute if predicate {type:"minecraft:entity_scores",entity:"this",scores:{pts:{min:3,max:7}}}`
	says(scored, false) // no score yet
	c.ChatCommand("scoreboard players set @s pts 5")
	servertest.FeedbackComponent(t, c)
	says(scored+" run say hi", true)
	says(`execute if predicate {type:"minecraft:entity_scores",entity:"this",scores:{pts:5}} run say hi`, true)
	says(`execute if predicate {type:"minecraft:entity_scores",entity:"this",scores:{pts:5,nope:{}}}`, false)
	c.ChatCommand("scoreboard players set @s pts 9")
	servertest.FeedbackComponent(t, c)
	says(scored, false)

	says(`execute if predicate {type:"minecraft:int_value_check",value:4,test:{min:1,max:{type:"minecraft:uniform",min:4,max:6}}} run say hi`, true)
	says(`execute if predicate {type:"minecraft:float_value_check",value:0.5,test:0.25}`, false)
	says(`execute if predicate {type:"minecraft:enchantment_active_check",active:true}`, false)
	says(`execute if predicate {type:"minecraft:random_chance_with_enchanted_bonus",enchantment:"looting",unenchanted_chance:1,enchanted_chance:0} run say hi`, true)
}

func TestOverworldCavesStemHasNoWeather(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackRegistries(nil) })
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	dir := filepath.Join(cfg.LevelName, "datapacks", "caves")
	writeFile(t, filepath.Join(dir, "pack.mcmeta"), `{"pack":{"description":"caves"}}`)
	writeFile(t, filepath.Join(dir, "data/pk/dimension/caves.json"), `{"type":"minecraft:overworld_caves",
		"generator":{"type":"minecraft:flat","settings":{"biome":"minecraft:plains",
		"layers":[{"block":"minecraft:stone","height":1}]}}}`)

	srv, c := servertest.Join(t, cfg, "Tester", servertest.OpsListing(t, "Tester"))
	servertest.HoldTicks(t, srv)

	c.ChatCommand("weather rain 100000")
	servertest.FeedbackComponent(t, c)
	servertest.DrainWeather(c, srv, 25)
	if !srv.IsRaining() {
		t.Fatal("overworld is not raining 25 ticks after /weather rain")
	}

	says := func(command string, want bool) {
		t.Helper()
		c.ChatCommand(command)
		if want {
			if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest("Tester", "hi")) {
				t.Errorf("%q said % X, want say hi", command, got)
			}
			return
		}
		if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.execute.conditional.fail")) {
			t.Errorf("%q answered % X, want conditional failure", command, got)
		}
	}

	says(`execute in minecraft:overworld if predicate {type:"minecraft:weather_check",raining:true} run say hi`, true)
	says(`execute in pk:caves if predicate {type:"minecraft:weather_check",raining:true}`, false)
	says(`execute in pk:caves if predicate {type:"minecraft:weather_check",raining:false} run say hi`, true)

	c.ChatCommand("execute in pk:caves run tp @s 0 1 0")
	sawRain := false
	if !c.ReadTicks(srv, 200, func(id int32, data []byte) bool {
		if id == protocol.IDPlayGameEvent {
			r := protocol.NewReader(data)
			if ev := r.ReadU8(); ev == protocol.GameEventBeginRaining || ev == protocol.GameEventRainLevel {
				sawRain = true
			}
			return false
		}
		if id != protocol.IDPlaySystemChat {
			return false
		}
		got, ok := protocol.ReadText(protocol.NewReader(data))
		return ok && got.Translate == "commands.teleport.success.location.single"
	}) {
		t.Fatal("no teleport feedback arrived")
	}
	if sawRain {
		t.Error("entering pk:caves sent rain game event while overworld is raining")
	}
}

func TestEnvironmentAttributeCheckDecodesEachValueType(t *testing.T) {
	cfg := packWorld(t)
	cfg.LevelType = "minecraft:flat"
	srv, c := joinPacks(t, cfg)
	servertest.HoldTicks(t, srv)
	for _, tc := range []struct {
		time             string
		attribute, value string
		want             bool
	}{
		{"1000", "minecraft:visual/sky_color", `"#78a7ff"`, true},
		{"1000", "minecraft:visual/sky_color", "7907327", true},
		{"1000", "minecraft:visual/cloud_color", `"#ccffffff"`, true},
		{"1000", "minecraft:gameplay/water_evaporates", "false", true},
		{"1000", "minecraft:gameplay/water_evaporates", "true", false},
		{"1000", "minecraft:gameplay/can_start_raid", "true", true},
		{"1000", "minecraft:gameplay/eyeblossom_open", `"false"`, true},
		{"18000", "minecraft:visual/sky_color", `"#78a7ff"`, false},
		{"18000", "minecraft:visual/sky_color", `"#000000"`, true},
		{"18000", "minecraft:gameplay/eyeblossom_open", "true", true},
	} {
		c.ChatCommand("time set " + tc.time)
		servertest.FeedbackComponent(t, c)
		command := `execute if predicate {type:"minecraft:environment_attribute_check",attribute:"` + tc.attribute + `",value:` + tc.value + `}`
		if tc.want {
			c.ChatCommand(command + " run say hi")
			if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest("Testificate", "hi")) {
				t.Errorf("time %s, %s = %s: said % X, want the tail's say", tc.time, tc.attribute, tc.value, got)
			}
			continue
		}
		c.ChatCommand(command)
		if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.execute.conditional.fail")) {
			t.Errorf("time %s, %s = %s: answered % X, want the conditional failure", tc.time, tc.attribute, tc.value, got)
		}
	}
}
