package commands

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"math"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func TestGiveCommandPutsItemsInTheInventory(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	diamond, ok := registry.ItemID("minecraft:diamond")
	if !ok {
		t.Fatal("the registry has no diamond")
	}

	c.ChatCommand("give @s minecraft:diamond 5")
	updates, chats := servertest.AwaitSlotUpdates(t, c, 1)
	if updates[0].Slot != 36 || updates[0].Stack.ItemID != diamond || updates[0].Stack.Count != 5 {
		t.Errorf("give slot update = %+v, want the hotbar holding five diamonds", updates[0])
	}
	five := int64(5)
	servertest.ExpectFeedbackSoon(t, c, chats, "commands.give.success.single",
		protocol.Text{Number: &five},
		protocol.Text{
			Translate: "chat.square_brackets",
			Color:     "white",
			With:      []protocol.Text{{Extra: []protocol.Text{{Translate: "item.minecraft.diamond"}}}},
			HoverItem: &protocol.HoverItem{ID: "minecraft:diamond", Count: 1},
		},
		servertest.PlayerDisplayComponent("Testificate"))

	c.ChatCommand("give @s minecraft:diamond 3")
	updates, _ = servertest.AwaitSlotUpdates(t, c, 1)
	if updates[0].Slot != 36 || updates[0].Stack.Count != 8 {
		t.Errorf("give slot update = %+v, want the same stack now holding eight", updates[0])
	}

	stone, ok := registry.ItemID("minecraft:stone")
	if !ok {
		t.Fatal("the registry has no stone")
	}
	c.ChatCommand("give @s stone")
	updates, _ = servertest.AwaitSlotUpdates(t, c, 1)
	if updates[0].Stack.ItemID != stone || updates[0].Stack.Count != 1 {
		t.Errorf("give slot update = %+v, want one stone", updates[0])
	}
	c.Disconnect()
}

func TestGiveTargets(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	_, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Alice"))

	alice := connect().Join("Alice")

	bob := connect().Join("Bob")
	alice.ExpectPlayerAdded("Bob")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Bob")

	apple, ok := registry.ItemID("minecraft:apple")
	if !ok {
		t.Fatal("the registry has no apple")
	}
	alice.ChatCommand("give Bob minecraft:apple 2")
	updates, _ := servertest.AwaitSlotUpdates(t, bob, 1)
	if updates[0].Stack.ItemID != apple || updates[0].Stack.Count != 2 {
		t.Errorf("give slot update = %+v, want Bob holding two apples", updates[0])
	}
	two := int64(2)
	servertest.AwaitCommandFeedbackText(t, alice, "commands.give.success.single",
		protocol.Text{Number: &two},
		protocol.Text{
			Translate: "chat.square_brackets",
			Color:     "white",
			With:      []protocol.Text{{Extra: []protocol.Text{{Translate: "item.minecraft.apple"}}}},
			HoverItem: &protocol.HoverItem{ID: "minecraft:apple", Count: 1},
		},
		servertest.PlayerDisplayComponent("Bob"))

	alice.Disconnect()
	bob.Disconnect()
}

func TestSetblockPlacesABlock(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	srv, c := servertest.Dial(t, cfg, servertest.OpsListing(t, "Testificate"))
	c.Login("Testificate")
	c.Configure()
	c.SpawnedAt() // (0.5, 64, 0.5) in the flat world
	c.SkipJoin()

	stone, ok := registry.FindState("minecraft:stone", nil)
	if !ok {
		t.Fatal("the registry has no stone")
	}
	c.ChatCommand("setblock 2 64 3 stone")
	servertest.AwaitBlockUpdate(t, c, 2, 64, 3, stone)
	if got := srv.BlockAt(2, 64, 3); got != stone {
		t.Errorf("block at (2, 64, 3) = %d, want %d (stone)", got, stone)
	}

	stairs, ok := registry.FindState("minecraft:oak_stairs", map[string]string{"facing": "east", "half": "top"})
	if !ok {
		t.Fatal("the registry has no oak stairs")
	}
	c.ChatCommand("setblock ~2 ~ ~ oak_stairs[facing=east,half=top]")
	servertest.AwaitBlockUpdate(t, c, 2, 64, 0, stairs)
	if got := srv.BlockAt(2, 64, 0); got != stairs {
		t.Errorf("block at (2, 64, 0) = %d, want %d (top-facing-east oak stairs)", got, stairs)
	}
	c.Disconnect()
}

