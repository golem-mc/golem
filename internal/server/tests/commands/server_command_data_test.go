package commands

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

func dataWorld(t *testing.T, name string) *servertest.Client {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	_, c := servertest.Join(t, cfg, name, servertest.OpsListing(t, name))
	return c
}

func TestCommandDataStorageMergeGetAndModify(t *testing.T) {
	t.Parallel()
	c := dataWorld(t, "Testificate")

	c.ChatCommand("data merge storage test:a {x:1}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:a")

	c.ChatCommand("data get storage test:a x")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:a", "1")

	c.ChatCommand("data get storage test:a")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:a", "{x: 1}")

	five := int64(5)
	c.ChatCommand("data get storage test:a x 5")
	c.ExpectCommandFeedbackText("commands.data.storage.get",
		protocol.Text{Text: "x"}, protocol.Text{Text: "test:a"},
		protocol.Text{Text: "5.00"}, protocol.Text{Number: &five})

	c.ChatCommand("data modify storage test:a y set value 5")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:a")
	c.ChatCommand("data get storage test:a y")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:a", "5")
	c.ChatCommand("data modify storage test:a y set from storage test:a x")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:a")
	c.ChatCommand("data get storage test:a y")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:a", "1")

	c.ChatCommand("data remove storage test:a y")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:a")
	c.ChatCommand("data remove storage test:a y")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.data.merge.failed"))
	c.ChatCommand("data get storage test:a y")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("arguments.nbtpath.nothing_found", "y"))

	c.ChatCommand("data merge storage test:a {z:\"hi\"}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:a")
	c.ChatCommand("data get storage test:a z 2")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.data.get.invalid", "z"))

	c.ChatCommand("data get storage gone:g")
	c.ExpectCommandFeedback("commands.data.storage.query", "gone:g", "{}")
	c.ChatCommand("data get storage gone:g p")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("arguments.nbtpath.nothing_found", "p"))

	c.ChatCommand("data modify storage test:c list append value 3")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:c")
	c.ChatCommand("data get storage test:c list")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:c", "[3]")
	c.ChatCommand("data modify storage test:c list insert 0 value 2")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:c")
	c.ChatCommand("data get storage test:c list")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:c", "[2, 3]")
	c.ChatCommand("data modify storage test:c list insert 2 value 4")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:c")
	c.ChatCommand("data get storage test:c list[]")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.data.get.multiple"))

	c.ChatCommand("data modify storage test:c \"two words\" set value 5")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:c")
	c.ChatCommand("data get storage test:c \"two words\"")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:c", "5")

	c.Disconnect()
}

func TestCommandDataStoragePersistsOverARestart(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	c.ChatCommand("data merge storage test:a {x:1}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:a")

	c.ChatCommand("data merge storage test:m {o:{a:{x:1}}}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:m")
	c.ChatCommand("data modify storage test:m o merge value {a:{y:2}}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:m")
	c.ChatCommand("data merge storage test:arr {arr:[I;1,2]}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:arr")
	c.ChatCommand("data modify storage test:arr arr[0] set value 9")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:arr")
	c.Disconnect()
	srv.Shutdown()

	root := servertest.ReadPlayerFile(t, commandStorageFile(cfg.LevelName, "test"))
	data, ok := root["data"].(nbt.Compound)
	if !ok {
		t.Fatalf("command storage file holds no data compound: %v", root)
	}
	contents, ok := data["contents"].(nbt.Compound)
	if !ok {
		t.Fatalf("command storage data holds no contents compound: %v", data)
	}
	if got, ok := nbt.Get[nbt.Compound](contents, "a"); !ok || got["x"] != nbt.Int(1) {
		t.Errorf("contents[a] = %#v, want {x: 1}", contents["a"])
	}
	if stored, ok := nbt.Get[nbt.Compound](contents, "arr"); ok {
		if arr, ok := nbt.Get[nbt.IntArray](stored, "arr"); !ok || len(arr) != 2 || arr[0] != 9 || arr[1] != 2 {
			t.Errorf("contents[arr][arr] = %#v, want the edited int array", stored["arr"])
		}
	} else {
		t.Errorf("contents[arr] = %#v, want the storage compound", contents["arr"])
	}
	if _, ok := root["DataVersion"]; !ok {
		t.Error("command storage file has no DataVersion, want the saved-data form")
	}

	restarted := *cfg
	srv2, reconnect := servertest.Start(t, &restarted, servertest.OpsListing(t, "Testificate"))
	c = reconnect()
	c.Join("Testificate")
	c.ChatCommand("data get storage test:a x")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:a", "1")
	c.ChatCommand("data get storage test:m o.a")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:m", "{x: 1, y: 2}")
	c.ChatCommand("data get storage test:arr arr[0]")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:arr", "9")
	c.Disconnect()
	_ = srv2
}

