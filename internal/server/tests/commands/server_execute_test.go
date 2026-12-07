package commands

import (
	"bytes"
	"fmt"
	"github.com/golem-mc/golem/internal/server/servertest"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func boxCreeper(t *testing.T, srv *server.Server, x, z float64) {
	t.Helper()
	cx, cz := int32(x), int32(z)
	stone := srv.BlockAt(0, 63, 0)
	for y := int32(64); y <= 66; y++ {
		for dx := int32(-1); dx <= 1; dx++ {
			for dz := int32(-1); dz <= 1; dz++ {
				if dx == 0 && dz == 0 && y <= 65 {
					continue // the cell the body stands in stays air
				}
				srv.SetLoadedBlock(cx+dx, y, cz+dz, stone)
			}
		}
	}
	srv.SpawnMob("minecraft:creeper", x, 64, z)
}

func waitMob(t *testing.T, srv *server.Server, match func(m server.TestMob) bool) {
	t.Helper()
	servertest.UntilTicks(t, srv, 100, fmt.Sprintf("the body never stood: %v", srv.Mobs()),
		func() bool { return slices.ContainsFunc(srv.Mobs(), match) })
}

func waitMobGone(t *testing.T, srv *server.Server, match func(m server.TestMob) bool) {
	t.Helper()
	servertest.UntilTicks(t, srv, 100, "the body never left",
		func() bool { return !slices.ContainsFunc(srv.Mobs(), match) })
}

func sayPayloadForTest(sender any, message string) []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{Text: message})
	b.PutVarInt(registry.MustID("minecraft:chat_type", "minecraft:say_command") + 1)
	b.PutText(servertest.ChatSenderComponent(sender))
	b.PutBool(false) // no target, which only a direct message has
	return b.Bytes()
}

func conditionalPassCountForTest(count int64) []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{
		Translate: "commands.execute.conditional.pass_count",
		With:      []protocol.Text{{Number: &count}},
	})
	b.PutBool(false)
	return b.Bytes()
}

func conditionalFailCountForTest(count int64) []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{Color: protocol.ColorRed, Extra: []protocol.Text{{
		Translate: "commands.execute.conditional.fail_count",
		With:      []protocol.Text{{Number: &count}},
	}}})
	b.PutBool(false)
	return b.Bytes()
}

func plainFeedbackTextsForTest(key string, with ...string) []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{Translate: key, With: feedbackArgsForTest(key, with)})
	b.PutBool(false)
	return b.Bytes()
}

func commandErrorNumbersForTest(key string, numbers ...int64) []byte {
	var b protocol.Buffer
	inner := protocol.Text{Translate: key}
	for _, n := range numbers {
		inner.With = append(inner.With, protocol.Text{Number: &n})
	}
	b.PutText(protocol.Text{Color: protocol.ColorRed, Extra: []protocol.Text{inner}})
	b.PutBool(false)
	return b.Bytes()
}

func expectNoSystemChat(t *testing.T, c *servertest.Client) {
	t.Helper()
	c.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(1) })
	for id, data := range c.Stream() {
		t.Helper()
		switch id {
		case protocol.IDPlayPingResponse:
			return
		case protocol.IDPlaySystemChat:
			t.Fatalf("a system chat arrived where silence was wanted: % X", data)
		}
	}
	t.Fatal("the ping was never answered")
}

func TestExecuteRunsTheTailPerBody(t *testing.T) {
	t.Parallel()
	srv, c := servertest.StartExecuteWorld(t, "Testificate")

	first := srv.SpawnMob("minecraft:cow", 4.5, 64, 4.5)
	second := srv.SpawnMob("minecraft:cow", 8.5, 64, 8.5)
	srv.SetMobNoAI(first)
	srv.SetMobNoAI(second)
	c.Settle()

	c.ChatCommand("execute as @e[type=minecraft:cow] run say hi")
	cowText := func(id int32) protocol.Text {
		raw, _ := srv.MobUUID(id)
		return servertest.EntityDisplayComponent("minecraft:cow", "entity.minecraft.cow", uuid.MustParse(raw))
	}
	wantSays := [][]byte{sayPayloadForTest(cowText(first), "hi"), sayPayloadForTest(cowText(second), "hi")}
	for range 2 {
		got := c.ExpectPlay(protocol.IDPlayDisguisedChat)
		i := slices.IndexFunc(wantSays, func(want []byte) bool { return bytes.Equal(got, want) })
		if i < 0 {
			t.Errorf("the as fork said % X, want one say per body as that cow", got)
			continue
		}
		wantSays = slices.Delete(wantSays, i, i+1)
	}
	expectNoSystemChat(t, c)

	c.ChatCommand("execute as @e[type=minecraft:cow] at @s run tp @s ~2 ~ ~")
	c.Settle()
	for _, id := range []int32{first, second} {
		x, _, z, ok := srv.MobPos(id)
		if !ok {
			t.Fatalf("the cow the fork carried vanished")
		}
		wantX, wantZ := 6.5, 4.5
		if id == second {
			wantX, wantZ = 10.5, 8.5
		}
		if x < wantX-0.5 || x > wantX+0.5 || z < wantZ-0.5 || z > wantZ+0.5 {
			t.Errorf("cow %d stood at (%f, %f), want near (%f, %f)", id, x, z, wantX, wantZ)
		}
	}

	c.ChatCommand("execute as @e[type=minecraft:cow] run tp @s ~2 ~ ~")
	c.Settle()
	for _, id := range []int32{first, second} {
		x, _, z, ok := srv.MobPos(id)
		if !ok {
			t.Fatalf("the cow the fork carried vanished")
		}
		if x < 2.0 || x > 3.0 || z < 0.4 || z > 0.6 {
			t.Errorf("cow %d stood at (%f, %f), want by the runner at (2.5, 0.5)", id, x, z)
		}
	}
	c.Disconnect()
}

