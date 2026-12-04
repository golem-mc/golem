package commands

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestCommandDataMergeSameCompoundTwice checks that a merge argument
// parsed once still writes its own copy into each target, and that a refused
// argument refuses the same way on its second run.
// vanilla: DataCommands.mergeData
func TestCommandDataMergeSameCompoundTwice(t *testing.T) {
	t.Parallel()
	c := dataWorld(t, "Testificate")
	disp := map[string]protocol.Text{}
	sel := map[string]string{
		"a": "@e[type=minecraft:item_display,x=2.5,y=64,z=2.5,sort=nearest,limit=1]",
		"b": "@e[type=minecraft:item_display,x=6.5,y=64,z=2.5,sort=nearest,limit=1]",
	}
	for _, tag := range []string{"a", "b"} {
		c.ChatCommand(`summon minecraft:item_display ` + map[string]string{"a": "2.5", "b": "6.5"}[tag] + ` 64 2.5 {item:{id:"minecraft:diamond",count:1}}`)
		d := c.AwaitSpawn(protocol.EntityTypeItemDisplay)
		disp[tag] = servertest.EntityDisplayComponent("minecraft:item_display", "entity.minecraft.item_display", d.Uuid)
		c.ExpectCommandFeedbackText("commands.summon.success", disp[tag])
	}
	same := `{transformation:{scale:[2f,2f,2f]}}`
	for _, tag := range []string{"a", "b"} {
		c.ChatCommand("data merge entity " + sel[tag] + " " + same)
		c.ExpectCommandFeedbackText("commands.data.entity.modified", disp[tag])
	}
	c.ChatCommand("data merge entity " + sel["a"] + " {transformation:{scale:[3f,3f,3f]}}")
	c.ExpectCommandFeedbackText("commands.data.entity.modified", disp["a"])
	for tag, want := range map[string]string{"a": "[3.0f, 3.0f, 3.0f]", "b": "[2.0f, 2.0f, 2.0f]"} {
		c.ChatCommand("data get entity " + sel[tag] + " transformation.scale")
		c.ExpectCommandFeedbackText("commands.data.entity.query", disp[tag], servertest.NBTArg(want))
	}
	var refusals [][]byte
	for range 2 {
		c.ChatCommand("data merge entity " + sel["b"] + " [1,2]")
		// the message, then the context line under it
		refusals = append(refusals, append(c.ExpectPlay(protocol.IDPlaySystemChat), c.ExpectPlay(protocol.IDPlaySystemChat)...))
	}
	if !bytes.Equal(refusals[0], refusals[1]) || !bytes.Contains(refusals[0], []byte("argument.nbt.expected.compound")) {
		t.Errorf("refusals differ or are not the compound refusal:\n% X\n% X", refusals[0], refusals[1])
	}
	c.Disconnect()
}

func TestCommandDataMergeNestedTargets(t *testing.T) {
	t.Parallel()
	c := dataWorld(t, "Testificate")
	unchanged := servertest.CommandErrorMessageForTest("commands.data.merge.failed")

	c.ChatCommand(`summon minecraft:item_display 2.5 64 2.5 {transformation:{translation:[0f,1f,0f],scale:[1f,1f,1f],left_rotation:[0f,0f,0f,1f],right_rotation:[0f,0f,0f,1f]}}`)
	display := c.AwaitSpawn(protocol.EntityTypeItemDisplay)
	name := servertest.EntityDisplayComponent("minecraft:item_display", "entity.minecraft.item_display", display.Uuid)
	c.ExpectCommandFeedbackText("commands.summon.success", name)
	const entity = "entity @e[type=minecraft:item_display,limit=1]"
	c.ChatCommand("data merge " + entity + " {transformation:{scale:[2f,2f,2f]}}")
	c.ExpectCommandFeedbackText("commands.data.entity.modified", name)
	c.ChatCommand("data merge " + entity + " {transformation:{scale:[2f,2f,2f]}}")
	c.ExpectCommandFailure(unchanged)
	c.ChatCommand("data get " + entity + " transformation.scale")
	c.ExpectCommandFeedbackText("commands.data.entity.query", name, servertest.NBTArg("[2.0f, 2.0f, 2.0f]"))
	c.ChatCommand("data get " + entity + " transformation.translation")
	c.ExpectCommandFeedbackText("commands.data.entity.query", name, servertest.NBTArg("[0.0f, 1.0f, 0.0f]"))

	c.ChatCommand(`setblock 1 63 1 minecraft:oak_sign{front_text:{messages:["keep","","",""]}}`)
	c.ExpectCommandFeedback("commands.setblock.success", "1", "63", "1")
	c.ChatCommand(`data merge block 1 63 1 {front_text:{color:"red"}}`)
	c.ExpectCommandFeedback("commands.data.block.modified", "1", "63", "1")
	c.ChatCommand(`data merge block 1 63 1 {front_text:{color:"red"}}`)
	c.ExpectCommandFailure(unchanged)
	c.ChatCommand("data get block 1 63 1 front_text.color")
	c.ExpectCommandFeedback("commands.data.block.query", "1", "63", "1", `"red"`)
	c.ChatCommand("data get block 1 63 1 front_text.messages[0]")
	c.ExpectCommandFeedback("commands.data.block.query", "1", "63", "1", `"keep"`)

	c.ChatCommand(`data merge storage test:nested {outer:{inner:{BB:1}}}`)
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:nested")
	c.ChatCommand(`data merge storage test:nested {outer:{inner:{Aa:2}}}`)
	c.ExpectCommandFeedback("commands.data.storage.modified", "test:nested")
	c.ChatCommand(`data merge storage test:nested {outer:{inner:{Aa:2,BB:1}}}`)
	c.ExpectCommandFailure(unchanged)
	c.ChatCommand("data get storage test:nested")
	line := servertest.FeedbackComponent(t, c)
	if line.Translate != "commands.data.storage.query" || len(line.With) != 2 || line.With[0].Plain() != "test:nested" {
		t.Fatalf("storage query = %+v", line)
	}
	if got, want := line.With[1].Plain(), "{outer: {inner: {BB: 1, Aa: 2}}}"; got != want {
		t.Errorf("storage data = %s, want %s", got, want)
	}
	c.Disconnect()
}

func TestCommandDataMergeStorageRootOrder(t *testing.T) {
	t.Parallel()
	c := dataWorld(t, "Testificate")
	const storage = "test:order"
	c.ChatCommand("data merge storage " + storage + " {q:1,b:2,a:0,c:0,d:0,e:0,f:0,g:0,h:0,i:0,j:0,k:0,l:0}")
	c.ExpectCommandFeedback("commands.data.storage.modified", storage)
	// The removed keys leave a larger table behind, where q sorts after b.
	// vanilla: CompoundTag.copy rebuilds the table before the merge.
	for _, key := range "acdefghijkl" {
		c.ChatCommand("data remove storage " + storage + " " + string(key))
		c.ExpectCommandFeedback("commands.data.storage.modified", storage)
	}
	c.ChatCommand("data merge storage " + storage + " {x:3}")
	c.ExpectCommandFeedback("commands.data.storage.modified", storage)
	c.ChatCommand("data get storage " + storage)
	c.ExpectCommandFeedback("commands.data.storage.query", storage, "{q: 1, b: 2, x: 3}")
	c.Disconnect()
}
