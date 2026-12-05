package commands

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func macroFeedback(c *servertest.Client, message string) {
	c.T.Helper()
	servertest.ExpectDisguisedChat(c.T, c, "minecraft:say_command", "Testificate", message, "")
}

func macroInstantiationFailure(id string, reason protocol.Text) []byte {
	return servertest.CommandErrorMessageTextForTest(
		"commands.function.instantiationFailure", protocol.Text{Text: id}, reason)
}

func TestFunctionMacroRunsTheSubstitutedLines(t *testing.T) {
	t.Parallel()
	c := functionWorld(t, map[string]string{
		"t/function/echo.mcfunction":     "say first\n$say a:$(a) b:$(b)\nsay last\n",
		"t/function/plain.mcfunction":    "say plain one\n",
		"t/function/quote.mcfunction":    "$say \"$(s)\" end\n",
		"t/function/retmacro.mcfunction": "$data merge storage t:o {v:$(x)}\nreturn 5\n",
		"t/function/types.mcfunction":    "$say by:$(by) sh:$(sh) l:$(l) f:$(f) s:$(s) c:$(c)\n",
		"t/function/arrays.mcfunction":   "$say i:$(i) b:$(b) l:$(l) e:$(e) u:$(u)\n",
		"t/function/atblock.mcfunction":  "$say at:$(x) of:$(id)\n",
		"t/tags/function/all.json":       `{"values":["t:echo","t:retmacro"]}`,
	})

	c.ChatCommand("data merge storage t:in {a:0.5,b:-2.25,x:hello}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "t:in")

	c.ChatCommand("function t:echo with storage t:in")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:echo")
	macroFeedback(c, "first")
	macroFeedback(c, "a:.5 b:-2.25")
	macroFeedback(c, "last")
	c.ChatCommand("function t:echo with storage t:in")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:echo")
	macroFeedback(c, "first")
	macroFeedback(c, "a:.5 b:-2.25")
	macroFeedback(c, "last")

	c.ChatCommand("function t:echo {a:1, b:-2}")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:echo")
	macroFeedback(c, "first")
	macroFeedback(c, "a:1 b:-2")
	macroFeedback(c, "last")

	c.ChatCommand("function t:plain with storage t:in")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:plain")
	macroFeedback(c, "plain one")

	c.ChatCommand("data merge storage t:q {s:\"a b\"}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "t:q")
	c.ChatCommand("function t:quote with storage t:q")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:quote")
	macroFeedback(c, "\"a b\" end")

	c.ChatCommand("function t:types {by:3b,sh:-5s,l:9223372036854775807L,f:2.675d,s:hello,c:{x:1}}")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:types")
	macroFeedback(c, "by:3 sh:-5 l:9223372036854775807 f:2.675 s:hello c:{x:1}")

	c.ChatCommand("function t:arrays {i:[I;1,2],b:[B;7b],l:[L;4],e:[I;],u:[3]}")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:arrays")
	macroFeedback(c, "i:[I;1,2] b:[B;7B] l:[L;4L] e:[I;] u:[3]")

	c.ChatCommand("execute store result storage t:r r int 1 run function t:retmacro with storage t:in")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:retmacro")
	expectFunctionResult(c, "t:retmacro", 5)
	c.ChatCommand("data get storage t:o v")
	c.ExpectCommandFeedback("commands.data.storage.query", "t:o", "\"hello\"")
	c.ChatCommand("data get storage t:r r")
	c.ExpectCommandFeedback("commands.data.storage.query", "t:r", "5")

	c.ChatCommand("function #t:all with storage t:in")
	with := expectScoreboardFeedback(t, c, "commands.function.scheduled.multiple")
	if len(with) != 1 || len(with[0].Extra) != 3 ||
		with[0].Extra[0].Text != "t:echo" || with[0].Extra[2].Text != "t:retmacro" {
		t.Errorf("/function #t:all announced %+v, want t:echo and t:retmacro", with)
	}
	macroFeedback(c, "first")
	macroFeedback(c, "a:.5 b:-2.25")
	macroFeedback(c, "last")
	expectFunctionResult(c, "t:retmacro", 5)

	c.ChatCommand("setblock 1 63 1 minecraft:chest")
	c.ExpectCommandFeedback("commands.setblock.success", "1", "63", "1")
	c.ChatCommand("function t:atblock with block 1 63 1")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:atblock")
	macroFeedback(c, "at:1 of:minecraft:chest")
	c.Disconnect()
}

func TestFunctionMacroRefusesWhatVanillaRefuses(t *testing.T) {
	t.Parallel()
	c := functionWorld(t, map[string]string{
		"t/function/echo.mcfunction":  "$say a:$(a) b:$(b)\n",
		"t/function/parse.mcfunction": "$e_$(v)\n",
	})

	c.ChatCommand("data merge storage t:in {a:0.5}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "t:in")

	c.ChatCommand("function t:echo with storage t:in a")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.function.error.argument_not_compound", "DOUBLE"))
	c.ChatCommand("function t:echo with storage t:in nope")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("arguments.nbtpath.nothing_found", "nope"))
	c.ChatCommand("function t:echo with block 1000 80 1000")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("argument.pos.unloaded"))
	c.ChatCommand("setblock 1 63 1 minecraft:chest")
	c.ExpectCommandFeedback("commands.setblock.success", "1", "63", "1")
	c.ChatCommand("function t:echo with block 1 63 1")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:echo")
	c.ExpectCommandFailure(macroInstantiationFailure("t:echo", protocol.Text{
		Translate: "commands.function.error.missing_argument",
		With:      []protocol.Text{{Text: "t:echo"}, {Text: "a"}}}))

	c.ChatCommand("function t:echo")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:echo")
	c.ExpectCommandFailure(macroInstantiationFailure("t:echo", protocol.Text{
		Translate: "commands.function.error.missing_arguments", With: []protocol.Text{{Text: "t:echo"}}}))
	c.ChatCommand("function t:echo with storage t:neverwritten")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:echo")
	c.ExpectCommandFailure(macroInstantiationFailure("t:echo", protocol.Text{
		Translate: "commands.function.error.missing_argument",
		With:      []protocol.Text{{Text: "t:echo"}, {Text: "a"}}}))
	c.ChatCommand("function t:echo with storage t:in")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:echo")
	c.ExpectCommandFailure(macroInstantiationFailure("t:echo", protocol.Text{
		Translate: "commands.function.error.missing_argument",
		With:      []protocol.Text{{Text: "t:echo"}, {Text: "b"}}}))

	c.ChatCommand("summon minecraft:cow 2.5 64 2.5")
	cow := c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.ExpectCommandFeedbackText("commands.summon.success",
		servertest.EntityDisplayComponent("minecraft:cow", "entity.minecraft.cow", cow.Uuid))
	c.ChatCommand("function t:echo with entity @e[type=minecraft:cow,limit=1] Health")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.function.error.argument_not_compound", "FLOAT"))
	c.ChatCommand("function t:echo with entity @e[type=minecraft:cow,limit=1]")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:echo")
	c.ExpectCommandFailure(macroInstantiationFailure("t:echo", protocol.Text{
		Translate: "commands.function.error.missing_argument",
		With:      []protocol.Text{{Text: "t:echo"}, {Text: "a"}}}))

	c.ChatCommand("data merge storage t:p {v:x}")
	c.ExpectCommandFeedback("commands.data.storage.modified", "t:p")
	c.ChatCommand("function t:parse with storage t:p")
	c.ExpectCommandFeedback("commands.function.scheduled.single", "t:parse")
	c.ExpectCommandFailure(macroInstantiationFailure("t:parse", protocol.Text{
		Translate: "commands.function.error.parse", With: []protocol.Text{
			{Text: "t:parse"}, {Text: "e_x"}, {Text: "Unknown or incomplete command. See below for error at position 0: <--[HERE]"}}}))
	c.Disconnect()
}

func TestFunctionMacroCacheEvictsOldInstantiations(t *testing.T) {
	t.Parallel()
	c := functionWorld(t, map[string]string{
		"t/function/n.mcfunction": "$say n:$(n)\n",
	})
	for _, n := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 1} {
		c.ChatCommand(fmt.Sprintf("function t:n {n:%d}", n))
		c.ExpectCommandFeedback("commands.function.scheduled.single", "t:n")
		macroFeedback(c, fmt.Sprintf("n:%d", n))
	}
	c.Disconnect()
}