func TestExecuteAtReadsTheWorldWhereTheBodyStands(t *testing.T) {
	t.Parallel()
	srv, c := servertest.StartExecuteWorld(t, "Testificate")

	srv.StopTick()
	srv.SpawnMob("minecraft:creeper", 4.5, 64, 8.5)
	c.Settle()

	c.ChatCommand("execute run setblock ~ ~ ~ minecraft:stone")
	c.Settle()
	if got := srv.BlockNameAt(0, 64, 0); got != "minecraft:stone" {
		t.Errorf("the block at the runner's feet is %q, want the stone the tail set", got)
	}

	c.ChatCommand("execute at @e[type=minecraft:creeper] run setblock ~ ~ ~ minecraft:stone")
	c.Settle()
	if got := srv.BlockNameAt(4, 64, 8); got != "minecraft:stone" {
		t.Errorf("the block under the creeper is %q, want the stone the tail set", got)
	}
	if got := srv.BlockNameAt(0, 64, 0); got != "minecraft:stone" {
		t.Errorf("the block at the runner's feet is %q, want the stone still there", got)
	}
	c.Disconnect()
}

func TestExecutePositionedAndAlignSettleThePlace(t *testing.T) {
	t.Parallel()
	srv, c := servertest.StartExecuteWorld(t, "Testificate")

	c.ChatCommand("execute positioned 3 64 5 run summon minecraft:cow ~ ~ ~")
	c.Settle()
	waitMob(t, srv, func(m server.TestMob) bool {
		return m.Kind == "minecraft:cow" && m.X > 3.4 && m.X < 3.6 && m.Z > 5.4 && m.Z < 5.6
	})

	c.ChatCommand("execute positioned ~3 ~ ~3 align xz run summon minecraft:cow ~ ~ ~")
	c.Settle()
	waitMob(t, srv, func(m server.TestMob) bool {
		return m.Kind == "minecraft:cow" && m.X > 2.9 && m.X < 3.1 && m.Z > 2.9 && m.Z < 3.1
	})
	c.Disconnect()
}

func TestExecuteInCarriesTheChainToTheNether(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.NetherTestConfig(t, servertest.SurvivalTestConfig()), "Testificate", servertest.OpsListing(t, "Testificate"))

	c.ChatCommand("execute in minecraft:the_nether run setblock ~0.6 ~ ~ minecraft:stone")
	if got := c.ExpectWithinTicks(srv, 200, protocol.IDPlaySystemChat); !bytes.Equal(got, plainFeedbackTextsForTest("commands.setblock.success", "0", "64", "0")) {
		t.Fatalf("the nether setblock answered % X, want the set word", got)
	}
	name := func(dim string, x, y, z int32) string {
		n, _, _ := registry.BlockStateName(srv.LoadBlockInDimension(dim, x, y, z))
		return n
	}
	if got := name("minecraft:the_nether", 0, 64, 0); got != "minecraft:stone" {
		t.Errorf("the nether holds %q at (0, 64, 0), want the stone the scaled chain set", got)
	}
	if got := name("minecraft:the_nether", 1, 64, 0); got == "minecraft:stone" {
		t.Errorf("the nether holds stone at (1, 64, 0) too, want it only where the scaled chain put it")
	}
	if got := name("minecraft:overworld", 0, 64, 0); got == "minecraft:stone" {
		t.Errorf("the overworld holds stone at (0, 64, 0), want none — the setblock went where the chain said")
	}
	c.Disconnect()
}

