package advancements

import (
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// The triggers of recipes unlocked, eyes of ender thrown, raid omens absorbed
// and blocks used.

// fixedEyeTarget is a stronghold at one position.
type fixedEyeTarget struct{ x, y, z int32 }

func (f fixedEyeTarget) NearestEyeTarget(_, _, _ int32, _ int) (int32, int32, int32, bool) {
	return f.x, f.y, f.z, true
}

// TestPackBlockUseAndEnderEyeAdvancements: a data pack's advancements on
// default_block_use (opening a chest), any_block_use and used_ender_eye are
// granted, an eye's distance condition counting horizontally to the
// structure; a click on stone, which uses nothing, fires neither block use,
// and one on redstone ore fires any_block_use and item_used_on_block located
// at the ore but not default_block_use.
// vanilla: ServerPlayerGameMode.useItemOn, ServerGamePacketListenerImpl.handleUseItemOn,
// EnderEyeItem.use
func TestPackBlockUseAndEnderEyeAdvancements(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	writePackFile(t, filepath.Join(dir, "chest.json"), `{"criteria":{"used":{"trigger":"minecraft:default_block_use",`+
		`"conditions":{"location":[{"condition":"minecraft:block_state_property","block":"minecraft:chest"}]}}}}`)
	writePackFile(t, filepath.Join(dir, "any.json"), `{"criteria":{"used":{"trigger":"minecraft:any_block_use"}}}`)
	writePackFile(t, filepath.Join(dir, "default.json"), `{"criteria":{"used":{"trigger":"minecraft:default_block_use"}}}`)
	writePackFile(t, filepath.Join(dir, "used_on.json"), `{"criteria":{"used":{"trigger":"minecraft:item_used_on_block",`+
		`"conditions":{"location":[{"condition":"minecraft:block_state_property","block":"minecraft:redstone_ore"}]}}}}`)
	writePackFile(t, filepath.Join(dir, "used_on_stone.json"), `{"criteria":{"used":{"trigger":"minecraft:item_used_on_block",`+
		`"conditions":{"location":[{"condition":"minecraft:block_state_property","block":"minecraft:stone"}]}}}}`)
	writePackFile(t, filepath.Join(dir, "eye_near.json"),
		`{"criteria":{"used":{"trigger":"minecraft:used_ender_eye","conditions":{"distance":{"max":100}}}}}`)
	writePackFile(t, filepath.Join(dir, "eye_far.json"),
		`{"criteria":{"used":{"trigger":"minecraft:used_ender_eye","conditions":{"distance":{"min":1000}}}}}`)
	srv, c := joinOp(t, cfg, "Packer")
	obtained := func(id string) bool { return srv.AdvancementObtained("Packer", "pk:"+id, "used") }

	pos := srv.PlayerPosition("Packer")
	x, y, z := rules.BlockOf(pos.X)+2, rules.BlockOf(pos.Y), rules.BlockOf(pos.Z)
	servertest.Setblock(t, c, x, y, z, "minecraft:stone")
	c.UseBlock(x, y, z)
	c.Settle()
	if obtained("chest") || obtained("any") || obtained("default") {
		t.Fatal("a bare-handed click on stone fired a block use")
	}
	// Redstone ore's click is its useItemOn, not useWithoutItem.
	// vanilla: RedStoneOreBlock.useItemOn, ServerPlayerGameMode.useItemOn
	servertest.Setblock(t, c, x, y, z, "minecraft:redstone_ore")
	c.UseBlock(x, y, z)
	servertest.UntilTicks(t, srv, 20, "pk:any and pk:used_on obtained", func() bool {
		return obtained("any") && obtained("used_on")
	})
	if obtained("default") {
		t.Fatal("a bare-handed click on redstone ore fired default_block_use")
	}
	if obtained("used_on_stone") {
		t.Fatal("item_used_on_block on redstone ore passed a location of stone")
	}
	servertest.Setblock(t, c, x, y, z, "minecraft:chest")
	c.UseBlock(x, y, z)
	servertest.UntilTicks(t, srv, 20, "pk:chest obtained", func() bool { return obtained("chest") })

	srv.SetEyeTargets(fixedEyeTarget{int32(pos.X) + 40, 30, int32(pos.Z)})
	srv.GiveSlot("Packer", player.HotbarSlot, protocol.ItemStack{ItemID: int32(registry.ItemEnderEye), Count: 1})
	c.Settle()
	servertest.UseHeld(c, -90, 0)
	servertest.UntilTicks(t, srv, 20, "pk:eye_near obtained", func() bool { return obtained("eye_near") })
	if obtained("eye_far") {
		t.Error("an eye thrown 40 blocks from its structure passed a distance of at least 1000")
	}
}

// TestPackBlockUseTransformations checks both block states of a tool use.
// vanilla: BlockTransformer.transformBlock, ServerPlayerGameMode.useItemOn
func TestPackBlockUseTransformations(t *testing.T) {
	cfg, data := packConfig(t)
	blocks := []string{"dirt", "farmland", "dirt_path"}
	for _, block := range blocks {
		writePackFile(t, filepath.Join(data, "pk", "advancement", block+".json"), `{"criteria":{"used":{"trigger":"minecraft:item_used_on_block",`+
			`"conditions":{"location":{"type":"minecraft:location_check","predicate":{"block":{"blocks":"minecraft:`+block+`"}}}}}}}`)
	}
	srv, c := joinOp(t, cfg, "Packer")
	servertest.HoldTicks(t, srv)
	pos := srv.PlayerPosition("Packer")
	x, y, z := rules.BlockOf(pos.X)+2, rules.BlockOf(pos.Y), rules.BlockOf(pos.Z)
	srv.SetBlock(x, y+1, z, registry.BlockAir.DefaultState())
	obtained := func(block string) bool { return srv.AdvancementObtained("Packer", "pk:"+block, "used") }

	for _, tc := range []struct {
		name, item, result string
		face               int32
	}{
		{"till", "iron_hoe", "farmland", protocol.FaceTop},
		{"flatten", "iron_shovel", "dirt_path", protocol.FaceTop},
		{"refused hoe", "iron_hoe", "dirt", protocol.FaceBottom},
		{"refused shovel", "iron_shovel", "dirt", protocol.FaceBottom},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.ChatCommand("advancement revoke @s everything")
			c.Settle()
			for _, block := range blocks {
				if obtained(block) {
					t.Fatalf("pk:%s is still obtained after revocation", block)
				}
			}
			srv.SetBlock(x, y, z, registry.BlockDirt.DefaultState())
			give(srv, t, "Packer", tc.item)
			c.PlaceBlock(x, y, z, tc.face)
			c.Settle()

			if got := srv.BlockAt(x, y, z); got != servertest.BlockState(t, "minecraft:"+tc.result) {
				t.Fatalf("clicked block is %s, want %s", registry.BlockOf(got).Name(), tc.result)
			}
			for _, block := range blocks {
				want := tc.face == protocol.FaceTop && (block == "dirt" || block == tc.result)
				if got := obtained(block); got != want {
					t.Errorf("pk:%s obtained = %t, want %t", block, got, want)
				}
			}
		})
	}
}

