package commands

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/google/uuid"
)

// The tests here put the target selectors through the commands that act on
// what they name: a cow standing in the world is what no selector had to
// find before, and what /kill and /tp have to reach now.

func TestKillSelector(t *testing.T) {
	t.Parallel()
	type mob struct {
		kind string
		x, z float64
	}
	cowDisplay := func(t *testing.T, uuid string) protocol.Text {
		return servertest.EntityDisplayComponent("minecraft:cow", "entity.minecraft.cow", mustUUID(t, uuid))
	}
	two := int64(2)
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	for _, tc := range []struct {
		name    string
		runX    float64
		runZ    float64
		mobs    []mob
		command func(uuids []string) string
		key     string
		with    func(t *testing.T, uuids []string) []protocol.Text
		left    int
	}{
		{"named type", 12.5, 8.5, []mob{{"minecraft:cow", 10.5, 8.5}, {"minecraft:cow", 14.5, 8.5}, {"minecraft:pig", 16.5, 8.5}},
			func([]string) string { return "kill @e[type=cow]" },
			"commands.kill.success.multiple",
			func(*testing.T, []string) []protocol.Text { return []protocol.Text{{Number: &two}} }, 1},
		{"distance", 0.5, 0.5, []mob{{"minecraft:cow", 2.5, 0.5}, {"minecraft:cow", 20.5, 0.5}},
			func([]string) string { return "kill @e[type=!player,distance=..5]" },
			"commands.kill.success.single",
			func(t *testing.T, u []string) []protocol.Text { return []protocol.Text{cowDisplay(t, u[0])} }, 1},
		{"spaces in brackets", 12.5, 8.5, []mob{{"minecraft:pig", 10.5, 8.5}, {"minecraft:pig", 14.5, 8.5}},
			func([]string) string { return "kill @e[type=pig, limit=1]" }, "", nil, 1},
		{"uuid", 12.5, 8.5, []mob{{"minecraft:cow", 10.5, 8.5}},
			func(u []string) string { return "kill " + u[0] },
			"commands.kill.success.single",
			func(t *testing.T, u []string) []protocol.Text { return []protocol.Text{cowDisplay(t, u[0])} }, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.MoveToGround(tc.runX, 64, tc.runZ, true)
			c.Settle()

			var uuids []string
			for _, m := range tc.mobs {
				uuid, ok := srv.MobUUID(srv.SpawnMob(m.kind, m.x, 64, m.z))
				if !ok {
					t.Fatalf("the %s has no UUID to be named by", m.kind)
				}
				uuids = append(uuids, uuid)
			}

			c.ChatCommand(tc.command(uuids))
			if tc.key != "" {
				servertest.AwaitCommandFeedbackText(t, c, tc.key, tc.with(t, uuids)...)
			}

			servertest.UntilTicks(t, srv, 100, "condition", func() bool { return srv.MobCount() == tc.left })
			if got := srv.MobCount(); got != tc.left {
				t.Errorf("mobs standing after %q = %d, want %d", tc.command(uuids), got, tc.left)
			}

			c.ChatCommand("kill @e[type=!player]")
			servertest.UntilTicks(t, srv, 100, "condition", func() bool { return srv.MobCount() == 0 })
			c.Settle()
		})
	}
	c.Disconnect()
}

func TestExecuteEntitySelectorAcrossChunkBorder(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = config.MinDistance
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)

	for _, line := range []string{
		`summon item 15.5 80 0 {Item:{id:"minecraft:stone",count:1},PickupDelay:32767s}`,
		`summon item 16.0625 80 0 {Item:{id:"minecraft:stone",count:1},PickupDelay:32767s,Tags:["edge"]}`,
		`summon cow 15.75 80 0 {NoAI:1b}`,
	} {
		if out := srv.RunLine(line); len(out) != 1 || out[0].Translate != "commands.summon.success" {
			t.Fatalf("%s: %v", line, out)
		}
		c.ExpectPlay(protocol.IDPlaySystemChat) // Console feedback is copied to operators.
	}

	for _, tc := range []struct {
		query string
		count int64
	}{
		{"17 80 0 if entity @e[type=item,distance=..2]", 2},
		{"14.95 80 0 if entity @e[type=item,dx=0,tag=edge,limit=1]", 1},
		{"16.0 80 0 if entity @e[type=cow,dx=0]", 1},
	} {
		c.Run(t, tc.query, func(t *testing.T) {
			c.ChatCommand("execute positioned " + tc.query)
			c.ExpectCommandFeedbackText("commands.execute.conditional.pass_count", protocol.Text{Number: &tc.count})
		})
	}
	c.Disconnect()
}