func expectLivingRespawnIntoNether(t *testing.T, c *servertest.Client) {
	t.Helper()
	data := c.AwaitPacket(protocol.IDPlayRespawn)
	r := protocol.NewReader(data)
	if got := r.ReadVarInt(); got != registry.MustID("minecraft:dimension_type", world.NetherType) {
		t.Errorf("respawn dimension type = %d, want the nether's", got)
	}
	if got := r.ReadString(32767); got != world.NetherName {
		t.Errorf("respawn dimension = %q, want %q", got, world.NetherName)
	}
	r.ReadI64()    // hashed seed
	r.ReadVarInt() // game mode
	r.ReadVarInt() // previous game mode
	r.ReadBool()   // debug world
	if !r.ReadBool() {
		t.Error("the nether respawn does not flag its superflat world")
	}
	r.ReadBool()   // death location
	r.ReadVarInt() // portal cooldown
	r.ReadVarInt() // sea level
	if got := r.ReadU8(); got != 0x03 {
		t.Errorf("respawn data kept = %#02x, want 0x03 (a living crossing keeps everything)", got)
	}
	if err := r.Err(); err != nil {
		t.Fatalf("respawn: %v", err)
	}
}

func TestExecuteInTeleportCarriesThePlayerAcross(t *testing.T) {
	t.Parallel()
	srv, c := servertest.StartExecuteWorld(t, "Testificate")

	c.ChatCommand("execute in minecraft:the_nether run tp @s 0 70 0")
	expectLivingRespawnIntoNether(t, c)

	if pos := servertest.ExpectTeleport(t, c); pos.X != 0.5 || pos.Y != 70 || pos.Z != 0.5 {
		t.Errorf("teleport = %v, want (0.5, 70, 0.5)", pos)
	}
	if got := srv.PlayerDimension("Testificate"); got != world.NetherName {
		t.Errorf("dimension after the teleport = %q, want the nether", got)
	}
	if pos := srv.PlayerPosition("Testificate"); pos.X != 0.5 || pos.Y != 70 || pos.Z != 0.5 {
		t.Errorf("nether position = (%v, %v, %v), want (0.5, 70, 0.5)", pos.X, pos.Y, pos.Z)
	}

	servertest.AwaitViewSent(t, c)
	c.Disconnect()
}

func TestExecuteConditionalEntityAnswers(t *testing.T) {
	t.Parallel()
	srv, c := servertest.StartExecuteWorld(t, "Testificate")

	c.ChatCommand("execute if entity @e[type=minecraft:creeper]")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.execute.conditional.fail")) {
		t.Errorf("the failing entity test answered % X, want the conditional failure", got)
	}

	boxCreeper(t, srv, 0.5, 6.5)
	c.Settle()
	c.ChatCommand("execute if entity @e[type=minecraft:creeper]")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, conditionalPassCountForTest(1)) {
		t.Errorf("the passing entity test answered % X, want one body counted", got)
	}

	c.ChatCommand("execute unless entity @e[type=minecraft:creeper]")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, conditionalFailCountForTest(1)) {
		t.Errorf("the failing unless answered % X, want the counted refusal", got)
	}

	srv.SpawnMob("minecraft:cow", 2.5, 64, 8.5)
	c.Settle()
	c.ChatCommand("execute if entity @e[type=minecraft:creeper] run kill @e[type=minecraft:creeper]")
	awaitSystemChatSaying(t, c, "commands.kill.success.single")
	waitMobGone(t, srv, func(m server.TestMob) bool { return m.Kind == "minecraft:creeper" })

	c.ChatCommand("execute as @e[type=minecraft:cow] if entity @e[type=minecraft:creeper]")
	expectNoSystemChat(t, c)

	boxCreeper(t, srv, 0.5, 6.5)
	srv.SpawnMob("minecraft:cow", 2.5, 64, 4.5)
	c.Settle()
	c.ChatCommand("execute as @e[type=minecraft:cow] if entity @e[type=minecraft:creeper]")
	if got := c.ExpectSystemChatPastMobs(); !bytes.Equal(got, conditionalPassCountForTest(1)) {
		t.Errorf("the forked pass answered % X, want one body counted", got)
	}
	if got := c.ExpectSystemChatPastMobs(); !bytes.Equal(got, conditionalPassCountForTest(1)) {
		t.Errorf("the forked pass answered % X, want the second body counted", got)
	}
	c.Disconnect()
}

