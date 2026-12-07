package commands

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestEmptyItemComponentsStayInThePatch(t *testing.T) {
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
	run(t, "setblock "+chest+" chest", "commands.setblock.success")
	for _, tc := range []struct{ patch, saved string }{
		{"custom_data={}", `"minecraft:custom_data": {}`},
		{"damage=0", `"minecraft:damage": 0`},
		{"stored_enchantments={}", `"minecraft:stored_enchantments": {}`},
		{"recipes=[]", `"minecraft:recipes": []`},
		{"banner_patterns=[]", `"minecraft:banner_patterns": []`},
		{"suspicious_stew_effects=[]", `"minecraft:suspicious_stew_effects": []`},
		{"map_decorations={}", `"minecraft:map_decorations": {}`},
		{"debug_stick_state={}", `"minecraft:debug_stick_state": {}`},
		{"death_protection={}", `"minecraft:death_protection": {}`},
		{"weapon={}", `"minecraft:weapon": {}`},
	} {
		t.Run(tc.patch, func(t *testing.T) {
			run(t, "item replace block "+chest+" container.0 with stone["+tc.patch+"]", "commands.item.block.replace.success.known_item")
			want := `[{components: {` + tc.saved + `}, count: 1, Slot: 0b, id: "minecraft:stone"}]`
			if got := run(t, "data get block "+chest+" Items", "commands.data.block.query"); got != want {
				t.Errorf("Items = %s, want %s", got, want)
			}
		})
	}

	t.Run("does not merge with plain stone", func(t *testing.T) {
		run(t, "give Testificate stone", "commands.give.success.single")
		run(t, "give Testificate stone[custom_data={}]", "commands.give.success.single")
		inventory := run(t, "data get entity Testificate Inventory", "commands.data.entity.query")
		if n := strings.Count(inventory, "Slot:"); n != 2 {
			t.Errorf("Inventory uses %d slots, want 2: %s", n, inventory)
		}
	})
}