// TestPackLocationCheckSmokey: smokey:false passes a block that no lit
// campfire's smoke reaches, and fails one it does or whose position is in an
// unloaded chunk or above build height.
// vanilla: LocationCheck.test, LocationPredicate.matches, CampfireBlock.isSmokeyPos
func TestPackLocationCheckSmokey(t *testing.T) {
	cfg, data := packConfig(t)
	check := func(name, offsets string) {
		writePackFile(t, filepath.Join(data, "pk", "advancement", name+".json"), `{"criteria":{"used":{"trigger":"minecraft:default_block_use",`+
			`"conditions":{"location":{"type":"minecraft:location_check",`+offsets+`"predicate":{"block":{"blocks":"minecraft:air"},"smokey":false}}}}}}`)
	}
	check("clear", `"offsetX":1,`)
	check("faraway", `"offsetX":8192,`)
	check("toohigh", `"offsetY":512,`)
	srv, c := joinOp(t, cfg, "Packer")
	pos := srv.PlayerPosition("Packer")
	x, y, z := rules.BlockOf(pos.X)+2, rules.BlockOf(pos.Y), rules.BlockOf(pos.Z)
	servertest.Setblock(t, c, x+1, y-1, z, "minecraft:campfire[lit=true]")
	servertest.Setblock(t, c, x, y, z, "minecraft:chest")
	use := func() {
		c.UseBlock(x, y, z)
		c.Settle()
	}
	got := func(name string) bool { return srv.AdvancementObtained("Packer", "pk:"+name, "used") }
	use()
	for _, name := range []string{"clear", "faraway", "toohigh"} {
		if got(name) {
			t.Fatalf("pk:%s passed with a lit campfire's smoke or an unloaded position", name)
		}
	}
	servertest.Setblock(t, c, x+1, y-1, z, "minecraft:air")
	use()
	if !got("clear") {
		t.Error("smokey:false failed a position no campfire's smoke reaches")
	}
	if got("faraway") {
		t.Error("a smokey:false check of an unloaded chunk passed")
	}
	if got("toohigh") {
		t.Error("a smokey:false check above build height passed")
	}
}