func TestExecuteIfBlockAndBlocksJudgeTheGround(t *testing.T) {
	t.Parallel()
	srv, c := servertest.StartExecuteWorld(t, "Testificate")

	c.ChatCommand("execute if block 0 63 0 minecraft:stone run say hi")
	if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest("Testificate", "hi")) {
		t.Errorf("the passing block test said % X, want the tail's say", got)
	}
	c.ChatCommand("execute if block 0 63 0 minecraft:dirt")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.execute.conditional.fail")) {
		t.Errorf("the failing block test answered % X, want the conditional failure", got)
	}
	c.ChatCommand("execute if block 0 63 0 #minecraft:base_stone_overworld run say hi")
	if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest("Testificate", "hi")) {
		t.Errorf("the passing tag test said % X, want the tail's say", got)
	}

	for x := int32(4); x <= 6; x++ {
		for z := int32(4); z <= 6; z++ {
			srv.SetLoadedBlock(x, 63, z, srv.BlockAt(0, 63, 0))
		}
	}
	c.ChatCommand("execute if blocks 4 61 4 6 63 6 8 61 8 all")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, conditionalPassCountForTest(27)) {
		t.Errorf("the matching region answered % X, want twenty-seven cells counted", got)
	}
	srv.SetLoadedBlock(4, 61, 4, 0)
	c.ChatCommand("execute if blocks 4 61 4 6 63 6 8 61 8 masked")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, conditionalPassCountForTest(26)) {
		t.Errorf("the masked region answered % X, want the air hole out of the count", got)
	}
	c.ChatCommand("execute if blocks 4 61 4 6 63 6 8 61 8 all")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.execute.conditional.fail")) {
		t.Errorf("the mismatched all reading answered % X, want the conditional failure", got)
	}

	c.ChatCommand("execute if blocks 0 61 0 32 93 32 0 61 0 all")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, commandErrorNumbersForTest("commands.execute.blocks.toobig", 32768, 35937)) {
		t.Errorf("the oversized region answered % X, want the size refusal", got)
	}

	c.ChatCommand("execute if blocks 0 61 0 2 63 2 1000000 61 1000000 all run say hi")
	expectNoSystemChat(t, c)
	c.Disconnect()
}

func TestExecuteIfItemsMatchesSlotsAndPredicates(t *testing.T) {
	t.Parallel()
	srv, c := dialItem(t, "Testificate")

	c.ChatCommand("give @s minecraft:stone 5")
	c.Settle()

	for _, command := range []string{
		"execute if items entity @s container.* minecraft:stone",
		"execute if items entity @s container.0 *",
		"execute if items entity @s weapon.mainhand *",
		"execute if items entity @s hotbar.* minecraft:stone",
	} {
		c.ChatCommand(command)
		if got := c.ExpectSystemChatPastMobs(); !bytes.Equal(got, conditionalPassCountForTest(5)) {
			t.Errorf("%q answered % X, want five items counted", command, got)
		}
	}

	c.ChatCommand("execute if items entity @s hotbar.5 minecraft:stone")
	if got := c.ExpectSystemChatPastMobs(); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.execute.conditional.fail")) {
		t.Errorf("the empty slot answered % X, want the conditional failure", got)
	}

	c.ChatCommand("execute unless items entity @s weapon.mainhand minecraft:dirt")
	if got := c.ExpectSystemChatPastMobs(); !bytes.Equal(got, plainFeedbackTextsForTest("commands.execute.conditional.pass")) {
		t.Errorf("the passing unless answered % X, want the conditional pass", got)
	}
	c.ChatCommand("execute unless items entity @s weapon.mainhand minecraft:stone")
	if got := c.ExpectSystemChatPastMobs(); !bytes.Equal(got, conditionalFailCountForTest(5)) {
		t.Errorf("the failing unless answered % X, want five items counted", got)
	}

	c.ChatCommand("give @s minecraft:diamond_pickaxe 1")
	c.Settle()
	c.ChatCommand("execute if items entity @s hotbar.* #minecraft:pickaxes")
	if got := c.ExpectSystemChatPastMobs(); !bytes.Equal(got, conditionalPassCountForTest(1)) {
		t.Errorf("the tag test answered % X, want one pickaxe counted", got)
	}
	c.ChatCommand("execute if items entity @s hotbar.* #minecraft:swords")
	if got := c.ExpectSystemChatPastMobs(); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.execute.conditional.fail")) {
		t.Errorf("the wrong tag answered % X, want the conditional failure", got)
	}

	c.ChatCommand("setblock 2 64 3 minecraft:barrel")
	c.Settle()
	c.ChatCommand("item replace block 2 64 3 container.0 with minecraft:stone 3")
	c.Settle()
	if got := srv.InventoryAt(2, 64, 3)[0]; got.ItemID != servertest.MustItem("minecraft:stone") || got.Count != 3 {
		t.Fatalf("barrel slot 0 = %+v, want the three stone the test set", got)
	}
	c.ChatCommand("execute if items block 2 64 3 container.* minecraft:stone")
	if got := c.ExpectSystemChatPastMobs(); !bytes.Equal(got, conditionalPassCountForTest(3)) {
		t.Errorf("the block container test answered % X, want three items counted", got)
	}
	c.ChatCommand("execute if items block 2 64 3 container.0 *")
	if got := c.ExpectSystemChatPastMobs(); !bytes.Equal(got, conditionalPassCountForTest(3)) {
		t.Errorf("the block slot test answered % X, want three items counted", got)
	}
	c.Disconnect()
}