func TestCommandDataStorageMixedListAppendsPersistOverARestart(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()
	ops := servertest.OpsListing(t, "Testificate")
	srv, c := servertest.Join(t, cfg, "Testificate", ops)

	c.ChatCommand("data modify storage test:mixed values set value [1b]")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:mixed")
	for _, value := range []string{"2s", "3L", "4.9d"} {
		c.ChatCommand("data modify storage test:mixed values append value " + value)
		c.ExpectCommandFeedback("commands.data.storage.modified", "test:mixed")
	}

	const want = "[1b, 2s, 3L, 4.9d]"
	c.ChatCommand("data get storage test:mixed values")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:mixed", want)
	c.Disconnect()
	srv.Shutdown()

	restarted := *cfg
	_, reconnect := servertest.Start(t, &restarted, ops)
	c = reconnect().Join("Testificate")
	c.ChatCommand("data get storage test:mixed values")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:mixed", want)
	c.Disconnect()
}

func TestCommandDataGetEntityNamesItsHealth(t *testing.T) {
	t.Parallel()
	c := dataWorld(t, "Testificate")

	c.ChatCommand("summon minecraft:cow 2.5 64 2.5")
	cow := c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.ExpectCommandFeedbackText("commands.summon.success",
		servertest.EntityDisplayComponent("minecraft:cow", "entity.minecraft.cow", cow.Uuid))

	c.ChatCommand("data get entity @e[type=minecraft:cow,limit=1] Health")
	c.ExpectCommandFeedbackText("commands.data.entity.query",
		servertest.EntityDisplayComponent("minecraft:cow", "entity.minecraft.cow", cow.Uuid),
		servertest.NBTArg("10.0f"))

	twenty := int64(20)
	c.ChatCommand("data get entity @e[type=minecraft:cow,limit=1] Health 2")
	c.ExpectCommandFeedbackText("commands.data.entity.get",
		protocol.Text{Text: "Health"},
		servertest.EntityDisplayComponent("minecraft:cow", "entity.minecraft.cow", cow.Uuid),
		protocol.Text{Text: "2.00"},
		protocol.Text{Number: &twenty})

	c.ChatCommand("data get entity @e[type=minecraft:cow,limit=1] nope")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("arguments.nbtpath.nothing_found", "nope"))

	c.Disconnect()
}

func TestCommandDataBlockEntityReadsItsTag(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"
	_, c := servertest.Join(t, cfg, "Setter", servertest.OpsListing(t, "Setter"))

	c.ChatCommand(`setblock 1 63 1 minecraft:chest{Items:[{Slot:0b,id:"minecraft:stone",count:7}]}`)
	c.ExpectCommandFeedback("commands.setblock.success", "1", "63", "1")

	c.ChatCommand("data get block 1 63 1 id")
	c.ExpectCommandFeedback("commands.data.block.query", "1", "63", "1", "\"minecraft:chest\"")
	c.ChatCommand("data get block 1 63 1 Items[0].count")
	c.ExpectCommandFeedback("commands.data.block.query", "1", "63", "1", "7")

	c.ChatCommand("data get block 1 63 1 Items[1].count")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("arguments.nbtpath.nothing_found", "Items[1]"))

	c.ChatCommand("data get block 2 63 2")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.data.block.invalid"))
	c.ChatCommand("data get block 2 63 2 Items[0].count")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.data.block.invalid"))

	c.ChatCommand("setblock 3 63 3 minecraft:chest")
	c.ExpectCommandFeedback("commands.setblock.success", "3", "63", "3")
	c.ChatCommand("data modify block 3 63 3 Items set from block 1 63 1 Items")
	c.ExpectCommandFeedback("commands.data.block.modified", "3", "63", "3")
	c.ChatCommand("data get block 3 63 3 Items[0].count")
	c.ExpectCommandFeedback("commands.data.block.query", "3", "63", "3", "7")

	c.Disconnect()
}