func TestSetblockKeepSparesTheBlock(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	srv, c := servertest.Dial(t, cfg, servertest.OpsListing(t, "Testificate"))
	c.Login("Testificate")
	c.Configure()
	c.SpawnedAt() // (0.5, 64, 0.5) in the flat world
	c.SkipJoin()

	stone, ok := registry.FindState("minecraft:stone", nil)
	if !ok {
		t.Fatal("the registry has no stone")
	}
	dirt, ok := registry.FindState("minecraft:dirt", nil)
	if !ok {
		t.Fatal("the registry has no dirt")
	}

	c.ChatCommand("setblock 3 64 3 stone")
	servertest.AwaitBlockUpdate(t, c, 3, 64, 3, stone)

	c.ChatCommand("setblock 3 64 3 dirt keep")
	servertest.AwaitCommandFailure(t, c, "commands.setblock.failed")
	servertest.DrainBlockUpdates(t, c, 8)
	if got := srv.BlockAt(3, 64, 3); got != stone {
		t.Errorf("block at (3, 64, 3) = %d, want the stone the keep mode spared", got)
	}

	c.ChatCommand("setblock 3 64 3 dirt")
	servertest.AwaitBlockUpdate(t, c, 3, 64, 3, dirt)
	if got := srv.BlockAt(3, 64, 3); got != dirt {
		t.Errorf("block at (3, 64, 3) = %d, want %d (dirt)", got, dirt)
	}

	c.ChatCommand("setblock 3 64 3 dirt")
	servertest.AwaitCommandFailure(t, c, "commands.setblock.failed")
	c.Disconnect()
}