// TestTeleportSelectorMovesTheNearestCow checks the limit and sort options
// on a command that moves what it names: of two cows at different
// distances, the nearest one is the one /tp carries, to where the runner
// stands, and the feedback names the cow by the display name the vanilla
// server shows for one.
func TestTeleportSelectorMovesTheNearestCow(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	c.MoveToGround(12.5, 64, 8.5, true)
	c.Settle()

	near := srv.SpawnMob("minecraft:cow", 10.5, 64, 8.5)
	far := srv.SpawnMob("minecraft:cow", 20.5, 64, 8.5)

	c.ChatCommand("tp @e[type=cow,limit=1,sort=nearest] ~ ~ ~")
	nearUUID, ok := srv.MobUUID(near)
	if !ok {
		t.Fatal("the near cow vanished before its teleport could be checked")
	}
	servertest.AwaitCommandFeedbackText(t, c, "commands.teleport.success.location.single",
		servertest.EntityDisplayComponent("minecraft:cow", "entity.minecraft.cow", mustUUID(t, nearUUID)),
		protocol.Text{Text: "12.500000"}, protocol.Text{Text: "64.000000"}, protocol.Text{Text: "8.500000"})

	x, y, z, ok := srv.MobPos(near)
	if !ok || x != 12.5 || y != 64 || z != 8.5 {
		t.Errorf("nearest cow after tp = (%v, %v, %v), %v, want (12.5, 64, 8.5)", x, y, z, ok)
	}
	x, y, z, ok = srv.MobPos(far)
	if !ok || x != 20.5 || y != 64 || z != 8.5 {
		t.Errorf("far cow after the nearest was taken = (%v, %v, %v), %v, want (20.5, 64, 8.5)", x, y, z, ok)
	}

	c.Disconnect()
}

func TestDroppedItemSelectorName(t *testing.T) {
	t.Parallel()
	const player = "Testificate"
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = config.MinDistance
	srv, c := servertest.Join(t, cfg, player, servertest.OpsListing(t, player))
	servertest.HoldTicks(t, srv)
	c.MoveToGround(8.5, 64, 8.5, true)
	c.Settle()

	for _, tc := range []struct {
		tag, id, components, entityName, name, match, miss string
	}{
		{tag: "steak_test", id: "cooked_beef", name: "Steak", match: "Steak", miss: `"Cooked Beef"`},
		{
			tag: "item_name", id: "cooked_beef", name: "Trail Steak", match: `"Trail Steak"`, miss: `"Anvil Steak"`,
			components: `,components:{"minecraft:item_name":{text:"Trail ",extra:[{translate:"item.minecraft.cooked_beef"}]},"minecraft:custom_name":"Anvil Steak"}`,
		},
		{
			tag: "entity_name", id: "cooked_beef", name: "Entity Steak", match: `"Entity Steak"`, miss: `"Trail Steak"`,
			components: `,components:{"minecraft:item_name":"Trail Steak"}`, entityName: `,CustomName:"Entity Steak"`,
		},
		{
			tag: "written_book", id: "written_book", name: "Written Book", match: `"Written Book"`, miss: `"Journal"`,
			components: `,components:{"minecraft:written_book_content":{title:"Journal",author:"Testificate"}}`,
		},
	} {
		checkName := func(display protocol.Text) {
			if display.Plain() != tc.name || display.HoverEntity == nil ||
				display.HoverEntity.ID != "minecraft:item" || display.HoverEntity.Name.Plain() != tc.name {
				t.Errorf("%s: display and show-entity hover = %+v, want both named %q", tc.tag, display, tc.name)
			}
		}
		id := "minecraft:" + tc.id
		c.ChatCommand(fmt.Sprintf(`summon item ~ ~1 ~3 {Item:{id:%q,count:1%s},PickupDelay:32767s,Tags:[%q]%s}`,
			id, tc.components, tc.tag, tc.entityName))
		line := servertest.FeedbackComponent(t, c)
		if line.Translate != "commands.summon.success" || len(line.With) != 1 {
			t.Fatalf("%s: summon feedback = %s", tc.tag, line.Plain())
		}
		checkName(line.With[0])

		query := fmt.Sprintf("data get entity @e[type=item,tag=%s,name=%%s,limit=1] Item.id", tc.tag)
		c.ChatCommand(fmt.Sprintf(query, tc.match))
		line = servertest.FeedbackComponent(t, c)
		if line.Translate != "commands.data.entity.query" || len(line.With) != 2 || line.With[1].Plain() != fmt.Sprintf("%q", id) {
			t.Errorf("%s matched feedback = %s, want Item.id %q", tc.tag, line.Plain(), id)
		} else {
			checkName(line.With[0])
		}

		c.ChatCommand(fmt.Sprintf(query, tc.miss))
		if data := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(data, servertest.CommandErrorMessageForTest("argument.entity.notfound.entity")) {
			line, _ = protocol.ReadText(protocol.NewReader(data))
			t.Errorf("%s rejected feedback = %s, want no entity found", tc.tag, line.Plain())
		}
	}
	c.Disconnect()
}

