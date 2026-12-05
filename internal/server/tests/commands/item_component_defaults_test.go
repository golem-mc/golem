package commands

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestItemPrototypeComponentsLeaveNoPatch(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelType = "minecraft:flat"
	srv, _ := servertest.Join(t, cfg, "Testificate")
	servertest.HoldTicks(t, srv)

	run := func(t *testing.T, line, key string) string {
		t.Helper()
		out := srv.RunRconLine(line)
		if len(out) != 1 {
			t.Fatalf("%s: got %d replies, want one", line, len(out))
		}
		if out[0].Translate != key {
			t.Fatalf("%s: got %s, want %s", line, out[0].Plain(), key)
		}
		if args := out[0].With; len(args) > 0 {
			return args[len(args)-1].Plain()
		}
		return ""
	}
	const chest = "4 -60 4"
	const replace = "item replace block " + chest + " container.0 with "
	const read = "data get block " + chest + " Items"
	const setKey = "commands.item.block.replace.success.known_item"
	run(t, "setblock "+chest+" chest", "commands.setblock.success")
	for _, tc := range []struct {
		name, item, patch, saved string
	}{
		{name: "standing statue", item: "copper_golem_statue", patch: `block_state={copper_golem_pose:"standing"}`},
		{"sitting statue", "copper_golem_statue", `block_state={copper_golem_pose:"sitting"}`, `"minecraft:block_state": {copper_golem_pose: "sitting"}`},
		{name: "full light", item: "light", patch: `block_state={level:"15"}`},
		{"dim light", "light", `block_state={level:"7"}`, `"minecraft:block_state": {level: "7"}`},
		{"empty light state", "light", `block_state={}`, `"minecraft:block_state": {}`},
		{name: "lore", item: "stone", patch: "lore=[]"},
		{name: "attributes", item: "stone", patch: "attribute_modifiers=[]"},
		{name: "tool attributes", item: "diamond_pickaxe", patch: `attribute_modifiers=[{type:"attack_damage",amount:4,id:"base_attack_damage",operation:"add_value",slot:"mainhand"},{type:"attack_speed",amount:-2.799999952316284d,id:"base_attack_speed",operation:"add_value",slot:"mainhand"}]`},
		{"empty tool attributes", "diamond_pickaxe", "attribute_modifiers=[]", `"minecraft:attribute_modifiers": []`},
		{name: "use effects", item: "stone", patch: "use_effects={can_sprint:false,interact_vibrations:true,speed_multiplier:0.2f}"},
		{name: "spear use effects", item: "wooden_spear", patch: "use_effects={can_sprint:true,interact_vibrations:false,speed_multiplier:1}"},
		{name: "entity data", item: "pig_spawn_egg", patch: `entity_data={id:"pig"}`},
		{name: "bucket data", item: "axolotl_bucket", patch: "bucket_entity_data={}"},
		{name: "empty box", item: "shulker_box", patch: "container=[]"},
		{"empty stone container", "stone", "container=[]", `"minecraft:container": []`},
		{name: "bees", item: "beehive", patch: "bees=[]"},
		{name: "consumable", item: "suspicious_stew", patch: "consumable={}"},
		{name: "honey consumable", item: "honey_bottle", patch: `consumable={animation:"drink",consume_seconds:2,has_consume_particles:false,on_consume_effects:[{type:"remove_effects",effects:["poison"]}],sound:"item.honey_bottle.drink"}`},
		{name: "glider", item: "elytra", patch: "glider={}"},
		{"added glider", "stone", "glider={}", `"minecraft:glider": {}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run(t, replace+tc.item+"["+tc.patch+"]", setKey)
			want := `[{count: 1, Slot: 0b, id: "minecraft:` + tc.item + `"}]`
			if tc.saved != "" {
				want = "[{components: {" + tc.saved + "}, " + want[2:]
			}
			if got := run(t, read, "commands.data.block.query"); got != want {
				t.Errorf("Items = %s, want %s", got, want)
			}
		})
	}

	t.Run("silk touch", func(t *testing.T) {
		run(t, "setblock 5 -60 4 beehive[honey_level=0]", "commands.setblock.success")
		run(t, replace+"beehive", setKey)
		run(t, "loot insert "+chest+" mine 5 -60 4 diamond_pickaxe[enchantments={silk_touch:1}]", "commands.drop.success.single_with_table")
		if got, want := run(t, read, "commands.data.block.query"), `[{count: 2, Slot: 0b, id: "minecraft:beehive"}]`; got != want {
			t.Errorf("Items = %s, want %s", got, want)
		}
	})

	t.Run("statue drop", func(t *testing.T) {
		run(t, "setblock 6 -60 4 copper_golem_statue[copper_golem_pose=standing]", "commands.setblock.success")
		run(t, "setblock 6 -60 4 air destroy", "commands.setblock.success")
		got := run(t, "data get entity @e[type=item,limit=1] Item", "commands.data.entity.query")
		if want := `{count: 1, id: "minecraft:copper_golem_statue"}`; got != want {
			t.Errorf("Item = %s, want %s", got, want)
		}
	})

	t.Run("stored stack", func(t *testing.T) {
		run(t, `summon item 7 -60 4 {Tags:["prototype"],Item:{id:"minecraft:copper_golem_statue",components:{"minecraft:block_state":{copper_golem_pose:"standing"}}}}`, "commands.summon.success")
		got := run(t, "data get entity @e[type=item,tag=prototype,limit=1] Item", "commands.data.entity.query")
		if want := `{count: 1, id: "minecraft:copper_golem_statue"}`; got != want {
			t.Errorf("Item = %s, want %s", got, want)
		}
	})

	t.Run("item predicate", func(t *testing.T) {
		run(t, "give Testificate stone", "commands.give.success.single")
		run(t, "clear Testificate stone[lore=[]] 0", "commands.clear.test.single")
	})
}