func TestGiveRefusesMalformedComponents(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	for _, tc := range []struct {
		name    string
		command string // the command text, without the leading slash
		key     string // the translation key the first message carries
		with    []string
		cursor  int // where the "<--[HERE]" marker points
	}{
		{"unknown component",
			"give @s diamond_sword[nonsense_component=5] 1",
			"arguments.item.component.unknown",
			[]string{"minecraft:nonsense_component"},
			strings.Index("give @s diamond_sword[nonsense_component=5] 1", "nonsense_component")},
		{"unknown enchantment",
			"give @s diamond_sword[enchantments={nope:5}]",
			"arguments.item.component.malformed",
			[]string{"minecraft:enchantments", "Failed to get element minecraft:nope missed input: {nope:5}"},
			strings.Index("give @s diamond_sword[enchantments={nope:5}]", "{nope:5}")},
		{"name that is no text",
			"give @s diamond_sword[custom_name=5]",
			"arguments.item.component.malformed",
			[]string{"minecraft:custom_name", "Failed to parse either. First: Failed to parse either. First: Not a string; Second: Not a list: 5; Second: Not a map: 5"},
			strings.Index("give @s diamond_sword[custom_name=5]", "custom_name=5") + len("custom_name=")},
		{"enchantment level over the top",
			"give @s diamond_sword[enchantments={\"minecraft:sharpness\":256}]",
			"arguments.item.component.malformed",
			[]string{"minecraft:enchantments", "Value 256 outside of range [1:255] missed input: {\"minecraft:sharpness\":256}"},
			strings.Index("give @s diamond_sword[enchantments={\"minecraft:sharpness\":256}]", "{\"minecraft:sharpness\":256}")},
		{"damage that is no number",
			"give @s diamond_sword[damage=abc]",
			"arguments.item.component.malformed",
			[]string{"minecraft:damage", "Not a number"},
			strings.Index("give @s diamond_sword[damage=abc]", "abc")},
		{"damage below zero",
			"give @s diamond_sword[damage=-1]",
			"arguments.item.component.malformed",
			[]string{"minecraft:damage", "Value must be non-negative: -1"},
			strings.Index("give @s diamond_sword[damage=-1]", "-1")},
		{"damage that is a string",
			`give @s diamond_sword[damage="a b"]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:damage", "Not a number"},
			strings.Index(`give @s diamond_sword[damage="a b"]`, `"a b"`)},
		{"damage that is a list",
			"give @s diamond_sword[damage=[1,2]]",
			"arguments.item.component.malformed",
			[]string{"minecraft:damage", "Not a number"},
			strings.Index("give @s diamond_sword[damage=[1,2]]", "[1,2]")},
		{"unbreakable that is no map",
			"give @s diamond_sword[unbreakable=5]",
			"arguments.item.component.malformed",
			[]string{"minecraft:unbreakable", "Not a map: 5"},
			strings.Index("give @s diamond_sword[unbreakable=5]", "5")},
		{"enchantments that are no map",
			"give @s diamond_sword[enchantments=5]",
			"arguments.item.component.malformed",
			[]string{"minecraft:enchantments", "Not a map: 5"},
			strings.Index("give @s diamond_sword[enchantments=5]", "5]")},
		{"enchantment level that is no number",
			"give @s diamond_sword[enchantments={sharpness:[]}]",
			"arguments.item.component.malformed",
			[]string{"minecraft:enchantments", "Not a number missed input: {sharpness:[]}"},
			strings.Index("give @s diamond_sword[enchantments={sharpness:[]}]", "{sharpness:[]}")},
		{"name that is a byte",
			"give @s diamond_sword[custom_name=5b]",
			"arguments.item.component.malformed",
			[]string{"minecraft:custom_name", "Failed to parse either. First: Failed to parse either. First: Not a string; Second: Not a list: 5b; Second: Not a map: 5b"},
			strings.Index("give @s diamond_sword[custom_name=5b]", "5b")},
		{"name that is a boolean",
			"give @s diamond_sword[custom_name=true]",
			"arguments.item.component.malformed",
			[]string{"minecraft:custom_name", "Failed to parse either. First: Failed to parse either. First: Not a string; Second: Not a list: 1b; Second: Not a map: 1b"},
			strings.Index("give @s diamond_sword[custom_name=true]", "true")},
		{"name that is an empty list",
			"give @s diamond_sword[custom_name=[]]",
			"arguments.item.component.malformed",
			[]string{"minecraft:custom_name", "Failed to parse either. First: Failed to parse either. First: Not a string; Second: List must have contents; Second: Not a map: []"},
			strings.Index("give @s diamond_sword[custom_name=[]]", "[]")},
		{"name that is an empty map",
			"give @s diamond_sword[custom_name={}]",
			"arguments.item.component.malformed",
			[]string{"minecraft:custom_name", "Failed to parse either. First: Failed to parse either. First: Not a string; Second: Not a list: {}; Second: No matching codec found"},
			strings.Index("give @s diamond_sword[custom_name={}]", "{}")},
		{"name whose text is no string",
			"give @s diamond_sword[custom_name={text:5}]",
			"arguments.item.component.malformed",
			[]string{"minecraft:custom_name", "Failed to parse either. First: Failed to parse either. First: Not a string; Second: Not a list: {text:5}; Second: No matching codec found"},
			strings.Index("give @s diamond_sword[custom_name={text:5}]", "{text:5}")},
		{"item name that is a byte",
			"give @s diamond_sword[item_name=5b]",
			"arguments.item.component.malformed",
			[]string{"minecraft:item_name", "Failed to parse either. First: Failed to parse either. First: Not a string; Second: Not a list: 5b; Second: Not a map: 5b"},
			strings.Index("give @s diamond_sword[item_name=5b]", "5b")},
		{"potion contents that is a number",
			"give @s potion[potion_contents=5]",
			"arguments.item.component.malformed",
			[]string{"minecraft:potion_contents", "Failed to parse either. First: Not a map: 5; Second: Not a string: 5"},
			strings.Index("give @s potion[potion_contents=5]", "5]")},
		{"damage past the int range",
			"give @s diamond_sword[damage=2147483648]",
			"argument.literal.incorrect",
			[]string{"."},
			strings.Index("give @s diamond_sword[damage=2147483648]", "2147483648") + len("2147483648")},
		{"profile name too long",
			`give @s player_head[minecraft:profile={name:"ThisNameIsWayTooLong"}]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:profile",
				`Failed to parse either. First: String "ThisNameIsWayTooLong" is too long: 20, expected range [0-16]; ` +
					`String "ThisNameIsWayTooLong" is too long: 20, expected range [0-16]; ` +
					`No key id in MapLike[{name:"ThisNameIsWayTooLong"}]; Second: Not a string`},
			strings.Index(`give @s player_head[minecraft:profile={name:"ThisNameIsWayTooLong"}]`, `{name:"ThisNameIsWayTooLong"}`)},
		{"profile name as a bare string too long",
			`give @s player_head[minecraft:profile="ThisNameIsWayTooLong"]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:profile",
				`Failed to parse either. First: Not a map: "ThisNameIsWayTooLong"; ` +
					`Second: String "ThisNameIsWayTooLong" is too long: 20, expected range [0-16]`},
			strings.Index(`give @s player_head[minecraft:profile="ThisNameIsWayTooLong"]`, `"ThisNameIsWayTooLong"`)},
		{"profile texture with a bad path",
			`give @s player_head[minecraft:profile={name:"Notch",texture:"Bad Id"}]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:profile",
				"Not a valid resource location: Bad Id " +
					"Non [a-z0-9/._-] character in path of location: minecraft:Bad Id"},
			strings.Index(`give @s player_head[minecraft:profile={name:"Notch",texture:"Bad Id"}]`, `{name:"Notch",texture:"Bad Id"}`)},
		{"profile model that is no model",
			`give @s player_head[minecraft:profile={name:"Notch",model:"foo"}]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:profile", "Unknown element name:foo"},
			strings.Index(`give @s player_head[minecraft:profile={name:"Notch",model:"foo"}]`, `{name:"Notch",model:"foo"}`)},
		{"note block sound that is no string",
			"give @s player_head[note_block_sound=5]",
			"arguments.item.component.malformed",
			[]string{"minecraft:note_block_sound", "Not a string"},
			strings.Index("give @s player_head[note_block_sound=5]", "5")},
		{"note block sound with a bad path",
			`give @s player_head[note_block_sound="minecraft:not a sound"]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:note_block_sound",
				"Not a valid resource location: minecraft:not a sound " +
					"Non [a-z0-9/._-] character in path of location: minecraft:not a sound"},
			strings.Index(`give @s player_head[note_block_sound="minecraft:not a sound"]`, `"minecraft:not a sound"`)},
		{"banner patterns that are no list",
			"give @s white_banner[banner_patterns=5]",
			"arguments.item.component.malformed",
			[]string{"minecraft:banner_patterns", "Not a list: 5"},
			strings.Index("give @s white_banner[banner_patterns=5]", "5")},
		{"banner pattern the registry lacks",
			`give @s white_banner[banner_patterns=[{pattern:"minecraft:nope",color:"red"}]]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:banner_patterns", "Failed to get element ResourceKey[minecraft:banner_pattern / minecraft:nope]"},
			strings.Index(`give @s white_banner[banner_patterns=[{pattern:"minecraft:nope",color:"red"}]]`, "[{pattern")},
		{"banner colour that is no colour",
			`give @s white_banner[banner_patterns=[{pattern:"minecraft:stripe_top",color:"nope"}]]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:banner_patterns", "Unknown element name:nope"},
			strings.Index(`give @s white_banner[banner_patterns=[{pattern:"minecraft:stripe_top",color:"nope"}]]`, "[{pattern")},
		{"banner layer with no colour",
			`give @s white_banner[banner_patterns=[{pattern:"minecraft:stripe_top"}]]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:banner_patterns", `No key color in MapLike[{pattern:"minecraft:stripe_top"}]`},
			strings.Index(`give @s white_banner[banner_patterns=[{pattern:"minecraft:stripe_top"}]]`, "[{pattern")},
		{"banner layer that is no map",
			"give @s white_banner[banner_patterns=[5]]",
			"arguments.item.component.malformed",
			[]string{"minecraft:banner_patterns", "Not a map: 5"},
			strings.Index("give @s white_banner[banner_patterns=[5]]", "[5")},
		{"banner inline pattern that is no map",
			`give @s white_banner[banner_patterns=[{pattern:5,color:"red"}]]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:banner_patterns", "Not a map: 5"},
			strings.Index(`give @s white_banner[banner_patterns=[{pattern:5,color:"red"}]]`, "[{pattern")},
		{"banner inline pattern with no asset",
			`give @s white_banner[banner_patterns=[{pattern:{translation_key:"k"},color:"red"}]]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:banner_patterns", `No key asset_id in MapLike[{translation_key:"k"}]`},
			strings.Index(`give @s white_banner[banner_patterns=[{pattern:{translation_key:"k"},color:"red"}]]`, "[{pattern")},
		{"banner inline asset with a bad path",
			`give @s white_banner[banner_patterns=[{pattern:{asset_id:"a b",translation_key:"k"},color:"red"}]]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:banner_patterns",
				"Not a valid resource location: a b " +
					"Non [a-z0-9/._-] character in path of location: minecraft:a b"},
			strings.Index(`give @s white_banner[banner_patterns=[{pattern:{asset_id:"a b",translation_key:"k"},color:"red"}]]`, "[{pattern")},
		{"bundle contents with air",
			`give @s bundle[bundle_contents=[{id:"minecraft:air",count:1}]]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:bundle_contents", "Failed to parse either. First: Item must not be minecraft:air; Second: Not a string"},
			strings.Index(`give @s bundle[bundle_contents=[{id:"minecraft:air",count:1}]]`, "[{id")},
		{"charged projectiles with air",
			`give @s crossbow[charged_projectiles=[{id:"minecraft:air"}]]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:charged_projectiles", "Failed to parse either. First: Item must not be minecraft:air; Second: Not a string"},
			strings.Index(`give @s crossbow[charged_projectiles=[{id:"minecraft:air"}]]`, "[{id")},
		{"container with air",
			`give @s chest[container=[{slot:0,item:{id:"minecraft:air",count:1}}]]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:container", "Failed to parse either. First: Item must not be minecraft:air; Second: Not a string"},
			strings.Index(`give @s chest[container=[{slot:0,item:{id:"minecraft:air",count:1}}]]`, "[{slot")},
		{"bundle contents with count zero",
			`give @s bundle[bundle_contents=[{id:"minecraft:stone",count:0}]]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:bundle_contents", "Value must be within range [1;99]: 0"},
			strings.Index(`give @s bundle[bundle_contents=[{id:"minecraft:stone",count:0}]]`, "[{id")},
		{"bundle contents with count over 99",
			`give @s bundle[bundle_contents=[{id:"minecraft:stone",count:100}]]`,
			"arguments.item.component.malformed",
			[]string{"minecraft:bundle_contents", "Value must be within range [1;99]: 100"},
			strings.Index(`give @s bundle[bundle_contents=[{id:"minecraft:stone",count:100}]]`, "[{id")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.ChatCommand(tc.command)
			c.ExpectCommandError(
				servertest.CommandErrorMessageForTest(tc.key, tc.with...),
				servertest.CommandErrorContextForTest(tc.command, tc.cursor))
		})
	}

	many := func(n int, elem string) string {
		return "[" + strings.TrimSuffix(strings.Repeat(elem+",", n), ",") + "]"
	}
	for _, tc := range []struct {
		name, item, component, value, message string
	}{
		{"lore too long", "stone", "lore", many(300, `"l"`), "List is too long: 300, expected range [0-256]"},
		{"fireworks explosions too long", "firework_rocket", "fireworks", "{explosions:" + many(300, `{shape:"star"}`) + "}", "List is too long: 300, expected range [0-256]"},
		{"container too long", "chest", "container", many(300, "{slot:0,item:{id:stone}}"), "List is too long: 300, expected range [0-256]"},
		{"max damage zero", "stone", "max_damage", "0", "Value must be positive: 0"},
		{"missing explicit storage source", "stone", "custom_name", `{nbt:"x",source:"storage",type:"nbt"}`,
			`Failed to parse either. First: Failed to parse either. First: Not a string; Second: Not a list: {nbt:"x",source:"storage",type:"nbt"}; Second: No key storage in MapLike[{nbt:"x",source:"storage",type:"nbt"}]`},
		{"missing explicit player object", "stone", "custom_name", `{object:"player",type:"object"}`,
			`Failed to parse either. First: Failed to parse either. First: Not a string; Second: Not a list: {object:"player",type:"object"}; Second: No key player in MapLike[{object:"player",type:"object"}]`},
		{"rarity unknown", "stone", "rarity", `"legend"`, "Unknown element name:legend"},
		{"food nutrition negative", "stone", "food", "{nutrition:-1,saturation:0}", "Value must be non-negative: -1"},
		{"consume seconds negative", "stone", "consumable", "{consume_seconds:-1}", "Value must be non-negative: -1.0"},
		{"ominous amplifier out of range", "ominous_bottle", "ominous_bottle_amplifier", "9", "Value must be within range [0;4]: 9"},
		{"trim material unknown", "diamond_chestplate", "trim", `{material:"minecraft:nope",pattern:"minecraft:coast"}`,
			"Failed to get element minecraft:nope from registry minecraft:trim_material"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := "give @s " + tc.item + "[" + tc.component + "=" + tc.value + "]"
			c.ChatCommand(command)
			c.ExpectCommandError(
				servertest.CommandErrorMessageForTest("arguments.item.component.malformed", "minecraft:"+tc.component, tc.message),
				servertest.CommandErrorContextForTest(command, strings.Index(command, "="+tc.value)+1))
		})
	}

	c.ChatCommand(`give @s potion[potion_contents={potion:"minecraft:water",custom_effects:[{id:"minecraft:speed",amplifier:300}]}]`)
	servertest.AwaitSlotUpdates(t, c, 1)
	c.ChatCommand("data get entity @s SelectedItem.components.\"minecraft:potion_contents\".custom_effects[0].amplifier")
	var line protocol.Text
	for range 3 {
		var ok bool
		line, ok = protocol.ReadText(protocol.NewReader(c.ExpectWithinTicks(srv, 3, protocol.IDPlaySystemChat)))
		if ok && line.Translate == "commands.data.entity.query" {
			break
		}
	}
	if line.Translate != "commands.data.entity.query" || len(line.With) != 2 || line.With[1].Plain() != "44b" {
		t.Errorf("amplifier data get = %+v, want 44b", line)
	}

	c.ChatCommand("give @s diamond_sword[repair_cost=1.5]")
	updates, _ := servertest.AwaitSlotUpdates(t, c, 1)
	sword, ok := registry.ItemID("minecraft:diamond_sword")
	if !ok {
		t.Fatal("the registry has no diamond sword")
	}
	if updates[0].Stack.ItemID != sword || updates[0].Stack.RepairCost != 1 {
		t.Errorf("give slot update = %+v, want a diamond sword costing one to repair", updates[0])
	}
	c.Disconnect()
}

