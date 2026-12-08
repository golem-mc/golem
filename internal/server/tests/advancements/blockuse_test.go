package advancements

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type fixedEyeTarget struct{ x, y, z int32 }

func (f fixedEyeTarget) NearestEyeTarget(_, _, _ int32, _ int) (int32, int32, int32, bool) {
	return f.x, f.y, f.z, true
}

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

func TestPackBlockUseInteractions(t *testing.T) {
	cfg, data := packConfig(t)
	const adv = "pk:block_use"
	const standEgg = `pig_spawn_egg[entity_data={id:"minecraft:armor_stand"}]`
	servertest.WriteMapFile(t, cfg.LevelName, 1, world.CurrentDataVersion, nbt.Compound{
		"dimension": nbt.String("minecraft:overworld"), "xCenter": nbt.Int(4096), "zCenter": nbt.Int(4096),
	})
	writePackFile(t, filepath.Join(data, "pk", "advancement", "block_use.json"), `{"criteria":{
		"default":{"trigger":"minecraft:default_block_use"},
		"item":{"trigger":"minecraft:item_used_on_block"},
		"any":{"trigger":"minecraft:any_block_use"},
		"stick":{"trigger":"minecraft:any_block_use","conditions":{"location":{"type":"minecraft:match_tool","predicate":{"items":"minecraft:stick"}}}},
		"any_stone":{"trigger":"minecraft:any_block_use","conditions":{"location":{"type":"minecraft:match_tool","predicate":{"items":"minecraft:stone"}}}},
		"stone":{"trigger":"minecraft:item_used_on_block","conditions":{"location":{"type":"minecraft:match_tool","predicate":{"items":"minecraft:stone"}}}},
		"glass":{"trigger":"minecraft:any_block_use","conditions":{"location":{"type":"minecraft:match_tool","predicate":{"items":"minecraft:glass_bottle"}}}},
		"potion":{"trigger":"minecraft:any_block_use","conditions":{"location":{"type":"minecraft:match_tool","predicate":{"items":"minecraft:potion"}}}},
		"empty":{"trigger":"minecraft:any_block_use","conditions":{"location":{"type":"minecraft:any_of","terms":[
			{"type":"minecraft:match_tool","predicate":{"items":"minecraft:air","count":0}}]}}}
	}}`)
	srv, c := joinOp(t, cfg, "Packer")
	servertest.HoldTicks(t, srv)
	pos := srv.PlayerPosition("Packer")
	y := rules.BlockOf(pos.Y)
	srv.SetFood("Packer", 10)

	for i, tc := range []struct {
		name, block, props, above, item string
		hand                            int32
		want                            string
	}{
		{"place last stone with stick remainder", "short_grass", "", "air", "stone", protocol.HandMain, "item"},
		{"pick sweet berries", "sweet_berry_bush", "age=3", "air", "stick", protocol.HandMain, "default"},
		{"pick glow berries from tip", "cave_vines", "age=0,berries=true", "stone", "stick", protocol.HandMain, "default"},
		{"pick glow berries from stem", "cave_vines_plant", "berries=true", "stone", "stick", protocol.HandMain, "default"},
		{"eat cake", "cake", "", "air", "", protocol.HandMain, "default"},
		{"eat candle cake", "candle_cake", "", "air", "", protocol.HandMain, "default"},
		{"remove plant", "potted_poppy", "", "air", "stick", protocol.HandMain, "default"},
		{"click empty pot without plant", "flower_pot", "", "air", "stick", protocol.HandMain, "default"},
		{"empty composter", "composter", "level=8", "air", "wheat_seeds", protocol.HandMain, "default"},
		{"pot flower", "flower_pot", "", "air", "poppy", protocol.HandMain, "item"},
		{"click occupied pot with plant", "potted_poppy", "", "air", "fern", protocol.HandMain, "item"},
		{"add candle", "cake", "", "air", "candle", protocol.HandMain, "item"},
		{"insert seed", "composter", "level=0", "air", "wheat_seeds", protocol.HandMain, "item"},
		{"click occupied pot with offhand stick", "potted_poppy", "", "air", "stick", protocol.HandOff, ""},
		{"light stone", "stone", "", "air", "flint_and_steel", protocol.HandMain, "item"},
		{"light obstructed stone", "stone", "", "stone", "flint_and_steel", protocol.HandMain, ""},
		{"fertilize grass", "grass_block", "", "air", "bone_meal", protocol.HandMain, "item"},
		{"spawn pig", "stone", "", "air", "pig_spawn_egg", protocol.HandMain, "item"},
		{"place armor stand", "stone", "", "air", "armor_stand", protocol.HandMain, "item"},
		{"obstructed armor stand", "stone", "", "stone", "armor_stand", protocol.HandMain, ""},
		{"place minecart", "rail", "", "air", "minecart", protocol.HandMain, "item"},
		{"lily pad on stone", "stone", "", "air", "lily_pad", protocol.HandMain, ""},
		{"brush stone", "stone", "", "air", "brush", protocol.HandMain, "item"},
		{"obstructed item frame", "stone", "", "stone", "item_frame", protocol.HandMain, "item"},
		{"painting on top", "stone", "", "air", "painting", protocol.HandMain, ""},
		{"debug stick on stone", "stone", "", "air", "debug_stick", protocol.HandMain, ""},
		{"lead without a mob", "oak_fence", "", "air", "lead", protocol.HandMain, ""},
		{"map without saved data on banner", "red_banner", "", "air", "filled_map", protocol.HandMain, "item"},
		{"prime TNT with flint and steel", "tnt", "", "air", "flint_and_steel", protocol.HandMain, "item"},
		{"prime TNT with fire charge", "tnt", "", "air", "fire_charge", protocol.HandOff, "item"},
		{"make mud with last water bottle", "dirt", "", "air", "potion", protocol.HandMain, "item"},
		{"pour last water bottle into cauldron", "cauldron", "", "air", "potion", protocol.HandOff, "item"},
		{"store glass bottle on shelf", "oak_shelf", "", "air", "glass_bottle", protocol.HandMain, "item"},
		{"map outside banner bounds", "red_banner", "", "air", "filled_map[map_id=1]", protocol.HandMain, ""},
		{"set spawner to armor stand", "spawner", "", "air", standEgg, protocol.HandMain, "item"},
		{"set trial spawner to armor stand", "trial_spawner", "", "air", standEgg, protocol.HandMain, "item"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.ChatCommand("advancement revoke @s only " + adv)
			c.Settle()
			x, z := rules.BlockOf(pos.X)+int32(i%5)-2, rules.BlockOf(pos.Z)+int32(i/5)-2
			srv.SetBlock(x, y-1, z, registry.BlockDirt.DefaultState())
			srv.SetBlock(x, y+1, z, servertest.BlockState(t, "minecraft:"+tc.above))
			block := "minecraft:" + tc.block
			state := servertest.BlockState(t, block)
			if tc.props != "" {
				state = servertest.BlockStateWith(t, block, tc.props)
			}
			if !srv.SetBlock(x, y, z, state) && srv.BlockAt(x, y, z) != state {
				t.Fatal("could not set clicked block")
			}
			if tc.block == "red_banner" && !srv.EnsureBlockEntityInDimension("minecraft:overworld", x, y, z, world.KindBanner) {
				t.Fatal("missing banner block entity")
			}
			var held protocol.ItemStack
			if tc.item == "potion" {
				held = servertest.WaterBottle(t)
			} else if tc.item != "" {
				var ok bool
				if held, ok = command.ParseItemStack(tc.item); !ok {
					t.Fatalf("invalid item %s", tc.item)
				}
				held.Count = 1
				if tc.item == standEgg {
					held.Count = 2
				}
			}
			if tc.item == "stone" {
				held.SetUseRemainder(servertest.ItemStack(t, "minecraft:stick", 1))
			}
			slot := player.HotbarSlot
			if tc.hand == protocol.HandOff {
				slot = player.OffHandSlot
			}
			srv.GiveSlot("Packer", slot, held)
			if tc.block == "oak_shelf" {
				c.PlaceBlock(x, y, z, protocol.FaceNorth)
			} else {
				c.UseBlockWith(tc.hand, x, y, z)
			}
			c.Settle()
			if tc.block == "tnt" && srv.BlockAt(x, y, z) != registry.BlockAir.DefaultState() {
				t.Fatal("priming TNT did not clear the clicked block")
			}
			if tc.block == "dirt" && srv.BlockAt(x, y, z) != registry.BlockMud.DefaultState() {
				t.Fatal("pouring water on dirt did not make mud")
			}
			if tc.item == "potion" && !srv.AdvancementObtained("Packer", adv, "empty") {
				t.Error("the consumed water bottle did not match air with count zero")
			}
			if tc.item == standEgg {
				if got := srv.InventorySlot("Packer", slot).Count; got != 1 {
					t.Errorf("%d spawn eggs left, want 1", got)
				}
				paths := []string{"SpawnData.entity.id"}
				if tc.block == "trial_spawner" {
					paths = []string{"normal_config.spawn_potentials[0].data.entity.id", "ominous_config.spawn_potentials[0].data.entity.id"}
				}
				for _, path := range paths {
					reply := srv.RunLine(fmt.Sprintf("data get block %d %d %d %s", x, y, z, path))
					if len(reply) != 1 || len(reply[0].With) != 4 || reply[0].With[3].Plain() != `"minecraft:armor_stand"` {
						t.Errorf("%s = %v, want armor stand", path, reply)
					}
				}
			}
			for criterion, want := range map[string]bool{
				"default":   tc.want == "default",
				"item":      tc.want == "item",
				"any":       tc.want != "",
				"stick":     tc.item == "stick" && tc.want != "",
				"stone":     tc.item == "stone",
				"any_stone": false,
				"glass":     tc.item == "glass_bottle",
				"potion":    false,
			} {
				if got := srv.AdvancementObtained("Packer", adv, criterion); got != want {
					t.Errorf("%s criterion obtained = %t, want %t", criterion, got, want)
				}
			}
		})
	}
}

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