func TestExecuteIfDataStorageConditional(t *testing.T) {
	t.Parallel()
	c := dataWorld(t, "Testificate")

	c.ChatCommand("data merge storage test:a {x:1}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:a")

	one := int64(1)
	c.ChatCommand("execute if data storage test:a x")
	c.ExpectCommandFeedbackText("commands.execute.conditional.pass_count", protocol.Text{Number: &one})
	c.ChatCommand("execute if data storage test:a nope")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.execute.conditional.fail"))
	c.ChatCommand("execute unless data storage test:a x")
	c.ExpectCommandFailure(conditionalFailCountForTest(one))
	c.ChatCommand("execute unless data storage test:a nope")
	c.ExpectCommandFeedback("commands.execute.conditional.pass")

	c.Disconnect()
}

func TestCommandDataArrayOperations(t *testing.T) {
	t.Parallel()
	c := dataWorld(t, "Testificate")

	c.ChatCommand("data merge storage test:arr {arr:[I;1,2]}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:arr")
	c.ChatCommand("data modify storage test:arr arr append value 3")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:arr")
	c.ChatCommand("data get storage test:arr arr")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:arr", "[I; 1, 2, 3]")
	c.ChatCommand("data modify storage test:arr arr prepend value 0")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:arr")
	c.ChatCommand("data get storage test:arr arr")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:arr", "[I; 0, 1, 2, 3]")
	c.ChatCommand("data remove storage test:arr arr[0]")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:arr")
	c.ChatCommand("data get storage test:arr arr")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:arr", "[I; 1, 2, 3]")
	c.ChatCommand("data modify storage test:arr arr[0] set value \"s\"")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.data.merge.failed"))
	c.ChatCommand("data get storage test:arr arr[0]")
	c.ExpectCommandFeedback("commands.data.storage.query", "test:arr", "1")

	c.Disconnect()
}

func TestCommandDataEntityWriteLoadsTheTag(t *testing.T) {
	t.Parallel()
	c := dataWorld(t, "Testificate")

	c.ChatCommand("summon minecraft:cow 2.5 64 2.5")
	cow := c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.ExpectCommandFeedbackText("commands.summon.success",
		servertest.EntityDisplayComponent("minecraft:cow", "entity.minecraft.cow", cow.Uuid))

	c.ChatCommand("data merge entity @e[type=minecraft:cow,limit=1] {NoAI:1b}")
	c.ExpectCommandFeedbackText("commands.data.entity.modified",
		servertest.EntityDisplayComponent("minecraft:cow", "entity.minecraft.cow", cow.Uuid))
	c.ChatCommand("data get entity @e[type=minecraft:cow,limit=1] NoAI")
	c.ExpectCommandFeedbackText("commands.data.entity.query",
		servertest.EntityDisplayComponent("minecraft:cow", "entity.minecraft.cow", cow.Uuid),
		servertest.NBTArg("1b"))

	c.ChatCommand("data merge entity @e[type=minecraft:cow,limit=1] {}")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.data.merge.failed"))
	c.ChatCommand("data merge entity @e[type=minecraft:cow,limit=1] {NoAI:1b}")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.data.merge.failed"))
	c.ChatCommand("data merge entity @p {NoAI:1b}")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.data.entity.invalid"))

	c.Disconnect()
}

func TestCommandDataScaledGetSaturatesAndRounds(t *testing.T) {
	t.Parallel()
	c := dataWorld(t, "Testificate")

	c.ChatCommand("data merge storage test:big {n:1000000000000L}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:big")
	saturated := int64(2147483647)
	c.ChatCommand("data get storage test:big n 1")
	c.ExpectCommandFeedbackText("commands.data.storage.get",
		protocol.Text{Text: "n"}, protocol.Text{Text: "test:big"},
		protocol.Text{Text: "1.00"}, protocol.Text{Number: &saturated})

	c.ChatCommand("data merge storage test:round {v:8}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:round")
	eight := int64(1)
	c.ChatCommand("data get storage test:round v 0.125")
	c.ExpectCommandFeedbackText("commands.data.storage.get",
		protocol.Text{Text: "v"}, protocol.Text{Text: "test:round"},
		protocol.Text{Text: "0.13"}, protocol.Text{Number: &eight})

	c.ChatCommand("data merge storage test:half {n:1}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:half")
	one := int64(1)
	c.ChatCommand("data get storage test:half n 1.005")
	c.ExpectCommandFeedbackText("commands.data.storage.get",
		protocol.Text{Text: "n"}, protocol.Text{Text: "test:half"},
		protocol.Text{Text: "1.01"}, protocol.Text{Number: &one})
	c.ChatCommand("data get storage test:half n 2.675")
	two := int64(2)
	c.ExpectCommandFeedbackText("commands.data.storage.get",
		protocol.Text{Text: "n"}, protocol.Text{Text: "test:half"},
		protocol.Text{Text: "2.68"}, protocol.Text{Number: &two})
	c.ChatCommand("data get storage test:half n 0.015")
	zero := int64(0)
	c.ExpectCommandFeedbackText("commands.data.storage.get",
		protocol.Text{Text: "n"}, protocol.Text{Text: "test:half"},
		protocol.Text{Text: "0.02"}, protocol.Text{Number: &zero})

	c.Disconnect()
}