func TestClearRefusesMalformedItemPredicates(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	for _, tc := range []struct {
		name    string
		command string
		key     string
		with    []string
		cursor  int
	}{
		{"sub-predicate that is no map",
			"clear @s stone[damage~1]",
			"arguments.item.predicate.malformed",
			[]string{"minecraft:damage", "Not a map: 1"},
			strings.Index("clear @s stone[damage~1]", "1]") + 1},
		{"count that is no range",
			"clear @s stone[count=abc]",
			"arguments.item.component.malformed",
			[]string{"minecraft:count", `Failed to parse either. First: Not a map: "abc"; Second: Not a number`},
			strings.Index("clear @s stone[count=abc]", "abc") + 3},
		{"count sub-predicate that is no range",
			"clear @s stone[count~abc]",
			"arguments.item.predicate.malformed",
			[]string{"minecraft:count", `Failed to parse either. First: Not a map: "abc"; Second: Not a number`},
			strings.Index("clear @s stone[count~abc]", "abc") + 3},
		{"enchantment predicate that is no list",
			"clear @s stone[enchantments~5]",
			"arguments.item.predicate.malformed",
			[]string{"minecraft:enchantments", "Not a list: 5"},
			strings.Index("clear @s stone[enchantments~5]", "5]") + 1},
		{"damage predicate field that is no bound",
			"clear @s stone[damage~{damage:abc}]",
			"arguments.item.predicate.malformed",
			[]string{"minecraft:damage", `Failed to parse either. First: Not a map: "abc"; Second: Not a number`},
			strings.Index("clear @s stone[damage~{damage:abc}]", "{damage:abc}") + len("{damage:abc}")},
		{"count map with a bad bound",
			"clear @s stone[count={min:abc}]",
			"arguments.item.component.malformed",
			[]string{"minecraft:count", "Not a number"},
			strings.Index("clear @s stone[count={min:abc}]", "{min:abc}") + len("{min:abc}")},
		{"count map with swapped bounds",
			"clear @s stone[count={min:5,max:1}]",
			"arguments.item.component.malformed",
			[]string{"minecraft:count", "Swapped bounds in range: Optional[5] is higher than Optional[1]"},
			strings.Index("clear @s stone[count={min:5,max:1}]", "{min:5,max:1}") + len("{min:5,max:1}")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.ChatCommand(tc.command)
			c.ExpectCommandError(
				servertest.CommandErrorMessageForTest(tc.key, tc.with...),
				servertest.CommandErrorContextForTest(tc.command, tc.cursor))
		})
	}
	c.Disconnect()
}