func TestExecuteScoreAndStopwatchRefuse(t *testing.T) {
	t.Parallel()
	srv, c := servertest.StartExecuteWorld(t, "Testificate")

	srv.SpawnMob("minecraft:cow", 0.5, 64, 6.5)
	c.Settle()

	c.ChatCommand("execute if score Testificate fakeobj = Testificate fakeobj")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("arguments.objective.notFound", "fakeobj")) {
		t.Errorf("the score test answered % X, want the empty scoreboard's refusal", got)
	}

	c.ChatCommand("execute if score #a fakeobj = $a-name-longer-than-sixteen fakeobj")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("arguments.objective.notFound", "fakeobj")) {
		t.Errorf("the score test over fake holders answered % X, want the empty scoreboard's refusal", got)
	}

	c.ChatCommand("execute as @e[type=minecraft:cow] if score Testificate fakeobj = Testificate fakeobj")
	expectNoSystemChat(t, c)

	c.ChatCommand("execute if stopwatch fakeobj 0..")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.stopwatch.does_not_exist", "minecraft:fakeobj")) {
		t.Errorf("the stopwatch test answered % X, want the empty registry's refusal", got)
	}
	c.Disconnect()
}

func TestExecuteStoreRefuses(t *testing.T) {
	t.Parallel()
	_, c := servertest.StartExecuteWorld(t, "Testificate")

	c.ChatCommand("execute store result score @s nonexistent run say hi")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("arguments.objective.notFound", "nonexistent")) {
		t.Errorf("the score store answered % X, want the objective's refusal", got)
	}

	c.ChatCommand("execute store result bossbar fakeobj value run say hi")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.bossbar.unknown", "minecraft:fakeobj")) {
		t.Errorf("the bossbar store answered % X, want the empty registry's refusal", got)
	}

	c.ChatCommand("execute store result block 1000000 64 1000000 foo byte 1 run say hi")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("argument.pos.unloaded")) {
		t.Errorf("the unloaded store answered % X, want the position's refusal", got)
	}

	c.ChatCommand("execute store result block 0 63 0 foo byte 1 run say hi")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.data.block.invalid")) {
		t.Errorf("the block store answered % X, want the data's refusal", got)
	}

	c.ChatCommand("execute store result entity @s foo byte 1 run say hi")
	if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest("Testificate", "hi")) {
		t.Errorf("the entity store's tail said % X, want the say", got)
	}
	expectNoSystemChat(t, c)
	c.ChatCommand("execute store result storage foo bar byte 1 run say hi")
	if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest("Testificate", "hi")) {
		t.Errorf("the storage store's tail said % X, want the say", got)
	}
	expectNoSystemChat(t, c)
	c.Disconnect()
}

func TestExecuteOnAndTheParseRefusals(t *testing.T) {
	t.Parallel()
	srv, c := servertest.StartExecuteWorld(t, "Testificate")

	srv.SpawnMob("minecraft:cow", 0.5, 64, 6.5)
	c.Settle()

	c.ChatCommand("execute on attacker run say hi")
	expectNoSystemChat(t, c)

	command := "execute if predicate minecraft:nope run say hi"
	c.ChatCommand(command)
	c.ExpectCommandError(
		servertest.CommandErrorMessageForTest("argument.resource_or_id.no_such_element", "minecraft:nope", "minecraft:predicate"),
		servertest.CommandErrorContextForTest(command, len("execute if predicate minecraft:nope")),
	)

	command = "execute if score @e[type=minecraft:cow] fakeobj = @s fakeobj"
	c.ChatCommand(command)
	c.ExpectCommandError(
		servertest.CommandErrorMessageForTest("argument.entity.toomany"),
		servertest.CommandErrorContextForTest(command, len("execute if score @e[type=minecraft:cow]")),
	)
	c.Disconnect()
}