func TestBoatSelectorName(t *testing.T) {
	t.Parallel()
	const player = "Testificate"
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = config.MinDistance
	srv, c := servertest.Join(t, cfg, player, servertest.OpsListing(t, player))
	servertest.HoldTicks(t, srv)
	c.MoveToGround(8.5, 64, 8.5, true)
	c.Settle()

	for _, tc := range []struct {
		kind, nbt, name, wrongName string
	}{
		{kind: "oak_chest_boat", name: "Oak Boat with Chest", wrongName: "Oak Chest Boat"},
		{kind: "bamboo_chest_raft", name: "Bamboo Raft with Chest", wrongName: "Bamboo Chest Raft"},
		{kind: "oak_boat", nbt: ` {CustomName:"River Runner"}`, name: "River Runner", wrongName: "Oak Boat"},
	} {
		c.ChatCommand("summon " + tc.kind + " ~ ~1 ~3" + tc.nbt)
		line := servertest.FeedbackComponent(t, c)
		if line.Translate != "commands.summon.success" || len(line.With) != 1 || line.With[0].Plain() != tc.name {
			t.Fatalf("%s summon feedback = %q, want it to name %q", tc.kind, line.Plain(), tc.name)
		}

		c.ChatCommand(fmt.Sprintf("tag @e[type=%s,name=%q] add official", tc.kind, tc.name))
		line = servertest.FeedbackComponent(t, c)
		if line.Translate != "commands.tag.add.success.single" || len(line.With) != 2 || line.With[1].Plain() != tc.name {
			t.Errorf("%s tag add with name %q = %q, want success", tc.kind, tc.name, line.Plain())
		}

		c.ChatCommand(fmt.Sprintf("tag @e[type=%s,name=%q] add guessed", tc.kind, tc.wrongName))
		line = servertest.FeedbackComponent(t, c)
		if len(line.Extra) != 1 || line.Extra[0].Translate != "argument.entity.notfound.entity" {
			t.Errorf("%s tag add with name %q = %q, want no entity found", tc.kind, tc.wrongName, line.Plain())
		}

		c.ChatCommand(fmt.Sprintf("tag @e[type=%s] list", tc.kind))
		line = servertest.FeedbackComponent(t, c)
		if line.Translate != "commands.tag.list.single.success" || len(line.With) != 3 || line.With[2].Plain() != "official" {
			t.Errorf("%s tag list = %q, want only the official tag", tc.kind, line.Plain())
		}
	}
	c.Disconnect()
}