func TestClearMatchesPredicateValues(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	srv.GiveSlot("Testificate", player.HotbarSlot,
		protocol.ItemStack{ItemID: servertest.MustItem("minecraft:diamond_sword"), Count: 1, Damage: 5})

	c.ChatCommand("clear @s diamond_sword[damage=7]")
	servertest.AwaitCommandErrorText(t, c, "clear.failed.single", servertest.PlayerDisplayComponent("Testificate"))
	c.Settle()
	sword := srv.InventorySlot("Testificate", player.HotbarSlot)
	if sword.Empty() || sword.Damage != 5 {
		t.Errorf("the sword after the miss = %+v, want the worn five left", sword)
	}

	c.ChatCommand("clear @s diamond_sword[damage=5]")
	c.Settle()
	if got := srv.InventorySlot("Testificate", player.HotbarSlot); !got.Empty() {
		t.Errorf("the sword after the matching wear = %+v, want it cleared", got)
	}

	c.ChatCommand("give @s stone 3")
	servertest.AwaitSlotUpdates(t, c, 1)
	c.ChatCommand("clear @s stone[count=2]")
	servertest.AwaitCommandErrorText(t, c, "clear.failed.single", servertest.PlayerDisplayComponent("Testificate"))
	c.Settle()
	if got := srv.InventorySlot("Testificate", player.HotbarSlot); got.Count != 3 {
		t.Errorf("the stone after the count miss = %+v, want the three left", got)
	}
	c.Disconnect()
}