func TestExecuteAnchoredAndFacingAimTheTail(t *testing.T) {
	t.Parallel()
	srv, c := servertest.StartExecuteWorld(t, "Testificate")

	srv.SpawnMob("minecraft:cow", 3.5, 64, 0.5)
	srv.SpawnMob("minecraft:cow", 6.5, 64, 0.5)
	c.Settle()
	c.ChatCommand("execute facing entity @e[type=minecraft:cow] feet run say hi")
	for range 2 {
		if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest("Testificate", "hi")) {
			t.Errorf("the facing fork said % X, want one say per body", got)
		}
	}
	expectNoSystemChat(t, c)

	c.ChatCommand("execute facing entity @e[type=minecraft:creeper] feet run say hi")
	expectNoSystemChat(t, c)

	c.ChatCommand("execute anchored eyes facing 3 64 0 run say hi")
	if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest("Testificate", "hi")) {
		t.Errorf("the faced chain said % X, want the one say", got)
	}

	c.ChatCommand("execute if data entity @s foo")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.execute.conditional.fail")) {
		t.Errorf("the data test answered % X, want the conditional failure of an empty read", got)
	}
	c.Disconnect()
}

func awaitSystemChatSaying(t *testing.T, c *servertest.Client, key string) {
	t.Helper()
	var skipped []servertest.PushedPacket
	defer func() { c.Unread(skipped...) }()
	for packetID, data := range c.Stream() {
		if packetID != protocol.IDPlaySystemChat {
			skipped = append(skipped, servertest.PushedPacket{Id: packetID, Data: data})
			continue
		}
		if bytes.Contains(data, []byte(key)) {
			return
		}
		skipped = append(skipped, servertest.PushedPacket{Id: packetID, Data: data})
	}
	t.Fatalf("no system chat saying %s arrived", key)
}

func startExecuteWorldForTwo(t *testing.T, runner, guest string) (*server.Server, *servertest.Client, *servertest.Client, int32) {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, runner))
	r := connect().Join(runner)
	g := connect().Join(guest)
	guestID := g.PlayerEntityID
	r.ExpectPlayerAdded(guest)
	r.Settle()
	return srv, r, g, guestID
}

func expectNoDeath(t *testing.T, c *servertest.Client) {
	t.Helper()
	c.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(0x5A) })
	for id, data := range c.Stream() {
		t.Helper()
		switch id {
		case protocol.IDPlayPingResponse:
			return
		case protocol.IDPlayCombatDeath:
			t.Fatalf("a combat death arrived where none was wanted: % X", data)
		}
	}
	t.Fatal("the ping was never answered")
}

func holdsWith(srv *server.Server, name string, itemID int32) bool {
	for slot := range 46 {
		if srv.InventorySlot(name, slot).ItemID == itemID {
			return true
		}
	}
	return false
}

func stoodAt(srv *server.Server, name string, x, z float64) bool {
	p := srv.PlayerPosition(name)
	return p.X >= x-0.5 && p.X <= x+0.5 && p.Z >= z-0.5 && p.Z <= z+0.5
}