func TestProjectileAndFallingBlockSelectorNames(t *testing.T) {
	t.Parallel()
	const player = "Testificate"
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = config.MinDistance
	srv, c := servertest.Join(t, cfg, player, servertest.OpsListing(t, player))
	servertest.HoldTicks(t, srv)
	c.MoveToGround(8.5, 64, 8.5, true)
	c.Settle()

	for _, tc := range []struct {
		kind, nbt, name, wrongName string
	}{
		{kind: "egg", nbt: `{NoGravity:1b}`, name: "Thrown Egg", wrongName: "Egg"},
		{kind: "falling_block", nbt: `{NoGravity:1b,BlockState:{id:"minecraft:hay_block"}}`, name: "Falling Hay Bale", wrongName: "Falling Hay Block"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			c.ChatCommand(fmt.Sprintf("summon %s 8.5 65 11.5 %s", tc.kind, tc.nbt))
			line := servertest.FeedbackComponent(t, c)
			if line.Translate != "commands.summon.success" || len(line.With) != 1 || line.With[0].Plain() != tc.name {
				t.Fatalf("summon feedback = %q, want it to name %q", line.Plain(), tc.name)
			}

			wantPos := prettySNBT(t, `[8.5d,65d,11.5d]`).Plain()
			query := func(name string) protocol.Text {
				c.ChatCommand(fmt.Sprintf("data get entity @e[type=%s,name=%q,limit=1] Pos", tc.kind, name))
				return servertest.FeedbackComponent(t, c)
			}
			checkMatch := func(name string) {
				t.Helper()
				line := query(name)
				if line.Translate != "commands.data.entity.query" || len(line.With) != 2 || line.With[0].Plain() != name || line.With[1].Plain() != wantPos {
					t.Errorf("name %q query = %q, want position %s", name, line.Plain(), wantPos)
				}
			}
			checkMiss := func(name string) {
				t.Helper()
				line := query(name)
				if len(line.Extra) != 1 || line.Extra[0].Translate != "argument.entity.notfound.entity" {
					t.Errorf("name %q query = %q, want no entity found", name, line.Plain())
				}
			}

			checkMatch(tc.name)
			checkMiss(tc.wrongName)

			const customName = "Custom Name"
			c.ChatCommand(fmt.Sprintf("data merge entity @e[type=%s,limit=1] {CustomName:%q}", tc.kind, customName))
			if line := servertest.FeedbackComponent(t, c); line.Translate != "commands.data.entity.modified" {
				t.Fatalf("renaming feedback = %q, want success", line.Plain())
			}
			checkMatch(customName)
			checkMiss(tc.name)
		})
	}
	c.Disconnect()
}

func TestSelectorErrors(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	for _, tc := range []struct {
		command string
		key     string
		with    []string
		cursor  int
	}{
		{"kill @e[colour=red]", "argument.entity.options.unknown", []string{"colour"}, 8},
		{"gamemode creative @e[type=cow]", "argument.player.entities", nil, 0},
		{"kill @e[level=5..1]", "argument.range.swapped", nil, strings.Index("kill @e[level=5..1]", "=") + 1},
		{"kill @e[distance=5..1]", "argument.range.swapped", nil, strings.Index("kill @e[distance=5..1]", "=") + 1},
	} {
		c.ChatCommand(tc.command)
		c.ExpectCommandError(
			servertest.CommandErrorMessageForTest(tc.key, tc.with...),
			servertest.CommandErrorContextForTest(tc.command, tc.cursor))
	}

	c.Disconnect()
}

func TestExecuteAsArmorStandByUUID(t *testing.T) {
	t.Parallel()
	_, c := servertest.Join(t, servertest.BlockTestConfig(), "Keeper", servertest.OpsListing(t, "Keeper"))
	const id = "00000001-0000-0002-0000-000300000004"
	name := namedDisplay("minecraft:armor_stand", "Indexed", 4)
	c.ChatCommand(`summon armor_stand 3.5 64 0.5 {UUID:[I;1,2,3,4],CustomName:"Indexed",NoGravity:1b}`)
	servertest.AwaitCommandFeedbackText(t, c, "commands.summon.success", name)

	c.ChatCommand("execute as " + id + " run tag @s add indexed")
	servertest.AwaitCommandFeedbackText(t, c, "commands.tag.add.success.single", protocol.Text{Text: "indexed"}, name)
	c.ChatCommand("kill " + id)
	servertest.AwaitCommandFeedbackText(t, c, "commands.kill.success.single", name)
	c.ChatCommand("kill " + id)
	if got := c.ExpectSystemChatPastMobs(); !bytes.Equal(got, servertest.CommandErrorMessageForTest("argument.entity.notfound.entity")) {
		t.Errorf("kill after removal = % X, want no entity found", got)
	}
	c.Disconnect()
}

// TestTheRandomPlayerSelectorPicksByTheSeededShuffle checks @r: the pick
// goes through the source's Random, which is the level dice the server's
// root seed seeded, so the one seed picks the one player. Four players
// stand in the world and the runner kills @r; the feedback names the one
// the shuffle landed on, which the same seed lands the same every run, and
// which is nobody the unshuffled first candidate would have been.
func TestTheRandomPlayerSelectorPicksByTheSeededShuffle(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Ruler", "Alice", "Bob", "Charlie"))

	ruler := connect().Join("Ruler")

	alice := connect()
	alice.JoinAs("Alice")

	bob := connect()
	bob.JoinAs("Bob")

	charlie := connect()
	charlie.JoinAs("Charlie")

	// The joins' announcements reach the runner late, with no order the
	// reads could lean on; the feedback read steps over whatever of them
	// is still in flight.
	ruler.ChatCommand("kill @r")
	servertest.AwaitCommandFeedbackText(t, ruler, "commands.kill.success.single",
		servertest.PlayerDisplayComponent("Charlie"))

	for _, c := range []*servertest.Client{ruler, alice, bob, charlie} {
		c.Disconnect()
	}
}

