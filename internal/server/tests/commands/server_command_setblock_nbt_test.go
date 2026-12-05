package commands

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestSetblockGivesTheBlockItsTag(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	srv, c := servertest.Dial(t, cfg, servertest.OpsListing(t, "Testificate"))
	c.Login("Testificate")
	c.Configure()
	c.SpawnedAt() // (0.5, 64, 0.5) in the flat world
	c.SkipJoin()
	servertest.HoldTicks(t, srv)

	cooldown, ok := registry.FindState("minecraft:trial_spawner", map[string]string{"trial_spawner_state": "cooldown"})
	if !ok {
		t.Fatal("the registry has no cooling trial spawner")
	}
	c.ChatCommand("setblock 2 64 3 minecraft:trial_spawner[trial_spawner_state=cooldown]{cooldown_ends_at:900000000L}")
	data := c.ExpectWithinTicks(srv, 1, protocol.IDPlayBlockEntityData)
	r := protocol.NewReader(data)
	if x, y, z := r.ReadPosition(); x != 2 || y != 64 || z != 3 {
		t.Errorf("block entity data position = (%d, %d, %d), want (2, 64, 3)", x, y, z)
	}
	if got := r.ReadVarInt(); got != world.BlockEntityTypeID("minecraft:trial_spawner") {
		t.Errorf("block entity data type = %d, want %d (the trial spawner)", got, world.BlockEntityTypeID("minecraft:trial_spawner"))
	}
	tag, _, err := nbt.DecodeNetwork(r.Rest())
	if err != nil {
		t.Fatalf("block entity data NBT: %v", err)
	}
	compound, _ := tag.(nbt.Compound)
	if _, ok := compound["cooldown_ends_at"]; ok {
		t.Errorf("the packet carries cooldown_ends_at, which the trial spawner's update tag leaves out: %v", compound)
	}
	if _, ok := compound["id"]; ok {
		t.Errorf("the packet carries an id, which vanilla's update tag leaves out: %v", compound)
	}
	if _, ok := compound["x"]; ok {
		t.Errorf("the packet carries a position: %v", compound)
	}
	c.Drain()

	if got := srv.BlockAt(2, 64, 3); got != cooldown {
		t.Errorf("block at (2, 64, 3) = %d, want %d (cooling trial spawner)", got, cooldown)
	}
	carried, ok := srv.BlockEntityTagAt(2, 64, 3)
	if !ok {
		t.Fatal("the spawner's tag was not carried")
	}
	if got, _ := nbt.Get[nbt.Long](carried, "cooldown_ends_at"); got != 900000000 {
		t.Errorf("carried cooldown_ends_at = %d, want 900000000", got)
	}

	chest, ok := registry.FindState("minecraft:chest", nil)
	if !ok {
		t.Fatal("the registry has no chest")
	}
	c.ChatCommand(`setblock 3 64 3 minecraft:chest{Items:[{Slot:3b,id:"minecraft:diamond",count:2}]}`)
	var told bool
	c.ReadTicks(srv, 1, func(id int32, _ []byte) bool {
		if id == protocol.IDPlayBlockEntityData {
			told = true
		}
		return false
	})
	if told {
		t.Error("the fresh chest told the clients its block entity data")
	}

	if got := srv.BlockAt(3, 64, 3); got != chest {
		t.Errorf("block at (3, 64, 3) = %d, want %d (chest)", got, chest)
	}
	stacks := srv.InventoryAt(3, 64, 3)
	if len(stacks) != 27 {
		t.Fatalf("the chest holds %d slots, want 27", len(stacks))
	}
	diamond, ok := registry.ItemID("minecraft:diamond")
	if !ok {
		t.Fatal("the registry has no diamond")
	}
	if got := stacks[3]; got.ItemID != diamond || got.Count != 2 {
		t.Errorf("chest slot 3 = %+v, want two diamonds", got)
	}

	c.ChatCommand(`setblock 4 64 3 minecraft:oak_sign{is_waxed:1b}`)
	data = c.ExpectWithinTicks(srv, 1, protocol.IDPlayBlockEntityData)
	r = protocol.NewReader(data)
	if x, y, z := r.ReadPosition(); x != 4 || y != 64 || z != 3 {
		t.Errorf("block entity data position = (%d, %d, %d), want (4, 64, 3)", x, y, z)
	}
	if got := r.ReadVarInt(); got != world.BlockEntityTypeID("minecraft:sign") {
		t.Errorf("block entity data type = %d, want %d (the sign)", got, world.BlockEntityTypeID("minecraft:sign"))
	}
	tag, _, err = nbt.DecodeNetwork(r.Rest())
	if err != nil {
		t.Fatalf("block entity data NBT: %v", err)
	}
	compound, _ = tag.(nbt.Compound)
	if got, _ := nbt.Get[nbt.Byte](compound, "is_waxed"); got != 1 {
		t.Errorf("the packet's is_waxed = %d, want 1", got)
	}
	expectNormalSign(t, compound)
	c.Drain()

	c.ChatCommand(`setblock 7 64 3 minecraft:oak_sign{foo:1b}`)
	data = c.ExpectWithinTicks(srv, 1, protocol.IDPlayBlockEntityData)
	r = protocol.NewReader(data)
	if x, y, z := r.ReadPosition(); x != 7 || y != 64 || z != 3 {
		t.Errorf("block entity data position = (%d, %d, %d), want (7, 64, 3)", x, y, z)
	}
	if got := r.ReadVarInt(); got != world.BlockEntityTypeID("minecraft:sign") {
		t.Errorf("block entity data type = %d, want %d (the sign)", got, world.BlockEntityTypeID("minecraft:sign"))
	}
	tag, _, err = nbt.DecodeNetwork(r.Rest())
	if err != nil {
		t.Fatalf("block entity data NBT: %v", err)
	}
	compound, _ = tag.(nbt.Compound)
	if _, ok := compound["foo"]; ok {
		t.Errorf("the packet carries a key vanilla's sign has no field for: %v", compound)
	}
	if got, _ := nbt.Get[nbt.Byte](compound, "is_waxed"); got != 0 {
		t.Errorf("the packet's is_waxed = %d, want 0", got)
	}
	expectNormalSign(t, compound)
	c.Drain()

	c.ChatCommand("setblock 5 64 3 minecraft:spawner{MaxNearbyEntities:9}")
	data = c.ExpectWithinTicks(srv, 1, protocol.IDPlayBlockEntityData)
	r = protocol.NewReader(data)
	if x, y, z := r.ReadPosition(); x != 5 || y != 64 || z != 3 {
		t.Errorf("block entity data position = (%d, %d, %d), want (5, 64, 3)", x, y, z)
	}
	if got := r.ReadVarInt(); got != world.BlockEntityTypeID("minecraft:mob_spawner") {
		t.Errorf("block entity data type = %d, want %d (the spawner)", got, world.BlockEntityTypeID("minecraft:mob_spawner"))
	}
	tag, _, err = nbt.DecodeNetwork(r.Rest())
	if err != nil {
		t.Fatalf("block entity data NBT: %v", err)
	}
	compound, _ = tag.(nbt.Compound)
	if got, _ := nbt.Get[nbt.Short](compound, "MaxNearbyEntities"); got != 9 {
		t.Errorf("the packet's MaxNearbyEntities = %d, want 9", got)
	}
	if _, ok := compound["SpawnPotentials"]; ok {
		t.Errorf("the packet carries the potentials, which vanilla's update tag drops: %v", compound)
	}
	if _, ok := compound["id"]; ok {
		t.Errorf("the packet carries an id, which vanilla's update tag leaves out: %v", compound)
	}
	c.Drain()
	c.Disconnect()
}