func TestGiveThrowsWhatDoesNotFitLikeADrop(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalConfig()

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	stone := protocol.ItemStack{ItemID: servertest.MustItem("minecraft:stone"), Count: 64}
	for slot := player.MainSlot; slot < player.OffHandSlot; slot++ {
		srv.GiveSlot("Testificate", slot, stone)
	}

	c.ChatCommand("give @s minecraft:dirt 1")
	item := c.ExpectDroppedItem()
	if item.Stack.ItemID != servertest.MustItem("minecraft:dirt") || item.Stack.Count != 1 {
		t.Fatalf("the leftover = %+v, want one dirt", item.Stack)
	}
	if math.Abs(item.X-0.5) > 1e-9 || math.Abs(item.Z-0.5) > 1e-9 {
		t.Errorf("the leftover stood at (%v, %v), want the thrower's own x and z", item.X, item.Z)
	}
	if want := 64 + 1.62 - entity.ThrowSpawnBelow; math.Abs(item.Y-want) > 1e-9 {
		t.Errorf("the leftover's feet at y=%v, want %v under the eyes", item.Y, want)
	}
	const nearEnough = 0.021
	if math.Abs(item.Vz-0.3) > nearEnough || math.Abs(item.Vx) > nearEnough {
		t.Errorf("the leftover's velocity = (%v, %v, %v), want the throw's 0.3 south", item.Vx, item.Vy, item.Vz)
	}
	if item.Vy <= 0 || item.Vy >= 0.2 {
		t.Errorf("the leftover's rise = %v, want the throw's tenth", item.Vy)
	}
	items := srv.ItemsInDimension(world.DimensionName)
	if len(items) != 1 || items[0].PickupDelay != 0 {
		t.Errorf("the leftover's pickup delay = %+v, want none", items)
	}
	c.Disconnect()
}