// TestSelectorSuggestsTheRegistrysTypes checks the type option's values:
// inside the brackets the client is offered the entity types the registry
// holds and the tags it groups them by, replacing from after the = they are
// typed behind, and a value that is chosen hands the word back with the
// comma or bracket that may follow it.
func TestSelectorSuggestsTheRegistrysTypes(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	c.CommandSuggestion(1, "/kill @e[type=cow")
	id, start, length, matches := c.ExpectCommandSuggestions()
	if id != 1 {
		t.Errorf("suggestion id = %d, want 1", id)
	}
	if start != 17 {
		t.Errorf("start = %d, want 17", start)
	}
	if length != 0 {
		t.Errorf("length = %d, want 0", length)
	}
	if want := []string{",", "]"}; !servertest.EqualStrings(matches, want) {
		t.Errorf("after a whole type = %v, want %v", matches, want)
	}

	c.CommandSuggestion(2, "/kill @e[type=")
	_, _, _, matches = c.ExpectCommandSuggestions()
	var hasTag, hasNegated, hasPlain bool
	for _, match := range matches {
		switch match {
		case "#minecraft:frog_food":
			hasTag = true
		case "!minecraft:cow", "minecraft:cow":
			if match == "!minecraft:cow" {
				hasNegated = true
			} else {
				hasPlain = true
			}
		}
	}
	if !hasTag || !hasNegated || !hasPlain {
		t.Errorf("type values = %v, want tags, negated types and plain types among them", matches)
	}

	c.Disconnect()
}

func TestSelectorNBTAndPredicateFilters(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	asleep := srv.SpawnMob("minecraft:cow", 10.5, 64, 8.5)
	if !srv.SetMobNoAI(asleep) {
		t.Fatal("the sleeping cow could not be flagged")
	}

	pass := conditionalPassCountForTest(1)
	fail := servertest.CommandErrorMessageForTest("commands.execute.conditional.fail")
	for _, tc := range []struct {
		name    string
		command string
		want    []byte
	}{
		{"float Health", "execute if entity @e[type=minecraft:cow,nbt={Health:10f}]", pass},
		{"int Health", "execute if entity @e[type=minecraft:cow,nbt={Health:10}]", fail},
		{"trailing comma", "execute if entity @e[type=minecraft:cow,nbt={Health:10f,}]", pass},
		{"unknown predicate", "execute if entity @e[type=minecraft:cow,predicate=whatever:test]", fail},
		{"inverted unknown predicate", "execute if entity @e[type=minecraft:cow,predicate=!whatever:test]", fail},
		{"empty predicate id", "execute if entity @e[type=minecraft:cow,predicate=]", fail},
		{"repeated predicates", "kill @e[type=minecraft:cow,predicate=a,predicate=b]", servertest.CommandErrorMessageForTest("argument.entity.notfound.entity")},
		{"cow after the predicates", "execute if entity @e[type=minecraft:cow]", pass},
	} {
		c.ChatCommand(tc.command)
		if got := c.ExpectSystemChatPastMobs(); !bytes.Equal(got, tc.want) {
			t.Errorf("%s answered % X, want % X", tc.name, got, tc.want)
		}
	}

	c.Disconnect()
}

