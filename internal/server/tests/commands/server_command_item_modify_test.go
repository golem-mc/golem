package commands

import (
	"bytes"
	"fmt"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"slices"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/registry"
)

func dialItemBarrel(t *testing.T) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := servertest.Dial(t, servertest.ItemCreativeConfig(), servertest.OpsListing(t, "Testificate"))
	c.Login("Testificate")
	c.Configure()
	c.SpawnedAt()
	c.SkipJoin()
	c.ChatCommand("setblock 2 64 3 minecraft:barrel")
	barrel, ok := registry.FindState("minecraft:barrel", nil)
	if !ok {
		t.Fatal("the registry has no barrel")
	}
	servertest.AwaitBlockUpdate(t, c, 2, 64, 3, barrel)
	servertest.DrainBlockUpdates(t, c, 8)
	return srv, c
}

func awaitBarrelSlot(t *testing.T, srv *server.Server, slot int, what string, ok func(protocol.ItemStack) bool) {
	t.Helper()
	servertest.UntilTicks(t, srv, 200, fmt.Sprintf("barrel slot %d, want %s", slot, what),
		func() bool { return ok(srv.InventoryAt(2, 64, 3)[slot]) })
}

func TestItemModifyBlock(t *testing.T) {
	t.Parallel()
	srv, c := dialItemBarrel(t)
	sword := servertest.MustItem("minecraft:diamond_sword")
	stone := servertest.MustItem("minecraft:stone")

	c.ChatCommand("item replace block 2 64 3 container.0 with minecraft:diamond_sword[enchantments={sharpness:2}]")
	awaitBarrelSlot(t, srv, 0, "a diamond sword", func(s protocol.ItemStack) bool { return s.ItemID == sword })

	c.ChatCommand(`item modify block 2 64 3 container.0 {type:"minecraft:set_damage",damage:0.5}`)
	awaitBarrelSlot(t, srv, 0, "damage 780", func(s protocol.ItemStack) bool { return s.Damage == 780 })

	c.ChatCommand(`item modify block 2 64 3 container.0 {type:"set_enchantments",enchantments:{sharpness:3},add:true}`)
	awaitBarrelSlot(t, srv, 0, "sharpness 5", func(s protocol.ItemStack) bool { return s.Enchantments[servertest.SharpnessID(t)] == 5 })

	c.ChatCommand(`item modify block 2 64 3 container.0 {type:"set_name",name:"Hi"}`)
	awaitBarrelSlot(t, srv, 0, "the custom name Hi", func(s protocol.ItemStack) bool {
		return s.CustomName != nil && s.CustomName.Text == "Hi"
	})
	c.ChatCommand(`item modify block 2 64 3 container.0 {type:"set_components", components:{"minecraft:damage":5,"!minecraft:custom_name":{}}}`)
	awaitBarrelSlot(t, srv, 0, "damage 5 and no name", func(s protocol.ItemStack) bool {
		return s.Damage == 5 && s.CustomName == nil
	})

	c.ChatCommand("item replace block 2 64 3 container.1 with minecraft:stone 3")
	awaitBarrelSlot(t, srv, 1, "three stone", func(s protocol.ItemStack) bool { return s.ItemID == stone && s.Count == 3 })
	c.ChatCommand("item modify block 2 64 3 container.1 []")
	servertest.ExpectFeedbackSoon(t, c, nil, itemBlockModifyKey, servertest.ItemNumber(1),
		servertest.ItemNumber(2), servertest.ItemNumber(64), servertest.ItemNumber(3))
	c.ChatCommand(`item modify block 2 64 3 container.1 [{type:"set_count",count:100}]`)
	awaitBarrelSlot(t, srv, 1, "64 stone", func(s protocol.ItemStack) bool { return s.ItemID == stone && s.Count == 64 })
	c.ChatCommand(`item modify block 2 64 3 container.1 {type:"set_count",count:-3}`)
	awaitBarrelSlot(t, srv, 1, "nothing", protocol.ItemStack.Empty)

	c.ChatCommand(`item modify block 2 64 3 container.5 [{type:"set_item",item:"diamond"},{type:"set_count",count:5}]`)
	awaitItemFailure(t, c, itemTargetNoSlotKey, protocol.Text{Text: "container.5"})
	if got := srv.InventoryAt(2, 64, 3)[5]; !got.Empty() {
		t.Errorf("barrel slot 5 = %+v, want the empty slot left empty", got)
	}

	c.ChatCommand(`item modify block 2 64 3 container.27 {type:"discard"}`)
	awaitItemFailure(t, c, itemTargetNoSlotKey, protocol.Text{Text: "container.27"})
	c.ChatCommand(`item modify block 3 64 4 container.0 {type:"discard"}`)
	awaitItemFailure(t, c, itemTargetNoContainerKey, servertest.ItemNumber(3), servertest.ItemNumber(64), servertest.ItemNumber(4))
	c.ChatCommand("item replace block 2 64 3 container.2 with minecraft:firework_rocket")
	c.ChatCommand(`item modify block 2 64 3 container.2 {type:"set_fireworks",flight_duration:2,explosions:{values:[{shape:"star",colors:[I;255]}],mode:"replace_all"}}`)
	awaitBarrelSlot(t, srv, 2, "star explosion with colour 255", func(s protocol.ItemStack) bool {
		flight, explosions, ok := s.FireworksComponentOf()
		return ok && flight == 2 && len(explosions) == 1 && slices.Equal(explosions[0].Colors, []int32{255})
	})
	c.ChatCommand("item replace block 2 64 3 container.3 with minecraft:firework_star")
	c.ChatCommand(`item modify block 2 64 3 container.3 {type:"set_firework_explosion",shape:"burst",colors:[I;16711680],trail:true}`)
	awaitBarrelSlot(t, srv, 3, "burst explosion with colour 16711680", func(s protocol.ItemStack) bool {
		e, ok := s.FireworkExplosionOf()
		return ok && e.Trail && slices.Equal(e.Colors, []int32{16711680})
	})
	c.Disconnect()
}