func TestGiveTooManyItemsIsAFailure(t *testing.T) {
	t.Parallel()
	srv, c := joinOpForStore(t)
	if got := storedSuccess(t, srv, c, "give @s minecraft:diamond_sword 32767"); got != "0" {
		t.Errorf("an over-cap give stored success %s, want 0", got)
	}
	if got := storedSuccess(t, srv, c, "give @s minecraft:diamond_sword 1"); got != "1" {
		t.Errorf("a one-sword give stored success %s, want 1", got)
	}
}

func TestExecuteItemsAndSlotsCommandTree(t *testing.T) {
	t.Parallel()
	_, c := servertest.Dial(t, servertest.ItemCreativeConfig(), servertest.OpsListing(t, "Testificate"))
	c.Login("Testificate")
	c.Configure()
	nodes := servertest.DecodeCommands(t, c.AwaitPlay(protocol.IDPlayCommands))
	c.SkipJoin()

	parsers := map[int32]string{6: "entity", 8: "block_pos", 15: "item_predicate", 57: "slot_source"}
	var execute int32 = -1
	for _, i := range nodes[0].Children {
		if nodes[i].Name == "execute" {
			execute = i
		}
	}
	if execute < 0 {
		t.Fatal("the tree has no execute")
	}
	var describe func(i int32, depth int) string
	describe = func(i int32, depth int) string {
		n := nodes[i]
		line := strings.Repeat(" ", depth) + n.Name
		if n.Typ == 2 {
			line += " <" + parsers[n.Parser] + ">"
		}
		if n.Executable {
			line += " exec"
		}
		if n.Redirect == execute {
			line += " ->execute"
		} else if n.Redirect >= 0 {
			line += " ->?"
		}
		line += "\n"
		for _, child := range n.Children {
			line += describe(child, depth+1)
		}
		return line
	}
	child := func(parent int32, name string) int32 {
		for _, i := range nodes[parent].Children {
			if nodes[i].Name == name {
				return i
			}
		}
		t.Fatalf("node %q has no child %q", nodes[parent].Name, name)
		return -1
	}
	want := map[string]string{
		"items": "items\n" +
			" entity\n  source <entity>\n   slots <slot_source>\n    item_predicate <item_predicate> exec ->execute\n" +
			" block\n  source <block_pos>\n   slots <slot_source>\n    item_predicate <item_predicate> exec ->execute\n",
		"slots": "slots\n" +
			" entity\n  source <entity>\n   slots <slot_source> exec ->execute\n" +
			" block\n  source <block_pos>\n   slots <slot_source> exec ->execute\n",
	}
	for _, mode := range []string{"if", "unless"} {
		for _, test := range []string{"items", "slots"} {
			if got := describe(child(child(execute, mode), test), 0); got != want[test] {
				t.Errorf("execute %s %s tree:\n%s\nwant:\n%s", mode, test, got, want[test])
			}
		}
	}
	c.Disconnect()
}

func TestGiveAirNamesItWithoutHover(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"
	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	c.ChatCommand("give @s air")
	one := int64(1)
	servertest.ExpectFeedbackSoon(t, c, nil, "commands.give.success.single",
		protocol.Text{Number: &one},
		protocol.Text{
			Translate: "chat.square_brackets",
			With:      []protocol.Text{{Extra: []protocol.Text{{Translate: "block.minecraft.air"}}}},
		},
		servertest.PlayerDisplayComponent("Testificate"))
	c.Disconnect()
}