func TestExecuteAsActsOnTheBodyItNames(t *testing.T) {
	t.Parallel()
	srv, alpha, beta, betaID := startExecuteWorldForTwo(t, "Alpha", "Beta")

	diamond, _ := registry.ItemID("minecraft:diamond")

	alpha.ChatCommand("execute as Beta run give @s diamond")
	alpha.Settle()
	if !holdsWith(srv, "Beta", diamond) {
		t.Error("Beta holds no diamond")
	}
	if holdsWith(srv, "Alpha", diamond) {
		t.Error("Alpha was given the diamond meant for Beta")
	}

	alpha.ChatCommand("execute as Beta run clear")
	alpha.Settle()
	if holdsWith(srv, "Beta", diamond) {
		t.Error("Beta kept the diamond the clear was to take")
	}

	alpha.ChatCommand("execute as Beta run gamemode adventure")
	alpha.Settle()
	if got := srv.PlayerGameMode("Beta"); got != protocol.GameModeAdventure {
		t.Errorf("Beta's game mode = %d, want %d (adventure)", got, protocol.GameModeAdventure)
	}
	if got := srv.PlayerGameMode("Alpha"); got != protocol.GameModeSurvival {
		t.Errorf("Alpha's game mode = %d, want %d (survival)", got, protocol.GameModeSurvival)
	}

	alpha.ChatCommand("execute as Beta run tp ~2 ~ ~")
	alpha.Settle()
	if !stoodAt(srv, "Beta", 2.5, 0.5) {
		t.Errorf("Beta stood at %v, want by (2.5, 0.5)", srv.PlayerPosition("Beta"))
	}
	if !stoodAt(srv, "Alpha", 0.5, 0.5) {
		t.Errorf("Alpha stood at %v, want (0.5, 0.5)", srv.PlayerPosition("Alpha"))
	}

	alpha.ChatCommand("execute as Beta run tp @s ~-1 ~ ~")
	alpha.Settle()
	if !stoodAt(srv, "Beta", -0.5, 0.5) {
		t.Errorf("Beta stood at %v, want by (-0.5, 0.5)", srv.PlayerPosition("Beta"))
	}

	alpha.ChatCommand("execute as Beta at @s run tp @s ~2 ~ ~")
	alpha.Settle()
	if !stoodAt(srv, "Beta", 1.5, 0.5) {
		t.Errorf("Beta stood at %v, want by (1.5, 0.5) of their own spot", srv.PlayerPosition("Beta"))
	}

	alpha.ChatCommand("execute as Beta run spawnpoint")
	alpha.Settle()
	if spawn, forced, ok := srv.SpawnPointOf("Beta"); !ok || spawn != (world.SpawnPos{X: 0, Y: 64, Z: 0}) || !forced {
		t.Errorf("Beta's spawn point = (%d, %d, %d) forced %v, %v; want (0, 64, 0) forced, true",
			spawn.X, spawn.Y, spawn.Z, forced, ok)
	}

	alpha.ChatCommand("execute as Beta run kill")
	data := beta.AwaitPacket(protocol.IDPlayCombatDeath)
	if got := protocol.NewReader(data).ReadVarInt(); got != betaID {
		t.Errorf("the death fell on entity %d, want Beta's %d", got, betaID)
	}
	expectNoDeath(t, alpha)

	for line, want := range map[string]string{
		"kill":              "An entity is required to run this command here",
		"tp 0 64 0":         "An entity is required to run this command here",
		"clear":             "A player is required to run this command here",
		"gamemode creative": "A player is required to run this command here",
		"spawnpoint":        "A player is required to run this command here",
	} {
		if reply := srv.RunLine(line); len(reply) != 1 || reply[0].Plain() != want {
			t.Errorf("console %q answered %v, want %q", line, reply, want)
		}
	}
}

func TestExecuteRunTimeRefusalsWaitForTheChain(t *testing.T) {
	t.Parallel()
	_, c := servertest.StartExecuteWorld(t, "Testificate")

	for _, command := range []string{
		"execute if entity @e[tag=nobody] in minecraft:foo run say hi",
		"execute as @a in minecraft:foo run say hi",
		"execute if entity @e[tag=nobody] run summon minecraft:player",
		"execute if entity @e[tag=nobody] if dimension minecraft:foo run say hi",
		"execute as @a if dimension minecraft:foo run say hi",
	} {
		c.ChatCommand(command)
		expectNoSystemChat(t, c)
	}

	for _, tc := range []struct{ command, key, with string }{
		{"execute in minecraft:foo run say hi", "argument.dimension.invalid", "minecraft:foo"},
		{"execute if dimension minecraft:foo", "argument.dimension.invalid", "minecraft:foo"},
		{"execute positioned ~ ~ ~ run summon minecraft:player", "entity.not_summonable", "minecraft:player"},
		{"clone from minecraft:foo 0 64 0 0 64 0 4 64 0", "argument.dimension.invalid", "minecraft:foo"},
		{"clone 0 64 0 0 64 0 to minecraft:foo 4 64 0", "argument.dimension.invalid", "minecraft:foo"},
	} {
		c.ChatCommand(tc.command)
		if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest(tc.key, tc.with)) {
			t.Errorf("%q answered % X, want the bare %s", tc.command, got, tc.key)
		}
	}
	c.Disconnect()
}