func TestItemModifyEntity(t *testing.T) {
	t.Parallel()
	_, c := dialItem(t, "Testificate")
	stone := servertest.MustItem("minecraft:stone")

	c.ChatCommand("item replace entity @s weapon.mainhand with minecraft:stone 3")
	servertest.AwaitSlotUpdates(t, c, 1)
	c.ChatCommand(`item modify entity @s weapon.mainhand {type:"set_count",count:2,add:true}`)
	updates, chats := servertest.AwaitSlotUpdates(t, c, 1)
	if updates[0].Slot != 36 || updates[0].Stack.ItemID != stone || updates[0].Stack.Count != 5 {
		t.Errorf("main hand update = %+v, want five stone in slot 36", updates[0])
	}
	servertest.ExpectFeedbackSoon(t, c, chats, itemEntitySingleModifyKey, servertest.ItemNumber(1),
		servertest.PlayerDisplayComponent("Testificate"))

	c.ChatCommand(`item modify entity @s mob.inventory.0 {type:"set_count",count:2}`)
	awaitItemFailure(t, c, itemTargetNoSlotKey, protocol.Text{Text: "mob.inventory.0"})
	c.Disconnect()
}

func TestItemModifierRefusals(t *testing.T) {
	t.Parallel()
	_, c := dialItem(t, "Testificate")

	for _, tc := range []struct {
		name     string
		modifier string
		message  string
	}{
		{"an unknown function type",
			`{type:"minecraft:nope"}`,
			`Failed to parse either. First: Unknown registry key in ResourceKey[minecraft:root / minecraft:loot_function_type]: minecraft:nope; Second: Failed to parse either. First: Not a string; Second: Failed to parse either. First: Not a list: {type:"minecraft:nope"}; Second: Unknown registry key in ResourceKey[minecraft:root / minecraft:loot_function_type]: minecraft:nope`},
		{"a function without its required field",
			`{type:"set_count"}`,
			`Failed to parse either. First: No key count in MapLike[{type:"set_count"}]; Second: Failed to parse either. First: Not a string; Second: Failed to parse either. First: Not a list: {type:"set_count"}; Second: No key count in MapLike[{type:"set_count"}]`},
		{"a compound without a function",
			`{}`,
			`Failed to parse either. First: No key type in MapLike[{}]; Second: Failed to parse either. First: Not a string; Second: Failed to parse either. First: Not a list: {}; Second: No key type in MapLike[{}]`},
		{"a list element naming no modifier",
			`[{type:"discard"},"x"]`,
			`Failed to get element minecraft:x from registry minecraft:item_modifier`},
		{"a function type that is not a string",
			`{type:5}`,
			`Failed to parse either. First: Not a string; Second: Failed to parse either. First: Not a string; Second: Failed to parse either. First: Not a list: {type:5}; Second: Not a string`},
		{"a list element without a function",
			`[{}]`,
			`No key type in MapLike[{}]`},
		{"a list element with a non-string function",
			`[{type:5}]`,
			`Not a string`},
		{"a list element of an unknown type",
			`[{type:"nope"}]`,
			`Unknown registry key in ResourceKey[minecraft:root / minecraft:loot_function_type]: minecraft:nope`},
		{"a list element without its required field",
			`[{type:"set_count"}]`,
			`No key count in MapLike[{type:"set_count"}]`},
		{"a list element with a component that does not decode",
			`[{type:"set_components",components:{"minecraft:max_stack_size":"x"}}]`,
			`Failed to parse component minecraft:max_stack_size: "x"`},
		{"a list element with an unknown component",
			`[{type:"set_components",components:{"minecraft:nope":1}}]`,
			`Unknown registry key in ResourceKey[minecraft:root / minecraft:data_component_type]: minecraft:nope`},
		{"a string",
			`"abc"`,
			`Failed to parse either. First: Not a map: "abc"; Second: Not a list: "abc"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := "item modify entity @s weapon.mainhand " + tc.modifier
			c.ChatCommand(command)
			c.ExpectCommandError(
				servertest.CommandErrorMessageForTest("argument.resource_or_id.failed_to_parse", tc.message),
				servertest.CommandErrorContextForTest(command, strings.LastIndex(command, tc.modifier)+len(tc.modifier)))
		})
	}
	c.Disconnect()
}

func TestItemModifyComponentFunctions(t *testing.T) {
	t.Parallel()
	srv, c := dialItemBarrel(t)

	c.ChatCommand("item replace block 2 64 3 container.0 with minecraft:diamond_sword")
	awaitBarrelSlot(t, srv, 0, "a diamond sword", func(s protocol.ItemStack) bool { return s.Count == 1 })

	c.ChatCommand(`item modify block 2 64 3 container.0 {type:"set_lore",lore:["one"],mode:"append",zz:1}`)
	awaitBarrelSlot(t, srv, 0, "one lore line", func(s protocol.ItemStack) bool {
		lore := s.LoreOf()
		return len(lore) == 1 && lore[0].Text == "one"
	})
	c.ChatCommand(`item modify block 2 64 3 container.0 {type:"set_lore",lore:["zero"],mode:"insert",offset:0}`)
	awaitBarrelSlot(t, srv, 0, "zero then one", func(s protocol.ItemStack) bool {
		lore := s.LoreOf()
		return len(lore) == 2 && lore[0].Text == "zero" && lore[1].Text == "one"
	})
	c.ChatCommand(`item modify block 2 64 3 container.0 {type:"set_custom_data",tag:"{a:1}"}`)
	awaitBarrelSlot(t, srv, 0, "custom data a:1", func(s protocol.ItemStack) bool {
		a, ok := s.CustomData()["a"]
		return ok && a == nbt.Int(1)
	})
	c.ChatCommand(`item modify block 2 64 3 container.0 {type:"set_custom_data",tag:"{b:2}"}`)
	awaitBarrelSlot(t, srv, 0, "custom data a:1,b:2", func(s protocol.ItemStack) bool { return len(s.CustomData()) == 2 })
	c.ChatCommand(`item modify block 2 64 3 container.0 {type:"set_custom_data",tag:{c:[I;1,2]}}`)
	awaitBarrelSlot(t, srv, 0, "custom data c int array", func(s protocol.ItemStack) bool {
		c, ok := s.CustomData()["c"].(nbt.IntArray)
		return ok && len(c) == 2 && c[1] == 2
	})

	c.ChatCommand(`item modify block 2 64 3 container.0 {type:"toggle_tooltips",toggles:{"minecraft:enchantments":false}}`)
	awaitBarrelSlot(t, srv, 0, "enchantments hidden", func(s protocol.ItemStack) bool {
		_, hidden := s.HiddenTooltipOf()
		return slices.Contains(hidden, protocol.DataComponentEnchantments)
	})
	c.ChatCommand(`item modify block 2 64 3 container.0 {type:"toggle_tooltips",toggles:{"minecraft:enchantments":true}}`)
	awaitBarrelSlot(t, srv, 0, "enchantments shown", func(s protocol.ItemStack) bool {
		_, hidden := s.HiddenTooltipOf()
		return !slices.Contains(hidden, protocol.DataComponentEnchantments)
	})

	c.ChatCommand(`item modify block 2 64 3 container.0 {type:"set_attributes",modifiers:[{id:"a:b",attribute:"minecraft:attack_damage",operation:"add_value",amount:2,slot:"mainhand"}]}`)
	awaitBarrelSlot(t, srv, 0, "one attribute modifier", func(s protocol.ItemStack) bool {
		entries, ok := s.AttributeModifiersOf()
		return ok && len(entries) == 1 && entries[0].Amount == 2 && entries[0].ID == "a:b"
	})

	c.ChatCommand("item replace block 2 64 3 container.1 with minecraft:iron_sword")
	c.ChatCommand(`item modify block 2 64 3 container.1 {type:"set_attributes",replace:false,modifiers:[{attribute:"minecraft:attack_speed",id:"minecraft:zz",amount:1,operation:"add_multiplied_base",slot:"mainhand"}]}`)
	awaitBarrelSlot(t, srv, 1, "default modifiers then zz", func(s protocol.ItemStack) bool {
		entries, ok := s.AttributeModifiersOf()
		return ok && len(entries) == 3 && entries[0].ID == "minecraft:base_attack_damage" &&
			entries[1].ID == "minecraft:base_attack_speed" && entries[2].ID == "minecraft:zz"
	})
	c.Disconnect()
}

func TestItemModifySetNameLetsTheOuterStyleOverrideASingleSelector(t *testing.T) {
	t.Parallel()
	srv, c := dialItemBarrel(t)
	c.ChatCommand(`summon armor_stand 3.5 64 3.5 {Tags:["zq"],CustomName:{text:"Standy",color:"blue"}}`)
	c.Settle()
	c.ChatCommand("item replace block 2 64 3 container.0 with minecraft:stone")
	awaitBarrelSlot(t, srv, 0, "stone", func(s protocol.ItemStack) bool { return !s.Empty() })

	c.ChatCommand(`execute as @e[tag=zq] run item modify block 2 64 3 container.0 {type:"set_name",entity:"this",name:{selector:"@s",color:"red"}}`)
	awaitBarrelSlot(t, srv, 0, "the stand's name in red", func(s protocol.ItemStack) bool {
		return s.CustomName != nil && s.CustomName.Text == "Standy" && s.CustomName.Color == "red" && len(s.CustomName.Extra) == 0
	})
}

func TestItemModifySetNameDecodesFullComponent(t *testing.T) {
	t.Parallel()
	srv, c := dialItemBarrel(t)
	c.ChatCommand("scoreboard objectives add o dummy")
	c.ChatCommand("scoreboard players set fake o 7")
	c.ChatCommand(`data modify storage zz:s a set value "plain"`)
	c.ChatCommand(`data modify storage zz:s b set value {text:"x",color:"red"}`)
	c.ChatCommand("item replace block 2 64 3 container.0 with minecraft:diamond_sword")
	awaitBarrelSlot(t, srv, 0, "a diamond sword", func(s protocol.ItemStack) bool { return s.Count == 1 })

	for _, tc := range []struct {
		name string
		text string
		ok   func(protocol.Text) bool
	}{
		{"a fixed-name score", `{score:{name:"fake",objective:"o"}}`,
			func(n protocol.Text) bool { return n.Text == "7" }},
		{"storage nbt", `{nbt:"a",storage:"zz:s",interpret:true}`,
			func(n protocol.Text) bool { return n.Text == "plain" }},
		{"an outer colour over a styled result", `{nbt:"b",storage:"zz:s",interpret:true,color:"blue"}`,
			func(n protocol.Text) bool { return n.Text == "x" && n.Color == "blue" }},
		{"a hover event", `{text:"hv",hover_event:{action:"show_text",value:"h"}}`,
			func(n protocol.Text) bool { return n.Text == "hv" && n.HoverText != nil && n.HoverText.Text == "h" }},
		{"a click event", `{text:"ck",click_event:{action:"run_command",command:"say hi"}}`,
			func(n protocol.Text) bool { return n.Text == "ck" && n.ClickRun == "say hi" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.ChatCommand(`execute as @s run item modify block 2 64 3 container.0 {type:"set_name",target:"item_name",entity:"this",name:` + tc.text + `}`)
			awaitBarrelSlot(t, srv, 0, tc.name, func(s protocol.ItemStack) bool {
				n, ok := s.ItemNameOf()
				return ok && tc.ok(n)
			})
		})
	}

	c.ChatCommand(`item modify block 2 64 3 container.0 {type:"set_name",name:{text:"a",click_event:{action:"open_url",url:"ftp://x.y"}}}`)
	for packetID, data := range c.Stream() {
		if packetID == protocol.IDPlaySystemChat && bytes.Contains(data, []byte("Unsupported protocol")) {
			c.Disconnect()
			return
		}
	}
	t.Fatal("open_url with ftp:// was not refused")
}