func commandStorageFile(level, namespace string) string {
	return level + "/data/" + namespace + "/command_storage.dat"
}

func TestCommandDataModifyCompute(t *testing.T) {
	t.Parallel()
	c := dataWorld(t, "Testificate")

	c.ChatCommand(`data modify storage t:s v set compute default integer {type:"minecraft:add",inputs:[2,3]}`)
	c.ExpectCommandFeedback("commands.data.storage.modified", "t:s")
	c.ChatCommand("data get storage t:s v")
	c.ExpectCommandFeedback("commands.data.storage.query", "t:s", "5")

	c.ChatCommand("data modify storage t:s f set compute default float {type:\"minecraft:constant\",value:1.5}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "t:s")
	c.ChatCommand("data get storage t:s f")
	c.ExpectCommandFeedback("commands.data.storage.query", "t:s", "1.5f")

	c.ChatCommand("scoreboard objectives add x dummy")
	expectScoreboardFeedback(t, c, "commands.scoreboard.objectives.add.success")
	c.ChatCommand("scoreboard players set @s x 7")
	expectScoreboardFeedback(t, c, "commands.scoreboard.players.set.success.single")
	c.ChatCommand(`data modify storage t:s l append compute entity @s integer {type:"minecraft:score",target:"target_entity",score:"x"}`)
	c.ExpectCommandFeedback("commands.data.storage.modified", "t:s")
	c.ChatCommand("data get storage t:s l")
	c.ExpectCommandFeedback("commands.data.storage.query", "t:s", "[7]")

	c.ChatCommand(`data modify storage t:s v set compute default integer {type:"minecraft:div",left:1,right:0}`)
	c.ExpectCommandFeedback("commands.data.storage.modified", "t:s")
	c.ChatCommand("data get storage t:s v")
	c.ExpectCommandFeedback("commands.data.storage.query", "t:s", "0")

	c.ChatCommand(`data modify storage t:s f set compute default float {type:"minecraft:div",left:1,right:0}`)
	c.ExpectCommandFeedback("commands.data.storage.modified", "t:s")
	c.ChatCommand("data get storage t:s f")
	c.ExpectCommandFeedback("commands.data.storage.query", "t:s", "0.0f")

	c.Disconnect()
}

func TestCommandDataReadsMarkerDataKey(t *testing.T) {
	t.Parallel()
	c := dataWorld(t, "Testificate")
	for _, tc := range []struct{ cmd, key string }{
		{`summon marker 0 100 0 {Tags:["d"],data:{x:1,l:[4,5]}}`, "commands.summon.success"},
		{`summon marker 0 100 0 {Tags:["n"]}`, "commands.summon.success"},
		{`data get entity @e[type=marker,tag=d,limit=1] data.x`, "commands.data.entity.query"},
		{`data modify storage test:a v set from entity @e[type=marker,tag=d,limit=1] data.l[]`, "commands.data.storage.modified"},
		{`execute if data storage test:a {v:5}`, "commands.execute.conditional.pass"},
		{`data modify storage test:a w set from entity @e[type=marker,tag=d,limit=1] data`, "commands.data.storage.modified"},
		{`execute if data storage test:a {w:{x:1,l:[4,5]}}`, "commands.execute.conditional.pass"},
		{`execute if entity @e[type=marker,nbt={data:{x:1}}]`, "commands.execute.conditional.pass"},
		{`execute if entity @e[type=marker,tag=n,nbt={data:{x:1}}]`, "commands.execute.conditional.fail"},
		{`data get entity @e[type=marker,tag=n,limit=1] data.x`, "arguments.nbtpath.nothing_found"},
		{`data modify storage test:a z set from entity @e[type=marker,tag=n,limit=1] data.x`, "arguments.nbtpath.nothing_found"},
	} {
		if got := runChat(t, c, tc.cmd); !strings.Contains(string(got), tc.key) {
			t.Errorf("%s: got %q, want %s", tc.cmd, got, tc.key)
		}
	}
}