func TestExecuteOnFollowsEntityRelations(t *testing.T) {
	t.Parallel()
	srv, c := servertest.StartExecuteWorld(t, "Testificate")
	servertest.HoldTicks(t, srv)
	pigID := srv.SpawnMob("minecraft:pig", 4.5, 64, 4.5)
	srv.SetMobNoAI(pigID)
	tamed := srv.SpawnMob("minecraft:wolf", 8.5, 64, 8.5)
	wild := srv.SpawnMob("minecraft:wolf", 12.5, 64, 12.5)
	zombie := srv.SpawnMob("minecraft:zombie", 16.5, 64, 16.5)
	for _, id := range []int32{tamed, wild, zombie} {
		srv.SetMobNoAI(id)
	}
	srv.TameMobFor(tamed, "Testificate")
	srv.SetMobTargetPlayer(zombie, "Testificate")
	c.Settle()

	say := func(who any) []byte { return sayPayloadForTest(who, "x") }
	mobText := func(id int32, typ, key string) protocol.Text {
		raw, _ := srv.MobUUID(id)
		return servertest.EntityDisplayComponent(typ, key, uuid.MustParse(raw))
	}
	expectSay := func(want []byte) {
		t.Helper()
		if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, want) {
			t.Fatalf("said % X, want % X", got, want)
		}
	}
	expectSilence := func(command string) {
		t.Helper()
		c.ChatCommand(command)
		c.ChatCommand("say x")
		expectSay(say("Testificate"))
	}

	c.ChatCommand("ride @s mount @e[type=minecraft:pig,limit=1]")
	c.Settle()
	pig := mobText(pigID, "minecraft:pig", "entity.minecraft.pig")
	c.ChatCommand("execute on vehicle run say x")
	expectSay(say(pig))
	c.ChatCommand("execute as @e[type=minecraft:pig,limit=1] on passengers run say x")
	expectSay(say("Testificate"))
	c.ChatCommand("execute as @e[type=minecraft:pig,limit=1] on controller run say x")
	expectSay(say("Testificate"))
	expectSilence("execute as @e[type=minecraft:pig,limit=1] on owner run say x")

	c.ChatCommand("execute as @e[type=minecraft:wolf,sort=nearest,limit=1,x=8,y=64,z=8] on owner run say x")
	expectSay(say("Testificate"))
	expectSilence("execute as @e[type=minecraft:wolf,sort=furthest,limit=1,x=8,y=64,z=8] on owner run say x")

	c.ChatCommand("execute as @e[type=minecraft:zombie] on target run say x")
	expectSay(say("Testificate"))

	_ = srv.ShootPlayerArrow("Testificate", 0.5, 70, 0.5, 0, 0, 0)
	c.ChatCommand("execute as @e[type=minecraft:arrow] on origin run say x")
	if got := c.AwaitPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, say("Testificate")) {
		t.Fatalf("the arrow's origin said % X, want the shooter", got)
	}

	srv.SpawnPlayerTNT("Testificate", 0.5, 90, 0.5, 400)
	c.ChatCommand("execute as @e[type=minecraft:tnt] on origin run say x")
	if got := c.AwaitPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, say("Testificate")) {
		t.Fatalf("the primed TNT's origin said % X, want the igniter", got)
	}
}

func TestExecuteOnResolvesInteractionBoatFangsAndCushion(t *testing.T) {
	t.Parallel()
	srv, attacker, user, _ := startExecuteWorldForTwo(t, "Attacker", "User")
	servertest.HoldTicks(t, srv)

	attacker.ChatCommand("tp @s 0.5 64 0.5")
	attacker.ChatCommand("tp User 0.5 64 2.5")
	attacker.ChatCommand(`summon minecraft:interaction 0.5 64 1.5 {width:1f,height:2f}`)
	attacker.Settle()
	id := srv.FixtureIDForTest("minecraft:interaction")
	if id == 0 {
		t.Fatal("the summon left no interaction")
	}
	attacker.Attack(id)
	user.UseOn(id)
	attacker.Settle()

	expectSay := func(command, who string) {
		t.Helper()
		attacker.ChatCommand(command)
		if got := attacker.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest(who, "x")) {
			t.Fatalf("%s said % X, want %s", command, got, who)
		}
	}
	expectSay("execute as @e[type=interaction,limit=1] on attacker run say x", "Attacker")
	expectSay("execute as @e[type=interaction,limit=1] on target run say x", "User")

	boat := srv.SpawnBoat(1.5, 64, 0.5, "minecraft:oak_boat")
	srv.GiveSlot("Attacker", player.HotbarSlot, protocol.ItemStack{ItemID: int32(registry.ItemLead), Count: 1})
	attacker.UseOn(boat)
	attacker.Settle()
	if holder, ok := srv.BoatLeashHolder(boat); !ok || holder != attacker.PlayerEntityID {
		t.Fatalf("boat leash holder = %d, %v, want the player %d", holder, ok, attacker.PlayerEntityID)
	}
	expectSay("execute as @e[type=oak_boat,limit=1] on leasher run say x", "Attacker")

	owner := nbt.Stringify(nbt.Compound{
		"Owner":  nbt.UUIDToIntArray(protocol.OfflineUUID("Attacker")),
		"Warmup": nbt.Int(1000),
	})
	attacker.ChatCommand("summon minecraft:evoker_fangs 4.5 64 4.5 " + owner)
	attacker.Settle()
	expectSay("execute as @e[type=evoker_fangs,limit=1] on origin run say x", "Attacker")

	attacker.ChatCommand("summon minecraft:cushion 4.5 64 2.5")
	attacker.ChatCommand("ride @s mount @e[type=cushion,limit=1]")
	attacker.Settle()
	expectSay("execute as @e[type=cushion,limit=1] on passengers run say x", "Attacker")
}