func expectNormalSign(t *testing.T, compound nbt.Compound) {
	t.Helper()
	if len(compound) != 3 {
		t.Fatalf("the sign's update tag = %v, want is_waxed, front_text and back_text", compound)
	}
	for _, side := range []string{"front_text", "back_text"} {
		text, ok := nbt.Get[nbt.Compound](compound, side)
		if !ok {
			t.Errorf("the sign's %s is missing: %v", side, compound)
			continue
		}
		messages, ok := nbt.Get[nbt.List](text, "messages")
		if !ok || len(messages.Items) != 4 {
			t.Errorf("the sign's %s.messages = %v, want four lines", side, text)
		}
		if got, _ := nbt.Get[nbt.String](text, "color"); got != "black" {
			t.Errorf("the sign's %s.color = %q, want black, the fresh sign's own", side, got)
		}
		if got, _ := nbt.Get[nbt.Byte](text, "has_glowing_text"); got != 0 {
			t.Errorf("the sign's %s.has_glowing_text = %d, want 0", side, got)
		}
	}
}

func TestSetblockBadBlockArgNamesWhatIsWrong(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	const prefix = len("setblock 2 64 3 ")
	chestOffset := prefix + len("minecraft:chest")
	for _, tc := range []struct {
		name   string
		block  string
		key    string
		with   []string
		cursor int
	}{
		{"property the block does not have", "minecraft:stone[facing=north]",
			"argument.block.property.unknown", []string{"minecraft:stone", "facing"}, prefix + len("minecraft:stone") + 1},
		{"value the property does not take", "minecraft:oak_leaves[distance=9]",
			"argument.block.property.invalid", []string{"minecraft:oak_leaves", "9", "distance"}, prefix + len("minecraft:oak_leaves[distance=")},
		{"property set twice", "minecraft:oak_leaves[distance=1,distance=2]",
			"argument.block.property.duplicate", []string{"distance", "minecraft:oak_leaves"}, prefix + len("minecraft:oak_leaves[distance=1,")},
		{"properties that never close", "minecraft:oak_leaves[distance=1",
			"argument.block.property.unclosed", nil, prefix + len("minecraft:oak_leaves[distance=1")},
		{"hexadecimal numeral with no digits", "minecraft:chest{a:0x}",
			"snbt.parser.expected_hex_numeral", nil, chestOffset + 5},
		{"value that never came", "minecraft:chest{a:1q}",
			"argument.literal.incorrect", []string{"."}, chestOffset + 4},
		{"second entry with no comma between", "minecraft:chest{a:1 b:2}",
			"argument.literal.incorrect", []string{","}, chestOffset + 6},
		{"entry with no colon behind the name", "minecraft:chest{a 1}",
			"argument.literal.incorrect", []string{":"}, chestOffset + 3},
		{"name that never came", "minecraft:chest{:1}",
			"argument.literal.incorrect", []string{"\""}, chestOffset + 1},
		{"empty quoted name", "minecraft:chest{\"\":1}",
			"argument.literal.incorrect", []string{"."}, chestOffset + 5},
		{"leading zero", "minecraft:chest{a:01}",
			"argument.literal.incorrect", []string{"."}, chestOffset + 5},
		{"float with a letter behind it", "minecraft:chest{a:1.5q}",
			"argument.literal.incorrect", []string{"e|E"}, chestOffset + 6},
		{"array element that is not a number", "minecraft:chest{a:[I;1,b]}",
			"argument.literal.incorrect", []string{"+"}, chestOffset + 8},
		{"escape that is not one", "minecraft:chest{a:'\\q'}",
			"argument.literal.incorrect", []string{"b"}, chestOffset + 5},
		{"byte too wide for its suffix", "minecraft:chest{a:300b}",
			"snbt.parser.number_parse_failure", []string{"Value out of range. Value:\"300\" Radix:10"}, chestOffset + 7},
		{"operation that is not one", "minecraft:chest{a:foo(1)}",
			"snbt.parser.no_such_operation", []string{"foo/1"}, chestOffset + 9},
		{"data behind the compound", "minecraft:chest{}x",
			"command.expected.separator", nil, chestOffset + 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := config.Default()
			cfg.OnlineMode = false
			cfg.GameMode = "creative"
			_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

			input := "setblock 2 64 3 " + tc.block
			c.ChatCommand(input)
			c.ExpectCommandError(
				servertest.CommandErrorMessageForTest(tc.key, tc.with...),
				servertest.CommandErrorContextForTest(input, tc.cursor))
			c.Disconnect()
		})
	}

	input := "setblock 2 64 3 chest{a:}"
	c.ChatCommand(input)
	c.ExpectCommandError(
		servertest.CommandErrorMessageForTest("snbt.parser.expected_unquoted_string"),
		servertest.CommandErrorContextForTest(input, prefix+len("chest")+len("{a:")))
	c.Disconnect()
}