// TestSelectorNBTParseErrors checks the refusals the two new options make,
// with the key and the cursor each answer carries: the nbt rows were read off
// a vanilla server over the wire, answer for answer, and the predicate
// rows follow the identifier and valueless conventions the other options
// already read.
func TestSelectorNBTParseErrors(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	for _, tc := range []struct {
		name    string
		command string
		key     string
		with    []string
		cursor  int
	}{
		{"a value that is no compound", "kill @e[nbt=5]", "argument.nbt.expected.compound", nil,
			strings.Index("kill @e[nbt=5]", "]")},
		{"an inverted value that is no compound", "kill @e[nbt=!5]", "argument.nbt.expected.compound", nil,
			strings.Index("kill @e[nbt=!5]", "]")},
		{"a compound entry without its colon", "kill @e[nbt={a}]", "argument.literal.incorrect", []string{":"},
			strings.Index("kill @e[nbt={a}]", "}")},
		{"a compound that spells no value", "kill @e[nbt=]", "snbt.parser.expected_unquoted_string", nil,
			strings.Index("kill @e[nbt=]", "]")},
		{"a compound the option list runs on from", "kill @e[nbt={a:1}limit=1]", "argument.entity.options.unterminated", nil,
			strings.Index("kill @e[nbt={a:1}limit=1]", "limit")},
		{"a predicate with no value", "kill @e[predicate]", "argument.entity.options.valueless", []string{"predicate"},
			strings.Index("kill @e[predicate]", "predicate")},
		{"a predicate id that parses nowhere", "kill @e[predicate=a:b:c]", "argument.id.invalid", nil,
			strings.Index("kill @e[predicate=a:b:c]", "a:b:c")},
		// An uppercase letter is no identifier character, so the id reads
		// empty and the option list refuses the character it left behind.
		{"a predicate whose id reads empty", "kill @e[predicate=Foo]", "argument.entity.options.unterminated", nil,
			strings.Index("kill @e[predicate=Foo]", "Foo")},
	} {
		c.ChatCommand(tc.command)
		c.ExpectCommandError(
			servertest.CommandErrorMessageForTest(tc.key, tc.with...),
			servertest.CommandErrorContextForTest(tc.command, tc.cursor))
	}

	c.Disconnect()
}

// mustUUID reads the UUID a mob's identity travels as, which the display
// component of the tests hangs its hover on.
func mustUUID(t *testing.T, text string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(text)
	if err != nil {
		t.Fatalf("a mob's UUID %q does not parse: %v", text, err)
	}
	return id
}

func TestSelectorRotationRanges(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		selector string
		yaw      float32
		matches  bool
	}{
		{"yaw wraps", "@a[y_rotation=170..-170]", 180, true},
		{"pitch open upper", "@a[x_rotation=10..]", 180, false},
		{"pitch open lower", "@a[x_rotation=..10]", 180, true},
		{"pitch wraps", "@a[x_rotation=10..-10]", 180, false},
		{"yaw open upper", "@a[y_rotation=10..]", 0, false},
		{"float endpoints", "@a[y_rotation=179.999999..179.999999]", 180, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, c := servertest.Join(t, servertest.MobTestConfig(), "Testificate", servertest.OpsListing(t, "Testificate"))
			c.SendRotation(tc.yaw, 0, true)
			c.ChatCommand("tag " + tc.selector + " add rot")
			if tc.matches {
				servertest.AwaitCommandFeedbackText(t, c, "commands.tag.add.success.single",
					protocol.Text{Text: "rot"}, servertest.PlayerDisplayComponent("Testificate"))
			} else {
				c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("argument.entity.notfound.entity"))
			}
			c.Disconnect()
		})
	}
}

// TestTagSelectorCountsTheTaggedBodies checks the tag option across a
// player, a fixture, a mob and an untagged item: a named tag, its inversion,
// the bare tag= that asks for no tags, its inversion and two options at once.
func TestTagSelectorCountsTheTaggedBodies(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	c.MoveToGround(12.5, 64, 8.5, true)
	c.Settle()

	c.ChatCommand("scoreboard objectives add x dummy")
	c.ChatCommand(`summon marker ~ ~ ~ {Tags:["a"]}`)
	c.ChatCommand(`summon cow ~-2 ~ ~ {Tags:["a","b"]}`)
	// Five blocks off and never picked up, so it stays the untagged body.
	c.ChatCommand(`summon item ~5 ~ ~ {Item:{id:"minecraft:stone",count:1},PickupDelay:32767s}`)
	c.ChatCommand("tag @s add a")
	cases := []struct {
		holder, selector string
		want             int32
	}{
		{"#a", "@e[tag=a]", 3},
		{"#b", "@e[tag=!a]", 1},
		{"#c", "@e[tag=]", 1},
		{"#d", "@e[tag=!]", 3},
		{"#e", "@e[tag=a,tag=!b]", 2},
	}
	for _, tc := range cases {
		c.ChatCommand("execute store result score " + tc.holder + " x if entity " + tc.selector)
	}
	servertest.UntilTicks(t, srv, 100, "every count stored", func() bool {
		_, ok := srv.ScoreOf("#e", "x")
		return ok
	})
	for _, tc := range cases {
		if got, ok := srv.ScoreOf(tc.holder, "x"); !ok || got != tc.want {
			t.Errorf("%s counted %d (stored %t), want %d", tc.selector, got, ok, tc.want)
		}
	}

	c.Disconnect()
}
