package advancements

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func packAdvancement(item string) string { return packAdvancementFor(item, item) }

func packAdvancementFor(icon, item string) string {
	return `{"display":{"icon":{"id":"minecraft:` + icon + `"},"title":{"translate":"pk.title"},` +
		`"description":{"translate":"pk.desc"},"background":"minecraft:gui/advancements/backgrounds/stone"},` +
		`"criteria":{"got":{"trigger":"minecraft:inventory_changed","conditions":{"items":[{"items":"minecraft:` + item + `"}]}}}}`
}

func writePackFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func packConfig(t *testing.T) (*config.Config, string) {
	t.Helper()
	t.Cleanup(func() { advancement.ApplyPackHiding(nil, nil) })
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()
	pack := filepath.Join(cfg.LevelName, "datapacks", "a")
	writePackFile(t, filepath.Join(pack, "pack.mcmeta"), `{"pack":{"description":"a"}}`)
	return cfg, filepath.Join(pack, "data")
}

func joinOp(t *testing.T, cfg *config.Config, name string) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, name))
	c, _ := join(t, connect, name)
	return srv, c
}

func give(srv *server.Server, t *testing.T, name, item string) {
	t.Helper()
	srv.GiveSlot(name, player.HotbarSlot, servertest.ItemStack(t, "minecraft:"+item, 1))
}

func TestPackAdvancementIsGrantedByItsTrigger(t *testing.T) {
	cfg, data := packConfig(t)
	writePackFile(t, filepath.Join(data, "pk", "advancement", "stick.json"), packAdvancement("stick"))
	srv, c := joinOp(t, cfg, "Packer")

	give(srv, t, "Packer", "dirt")
	c.Settle()
	if srv.AdvancementObtained("Packer", "pk:stick", "got") {
		t.Fatal("holding dirt obtained the stick advancement")
	}
	give(srv, t, "Packer", "stick")
	u := awaitUpdate(t, srv, c)
	if !srv.AdvancementObtained("Packer", "pk:stick", "got") {
		t.Error("holding a stick did not obtain pk:stick")
	}
	added, ok := u.added["pk:stick"]
	if !ok || added.title != "pk.title" || added.background == "" {
		t.Errorf("the update added %+v, want pk:stick with its title and tab background", u.added)
	}
	if u.progress["pk:stick"]["got"] == nil {
		t.Errorf("the update's progress for pk:stick = %v, want got obtained", u.progress["pk:stick"])
	}
}

func TestReloadKeepsProgressAndDropsRemovedAdvancements(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	writePackFile(t, filepath.Join(dir, "stick.json"), packAdvancement("stick"))
	writePackFile(t, filepath.Join(dir, "keep.json"), packAdvancement("bone"))
	srv, c := joinOp(t, cfg, "Packer")
	give(srv, t, "Packer", "stick")
	awaitUpdate(t, srv, c)
	srv.GiveSlot("Packer", player.HotbarSlot+1, servertest.ItemStack(t, "minecraft:bone", 1))
	awaitUpdate(t, srv, c)

	writePackFile(t, filepath.Join(dir, "new.json"), packAdvancement("clay_ball"))
	if err := os.Remove(filepath.Join(dir, "stick.json")); err != nil {
		t.Fatal(err)
	}
	out := run(t, srv, c, "reload")
	var reset *sentUpdate
	for i := range out.updates {
		if out.updates[i].reset {
			reset = &out.updates[i]
		}
	}
	if reset == nil {
		t.Fatalf("/reload sent no resetting update: %+v", out.updates)
	}
	if _, ok := reset.added["pk:stick"]; ok || reset.progress["pk:stick"] != nil {
		t.Errorf("the reset update still carries the removed pk:stick: %+v", reset)
	}
	if reset.added["pk:keep"].title != "pk.title" || reset.progress["pk:keep"]["got"] == nil {
		t.Errorf("the reset update = %+v, want pk:keep shown with got obtained", reset)
	}
	if !srv.AdvancementObtained("Packer", "pk:keep", "got") || srv.AdvancementObtained("Packer", "pk:stick", "got") {
		t.Error("progress after the reload: pk:keep lost, or pk:stick kept")
	}

	srv.GiveSlot("Packer", player.HotbarSlot+2, servertest.ItemStack(t, "minecraft:clay_ball", 1))
	awaitUpdate(t, srv, c)
	if !srv.AdvancementObtained("Packer", "pk:new", "got") {
		t.Error("the advancement added by the reload is not awarded")
	}
}

func TestPackRecipeAdvancementUnlocksItsRecipe(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackRecipes(registry.PackRecipes{}) })
	cfg, data := packConfig(t)
	writePackFile(t, filepath.Join(data, "t", "recipe", "wand.json"),
		`{"type":"minecraft:crafting_shaped","pattern":["a","b"],"key":{"a":"minecraft:stick","b":"minecraft:diamond"},`+
			`"result":{"id":"minecraft:diamond","count":1}}`)
	writePackFile(t, filepath.Join(data, "t", "advancement", "recipes", "misc", "wand.json"),
		`{"criteria":{"x":{"trigger":"minecraft:inventory_changed","conditions":{"items":[{"items":"minecraft:diamond"}]}}},`+
			`"rewards":{"recipes":["t:wand"]}}`)
	writePackFile(t, filepath.Join(data, "minecraft", "advancement", "recipes", "misc", "stick.json"),
		`{"criteria":{"x":{"trigger":"minecraft:impossible"}},"rewards":{"recipes":["minecraft:stick"]}}`)
	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Packer"))
	c := connect()
	c.WatchBook = true
	c.Login("Packer")
	c.Configure()
	c.ReadJoin(func(int32, []byte) {})
	c.MarkLoaded()
	c.Settle()

	give(srv, t, "Packer", "oak_planks")
	servertest.RunTicks(t, srv, 3)
	c.Settle()
	if srv.RecipeKnown("Packer", "minecraft:stick") {
		t.Error("oak planks unlocked the stick recipe despite the impossible override")
	}
	give(srv, t, "Packer", "diamond")
	servertest.RunTicks(t, srv, 3)
	c.Settle()
	if !srv.RecipeKnown("Packer", "t:wand") {
		t.Error("holding a diamond did not unlock the pack recipe")
	}
}

func TestPackAdvancementStyledTitleAndIconComponents(t *testing.T) {
	cfg, data := packConfig(t)
	writePackFile(t, filepath.Join(data, "pk", "advancement", "gold.json"), `{
		"display": {
			"icon": {
				"id": "minecraft:stone",
				"components": {"minecraft:enchantment_glint_override": true}
			},
			"title": {"text": "Gold", "color": "gold", "bold": true},
			"description": {"translate": "pk.desc", "with": ["stone"], "fallback": "Find stone"},
			"background": "minecraft:gui/advancements/backgrounds/stone"
		},
		"criteria": {
			"got": {
				"trigger": "minecraft:inventory_changed",
				"conditions": {"items": [{"items": "minecraft:stone"}]}
			}
		}
	}`)
	srv, c := joinOp(t, cfg, "Packer")

	give(srv, t, "Packer", "stone")
	var update *sentUpdate
	var announceTag nbt.Tag
	c.ReadTicks(srv, 40, func(id int32, payload []byte) bool {
		switch id {
		case protocol.IDPlayUpdateAdvancements:
			u := parseUpdate(t, payload)
			if _, ok := u.added["pk:gold"]; ok {
				update = &u
			}
		case protocol.IDPlaySystemChat:
			tag, _, err := nbt.DecodeNetwork(payload)
			if err != nil {
				t.Fatalf("system chat: %v", err)
			}
			if fields, ok := nbt.CompoundView(tag); ok && fields["translate"] == nbt.String("chat.type.advancement.task") {
				announceTag = tag
			}
		}
		return update != nil && announceTag != nil
	})
	if update == nil {
		t.Fatal("Update Advancements for pk:gold did not arrive")
	}
	added := update.added["pk:gold"]
	titleFields, ok := nbt.CompoundView(added.titleTag)
	if !ok || titleFields["text"] != nbt.String("Gold") || titleFields["color"] != nbt.String("gold") || !protocol.FlagOn(titleFields["bold"]) {
		t.Errorf("Update Advancements title = %v, want text Gold, color gold, bold true", added.titleTag)
	}
	descFields, ok := nbt.CompoundView(added.descTag)
	if !ok || descFields["translate"] != nbt.String("pk.desc") || descFields["fallback"] != nbt.String("Find stone") {
		t.Errorf("Update Advancements description = %v, want translate pk.desc with fallback", added.descTag)
	}
	if added.icon != servertest.ItemIDOrDie(t, "minecraft:stone") || added.iconStack.GlintOverride != protocol.GlintShown {
		t.Errorf("Update Advancements icon = %d (glint=%v), want stone with GlintShown", added.icon, added.iconStack.GlintOverride)
	}

	if announceTag == nil {
		t.Fatal("completion chat announcement did not arrive")
	}
	msgFields, _ := nbt.CompoundView(announceTag)
	with, _ := msgFields["with"].(nbt.List)
	if len(with.Items) != 2 {
		t.Fatalf("announcement with = %v, want [player, advancement]", with)
	}
	brackets, ok := nbt.CompoundView(nbt.ListElement(with.Items[1]))
	if !ok || brackets["translate"] != nbt.String("chat.square_brackets") || brackets["color"] != nbt.String("green") {
		t.Fatalf("announcement advancement = %v, want green chat.square_brackets", with.Items[1])
	}
	bracketWith, _ := brackets["with"].(nbt.List)
	if len(bracketWith.Items) != 1 {
		t.Fatalf("chat.square_brackets with = %v, want 1 item", bracketWith)
	}
	chatTitle, ok := nbt.CompoundView(nbt.ListElement(bracketWith.Items[0]))
	if !ok || chatTitle["text"] != nbt.String("Gold") || chatTitle["color"] != nbt.String("gold") || !protocol.FlagOn(chatTitle["bold"]) {
		t.Errorf("chat title = %v, want text Gold, color gold, bold true", bracketWith.Items[0])
	}
	hover, ok := nbt.CompoundView(chatTitle["hover_event"])
	if !ok || hover["action"] != nbt.String("show_text") {
		t.Fatalf("chat title hover_event = %v, want show_text", chatTitle["hover_event"])
	}
	tip, ok := nbt.CompoundView(hover["value"])
	if !ok || tip["text"] != nbt.String("Gold") || tip["color"] != nbt.String("gold") || !protocol.FlagOn(tip["bold"]) {
		t.Errorf("tooltip = %v, want Gold in gold bold", hover["value"])
	}
	extra, _ := tip["extra"].(nbt.List)
	if len(extra.Items) != 2 || nbt.ListElement(extra.Items[0]) != nbt.String("\n") {
		t.Errorf("tooltip extra = %v, want newline and description", extra)
	}
}

func TestPackTickAdvancementTestsItsPlayerConditions(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	tick := func(player string) string {
		return `{"criteria":{"c":{"trigger":"minecraft:tick","conditions":{"player":[` + player + `]}}}}`
	}
	writePackFile(t, filepath.Join(dir, "sneak.json"), tick(
		`{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:flags":{"is_sneaking":true}}}`))
	writePackFile(t, filepath.Join(dir, "score.json"), tick(
		`{"condition":"minecraft:entity_scores","entity":"this","scores":{"x":1}}`))
	srv, c := joinOp(t, cfg, "Packer")
	c.ChatCommand("scoreboard objectives add x dummy")
	c.Settle()

	servertest.RunTicks(t, srv, 5)
	if srv.AdvancementObtained("Packer", "pk:sneak", "c") || srv.AdvancementObtained("Packer", "pk:score", "c") {
		t.Fatal("a tick advancement was obtained while its player condition fails")
	}
	c.SendSneak(true)
	servertest.UntilTicks(t, srv, 20, "the sneak advancement", func() bool { return srv.AdvancementObtained("Packer", "pk:sneak", "c") })
	if srv.AdvancementObtained("Packer", "pk:score", "c") {
		t.Fatal("the score advancement was obtained with the score unset")
	}
	c.ChatCommand("scoreboard players set Packer x 1")
	servertest.UntilTicks(t, srv, 20, "the score advancement", func() bool { return srv.AdvancementObtained("Packer", "pk:score", "c") })
}

func stackWithData(t *testing.T, item string) protocol.ItemStack {
	t.Helper()
	stack := servertest.ItemStack(t, "minecraft:"+item, 1)
	stack.SetCustomData(nbt.Compound{"a": nbt.Byte(1)})
	return stack
}

func TestPackConsumeItemTestsCustomData(t *testing.T) {
	cfg, data := packConfig(t)
	writePackFile(t, filepath.Join(data, "pk", "advancement", "meal.json"),
		`{"criteria":{"ate":{"trigger":"minecraft:consume_item","conditions":{"item":`+
			`{"items":"minecraft:bread","predicates":{"minecraft:custom_data":"{a:1b}"}}}}}}`)
	srv, c := joinOp(t, cfg, "Packer")
	servertest.HoldTicks(t, srv)

	eat := func(stack protocol.ItemStack) {
		srv.SetFood("Packer", 10)
		srv.GiveSlot("Packer", player.HotbarSlot, stack)
		c.UseItemRightClicks(protocol.HandMain)
		c.Settle()
		if !srv.Eating("Packer") {
			t.Fatal("the meal begins")
		}
		servertest.UntilTicks(t, srv, 100, "the meal is eaten", func() bool { return !srv.Eating("Packer") })
	}
	eat(servertest.ItemStack(t, "minecraft:bread", 1))
	if srv.AdvancementObtained("Packer", "pk:meal", "ate") {
		t.Fatal("a plain bread obtained the custom_data advancement")
	}
	eat(stackWithData(t, "bread"))
	if !srv.AdvancementObtained("Packer", "pk:meal", "ate") {
		t.Error("the marked bread did not obtain the advancement")
	}
}

func TestPackItemDurabilityTestsRemainingUses(t *testing.T) {
	cfg, data := packConfig(t)
	writePackFile(t, filepath.Join(data, "pk", "advancement", "worn.json"),
		`{"criteria":{"worn":{"trigger":"minecraft:item_durability_changed","conditions":{"durability":{"max":1}}}}}`)
	srv, c := joinOp(t, cfg, "Packer")
	c.ChatCommand("summon minecraft:zombie 1.5 64 2.5 {NoAI:1b}")
	mob := c.ExpectMobSpawn(protocol.EntityTypeZombie)
	servertest.HoldTicks(t, srv)

	hit := func(damage int32) {
		sword := servertest.ItemStack(t, "minecraft:iron_sword", 1)
		sword.Damage = damage
		srv.GiveSlot("Packer", player.HotbarSlot, sword)
		servertest.AwaitFullSwing(t, srv, "Packer")
		c.Attack(mob.EntityID)
		c.Settle()
	}
	hit(100)
	if srv.AdvancementObtained("Packer", "pk:worn", "worn") {
		t.Fatal("wear leaving 149 uses obtained durability max 1")
	}
	hit(248)
	servertest.UntilTicks(t, srv, 40, "the hit leaving one use obtains it", func() bool {
		return srv.AdvancementObtained("Packer", "pk:worn", "worn")
	})
}

func packCriterion(t *testing.T, dir, name, trigger, conditions string) {
	t.Helper()
	writePackFile(t, filepath.Join(dir, name+".json"),
		`{"criteria":{"c":{"trigger":"minecraft:`+trigger+`","conditions":`+conditions+`}}}`)
}

func TestPackInteractionTestsItsConditions(t *testing.T) {
	runPackRows(t, []packRow{
		{"entity conditions", []packCriterionFile{
			{"shop", "player_interacted_with_entity", `{"entity":[` + entityCond(`{"minecraft:entity_type":"minecraft:villager","minecraft:nbt":"{Tags:[\"shop\"]}"}`) + `]}`},
		}, func(t *testing.T, srv *server.Server, c *servertest.Client) {
			plain := srv.SpawnMob("minecraft:villager", 1.5, 64, 0.5)
			tagged := srv.SpawnMob("minecraft:villager", -1.5, 64, 0.5)
			c.Settle()

			c.UseOn(plain)
			c.Settle()
			if obtained(srv, "shop") {
				t.Fatal("an untagged villager fired the criterion")
			}
			c.ChatCommand("tag @e[type=minecraft:villager,x=-1.5,y=64,z=0.5,distance=..0.5] add shop")
			c.Settle()
			c.UseOn(tagged)
			servertest.UntilTicks(t, srv, 20, "the tagged villager's criterion", func() bool { return obtained(srv, "shop") })
		}},
		{"item predicate", []packCriterionFile{
			{"marked", "player_interacted_with_entity", `{"item":{"items":"minecraft:stick","predicates":{"minecraft:custom_data":"{a:1b}"}}}`},
		}, func(t *testing.T, srv *server.Server, c *servertest.Client) {
			villager := srv.SpawnMob("minecraft:villager", 1.5, 64, 0.5)
			c.Settle()

			srv.GiveSlot("Packer", player.HotbarSlot, servertest.ItemStack(t, "minecraft:stick", 1))
			c.Settle()
			c.UseOn(villager)
			c.Settle()
			if obtained(srv, "marked") {
				t.Fatal("a plain stick fired the custom_data criterion")
			}
			srv.GiveSlot("Packer", player.HotbarSlot, stackWithData(t, "stick"))
			c.Settle()
			c.UseOn(villager)
			servertest.UntilTicks(t, srv, 20, "the marked stick's criterion", func() bool { return obtained(srv, "marked") })
		}},
	})
}

func TestPackBreedingTestsItsChildCondition(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "baby", "bred_animals",
		`{"child":[{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:flags":{"is_baby":true}}}]}`)
	packCriterion(t, dir, "adult", "bred_animals",
		`{"child":[{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:flags":{"is_baby":false}}}]}`)
	srv, c := joinOp(t, cfg, "Packer")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	srv.GiveSlot("Packer", player.HotbarSlot, servertest.ItemStack(t, "minecraft:wheat", 4))
	srv.SpawnMob("minecraft:cow", 1.5, 64, 2.5)
	srv.SpawnMob("minecraft:cow", 2.5, 64, 2.5)
	cow1 := c.ExpectMobSpawn(protocol.EntityTypeCow)
	cow2 := c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.UseOn(cow1.EntityID)
	c.AwaitEntityEvent(cow1.EntityID, 18)
	c.UseOn(cow2.EntityID)
	c.AwaitEntityEvent(cow2.EntityID, 18)
	servertest.UntilTicks(t, srv, 700, "the cows breed", func() bool { return srv.AdvancementObtained("Packer", "pk:baby", "c") })
	if srv.AdvancementObtained("Packer", "pk:adult", "c") {
		t.Error("the child is not a baby")
	}
}

func TestPackCriterionTestsItsCondition(t *testing.T) {
	runPackRows(t, []packRow{
		{"effects amplifier", []packCriterionFile{
			{"fast", "effects_changed", `{"effects":{"minecraft:speed":{"amplifier":{"min":1}}}}`},
		}, func(t *testing.T, srv *server.Server, c *servertest.Client) {
			c.ChatCommand("effect give Packer minecraft:speed 100 0")
			c.Settle()
			servertest.RunTicks(t, srv, 5)
			if obtained(srv, "fast") {
				t.Fatal("Speed I obtained a criterion that wants amplifier 1 or more")
			}
			c.ChatCommand("effect give Packer minecraft:speed 100 1")
			servertest.UntilTicks(t, srv, 20, "Speed II", func() bool { return obtained(srv, "fast") })
		}},
		{"inventory custom data", []packCriterionFile{
			{"marked", "inventory_changed", `{"items":[{"items":"minecraft:stick","predicates":{"minecraft:custom_data":"{a:1b}"}}]}`},
		}, func(t *testing.T, srv *server.Server, c *servertest.Client) {
			give(srv, t, "Packer", "stick")
			c.Settle()
			if obtained(srv, "marked") {
				t.Fatal("a plain stick obtained the custom_data advancement")
			}
			srv.GiveSlot("Packer", player.HotbarSlot, stackWithData(t, "stick"))
			c.Settle()
			servertest.UntilTicks(t, srv, 40, "the marked stick obtains it", func() bool { return obtained(srv, "marked") })
		}},
		{"killed entity tags", []packCriterionFile{
			{"boss", "player_killed_entity", `{"entity":[` + entityCond(`{"minecraft:entity_tags":{"all_of":["boss"]}}`) + `]}`},
		}, func(t *testing.T, srv *server.Server, c *servertest.Client) {
			give(srv, t, "Packer", "netherite_sword")
			c.Settle()
			meleeHit(t, srv, c, "Packer", "minecraft:chicken", false)
			servertest.RunTicks(t, srv, 40)
			if obtained(srv, "boss") {
				t.Fatal("an untagged chicken's kill fired the entity_tags criterion")
			}
			meleeHit(t, srv, c, "Packer", "minecraft:chicken", true)
			servertest.UntilTicks(t, srv, 40, "the tagged chicken's kill", func() bool { return obtained(srv, "boss") })
		}},
	})
}

func meleeHit(t *testing.T, srv *server.Server, c *servertest.Client, name, kind string, boss bool) {
	t.Helper()
	var id int32
	if boss {
		id = srv.SpawnMobTagged(kind, 0.5, 64, 2.0, nbt.Compound{"Tags": nbt.List{Elem: nbt.TypeString, Items: []nbt.Tag{nbt.String("boss")}}})
	} else {
		id = srv.SpawnMob(kind, 0.5, 64, 2.0)
	}
	c.Settle()
	servertest.AwaitFullSwing(t, srv, name)
	c.AttackLanded(srv, name, id)
}

func TestPackHurtEntityFiresOnAMeleeHitAndTestsDealtDamage(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "any", "player_hurt_entity", `{}`)
	packCriterion(t, dir, "five", "player_hurt_entity", `{"damage":{"dealt":{"min":5}}}`)
	srv, c := joinOp(t, cfg, "Packer")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	meleeHit(t, srv, c, "Packer", "minecraft:zombie", false)
	servertest.UntilTicks(t, srv, 20, "the unconditioned criterion", func() bool { return srv.AdvancementObtained("Packer", "pk:any", "c") })
	if srv.AdvancementObtained("Packer", "pk:five", "c") {
		t.Fatal("a bare hand's hit of 1 fired the dealt.min 5 criterion")
	}
	give(srv, t, "Packer", "diamond_sword")
	c.Settle()
	meleeHit(t, srv, c, "Packer", "minecraft:zombie", false)
	servertest.UntilTicks(t, srv, 20, "the dealt.min 5 criterion", func() bool { return srv.AdvancementObtained("Packer", "pk:five", "c") })
}

func TestPackEntityKilledPlayerTestsEntityType(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	for _, kind := range []string{"zombie", "skeleton"} {
		packCriterion(t, dir, kind, "entity_killed_player",
			`{"entity":[{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:entity_type":"minecraft:`+kind+`"}}]}`)
	}
	srv, c := joinOp(t, cfg, "Packer")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	srv.SetHealth("Packer", 1)
	id := srv.SpawnMob("minecraft:zombie", 0.5, 64, 1.0)
	srv.SetMobTargetPlayer(id, "Packer")
	servertest.UntilTicks(t, srv, 400, "the zombie's kill", func() bool { return srv.AdvancementObtained("Packer", "pk:zombie", "c") })
	if srv.AdvancementObtained("Packer", "pk:skeleton", "c") {
		t.Error("a zombie's kill fired the skeleton criterion")
	}
}

func TestPackEntityHurtPlayerTestsSourceEntityAndType(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "zombie", "entity_hurt_player", `{"damage":{"source_entity":{"minecraft:entity_type":"minecraft:zombie"}}}`)
	packCriterion(t, dir, "skeleton", "entity_hurt_player", `{"damage":{"source_entity":{"minecraft:entity_type":"minecraft:skeleton"}}}`)
	packCriterion(t, dir, "shot", "entity_hurt_player", `{"damage":{"type":{"tags":[{"id":"minecraft:is_projectile","expected":true}]}}}`)
	for _, key := range []string{"direct_entity", "source_entity"} {
		for _, kind := range []string{"zombie", "skeleton"} {
			packCriterion(t, dir, key+"_"+kind, "entity_hurt_player",
				`{"damage":{"type":{"`+key+`":{"minecraft:entity_type":"minecraft:`+kind+`"}}}}`)
		}
	}
	for name, damage := range map[string]string{
		"shot_direct_arrow":      `"direct_entity":{"minecraft:entity_type":"minecraft:arrow"}`,
		"shot_source_skeleton":   `"source_entity":{"minecraft:entity_type":"minecraft:skeleton"}`,
		"shot_direct_skeleton":   `"direct_entity":{"minecraft:entity_type":"minecraft:skeleton"}`,
		"shot_source_arrow":      `"source_entity":{"minecraft:entity_type":"minecraft:arrow"}`,
		"shot_direct_burning":    `"direct_entity":{"minecraft:entity_type":"minecraft:arrow","minecraft:flags":{"is_on_fire":true}}`,
		"shot_direct_unlit":      `"direct_entity":{"minecraft:entity_type":"minecraft:arrow","minecraft:flags":{"is_on_fire":false}}`,
		"shot_direct_moving":     `"direct_entity":{"minecraft:entity_type":"minecraft:arrow","minecraft:movement":{"speed":{"min":1}}}`,
		"shot_direct_stationary": `"direct_entity":{"minecraft:entity_type":"minecraft:arrow","minecraft:movement":{"speed":{"max":0}}}`,
	} {
		packCriterion(t, dir, name, "entity_hurt_player", `{"damage":{"type":{`+damage+`}}}`)
	}
	srv, c := joinOp(t, cfg, "Packer")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	id := srv.SpawnMob("minecraft:zombie", 0.5, 64, 1.0)
	srv.SetMobTargetPlayer(id, "Packer")
	servertest.UntilTicks(t, srv, 400, "the zombie's hit", func() bool { return srv.AdvancementObtained("Packer", "pk:zombie", "c") })
	for _, key := range []string{"direct_entity", "source_entity"} {
		if !srv.AdvancementObtained("Packer", "pk:"+key+"_zombie", "c") {
			t.Errorf("a zombie's hit did not fire the damage.type.%s zombie criterion", key)
		}
		if srv.AdvancementObtained("Packer", "pk:"+key+"_skeleton", "c") {
			t.Errorf("a zombie's hit fired the damage.type.%s skeleton criterion", key)
		}
	}
	if srv.AdvancementObtained("Packer", "pk:skeleton", "c") {
		t.Error("a zombie's hit fired the skeleton source_entity criterion")
	}
	if srv.AdvancementObtained("Packer", "pk:shot", "c") {
		t.Error("a zombie's melee hit fired the is_projectile criterion")
	}

	srv.KillMob(id)
	skeleton := srv.SpawnMob("minecraft:skeleton", 8.5, 64, 0.5)
	shaft := srv.ShootMobArrowFrom(skeleton, 3.5, 65.2, 0.5, -3, 0, 0)
	if shaft == 0 {
		t.Fatal("the skeleton's arrow never flew")
	}
	srv.IgniteArrow(shaft, 100)
	servertest.RunTicks(t, srv, 8)
	for name, want := range map[string]bool{
		"shot_direct_arrow": true, "shot_source_skeleton": true, "shot_direct_burning": true, "shot_direct_moving": true,
		"shot_direct_skeleton": false, "shot_source_arrow": false, "shot_direct_unlit": false, "shot_direct_stationary": false,
	} {
		if got := srv.AdvancementObtained("Packer", "pk:"+name, "c"); got != want {
			t.Errorf("a skeleton's burning arrow: %s obtained = %v, want %v", name, got, want)
		}
	}
}

func TestPackOwnerlessProjectileIsItsOwnDamageSource(t *testing.T) {
	for _, shot := range []struct {
		kind  string
		shoot func(*server.Server, float64, float64, float64, float64, float64, float64) int32
	}{
		{"arrow", (*server.Server).ShootArrow},
		{"trident", (*server.Server).ShootTrident},
	} {
		t.Run(shot.kind, func(t *testing.T) {
			cfg, data := packConfig(t)
			dir := filepath.Join(data, "pk", "advancement")
			projectile := `{"minecraft:entity_type":"minecraft:` + shot.kind + `"}`
			packCriterion(t, dir, "source", "entity_hurt_player", `{"damage":{"type":{"source_entity":`+projectile+`}}}`)
			packCriterion(t, dir, "direct", "entity_hurt_player", `{"damage":{"type":{"direct_entity":`+projectile+`,"is_direct":true}}}`)
			packCriterion(t, dir, "indirect", "entity_hurt_player", `{"damage":{"type":{"direct_entity":`+projectile+`,"is_direct":false}}}`)

			srv, c := joinOp(t, cfg, "Packer")
			c.MoveToGround(0.5, 64, 0.5, true)
			c.Settle()
			servertest.HoldTicks(t, srv)
			if id := shot.shoot(srv, 3.5, 65.2, 0.5, -3, 0, 0); id == 0 {
				t.Fatal("the ownerless projectile never flew")
			}
			servertest.RunTicks(t, srv, 8)
			for name, want := range map[string]bool{"source": true, "direct": true, "indirect": false} {
				if got := srv.AdvancementObtained("Packer", "pk:"+name, "c"); got != want {
					t.Errorf("%s obtained = %v, want %v", name, got, want)
				}
			}
		})
	}
}

type packCriterionFile struct{ name, trigger, conditions string }

type packRow struct {
	name     string
	criteria []packCriterionFile
	run      func(t *testing.T, srv *server.Server, c *servertest.Client)
}

func runPackRows(t *testing.T, rows []packRow) {
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			cfg, data := packConfig(t)
			for _, f := range row.criteria {
				packCriterion(t, filepath.Join(data, "pk", "advancement"), f.name, f.trigger, f.conditions)
			}
			srv, c := joinOp(t, cfg, "Packer")
			c.MoveToGround(0.5, 64, 0.5, true)
			c.Settle()
			row.run(t, srv, c)
		})
	}
}

func obtained(srv *server.Server, name string) bool {
	return srv.AdvancementObtained("Packer", "pk:"+name, "c")
}

func TestPackCriterionFiresForItsHurtOrKilledEntity(t *testing.T) {
	zombie := `{"entity":[` + entityCond(`{"minecraft:entity_type":"minecraft:zombie"}`) + `]}`
	mannequin := `{"entity":[` + entityCond(`{"minecraft:entity_type":"minecraft:mannequin"}`) + `]}`
	runPackRows(t, []packRow{
		{"killing blow", []packCriterionFile{
			{"player", "player_killed_entity", `{"killing_blow":{"source_entity":{"minecraft:entity_type":"minecraft:player"}}}`},
			{"zombie", "player_killed_entity", `{"killing_blow":{"source_entity":{"minecraft:entity_type":"minecraft:zombie"}}}`},
		}, func(t *testing.T, srv *server.Server, c *servertest.Client) {
			give(srv, t, "Packer", "netherite_sword")
			c.Settle()
			meleeHit(t, srv, c, "Packer", "minecraft:chicken", false)
			servertest.UntilTicks(t, srv, 40, "the melee kill", func() bool { return obtained(srv, "player") })
			if obtained(srv, "zombie") {
				t.Error("a player's kill fired the zombie killing_blow criterion")
			}
		}},
		{"melee hit of a mannequin", []packCriterionFile{
			{"any", "player_hurt_entity", `{}`},
			{"zombie", "player_hurt_entity", zombie},
			{"mannequin", "player_hurt_entity", mannequin},
		}, func(t *testing.T, srv *server.Server, c *servertest.Client) {
			id := srv.SpawnMannequinForTest(0.5, 64, 2.0)
			c.Settle()
			servertest.AwaitFullSwing(t, srv, "Packer")
			c.AttackLanded(srv, "Packer", id)
			servertest.UntilTicks(t, srv, 20, "the unconditioned criterion", func() bool { return obtained(srv, "any") })
			servertest.UntilTicks(t, srv, 20, "the mannequin criterion", func() bool { return obtained(srv, "mannequin") })
			if obtained(srv, "zombie") {
				t.Fatal("a mannequin's hit fired the zombie criterion")
			}
		}},
		{"arrow hit of a mannequin", []packCriterionFile{
			{"zombie", "player_hurt_entity", zombie},
			{"mannequin", "player_hurt_entity", mannequin},
		}, func(t *testing.T, srv *server.Server, c *servertest.Client) {
			c.ChatCommand("summon mannequin 3.5 64 3.5 {immovable:1b}")
			c.Settle()
			owner := servertest.UuidWords(protocol.OfflineUUID("Packer"))
			c.ChatCommand(fmt.Sprintf("summon arrow 3.5 65 2 {Motion:[0d,0d,1.5d],NoGravity:1b,Owner:[I;%d,%d,%d,%d]}", owner[0], owner[1], owner[2], owner[3]))
			servertest.UntilTicks(t, srv, 20, "the mannequin criterion", func() bool { return obtained(srv, "mannequin") })
			if obtained(srv, "zombie") {
				t.Fatal("a mannequin's arrow hit fired the zombie criterion")
			}
		}},
		{"snowball hit of a blaze", []packCriterionFile{{"any", "player_hurt_entity", `{}`}},
			func(t *testing.T, srv *server.Server, c *servertest.Client) {
				thrownHit(t, srv, c, "blaze", "snowball")
			}},
		{"wind charge hit of a cow", []packCriterionFile{{"any", "player_hurt_entity", `{}`}},
			func(t *testing.T, srv *server.Server, c *servertest.Client) {
				thrownHit(t, srv, c, "cow", "wind_charge")
			}},
		{"damage command by a player", []packCriterionFile{{"any", "player_hurt_entity", `{}`}},
			func(t *testing.T, srv *server.Server, c *servertest.Client) {
				srv.SpawnMob("minecraft:cow", 3.5, 64, 3.5)
				c.Settle()
				c.ChatCommand("damage @e[type=cow,limit=1] 2 minecraft:generic")
				servertest.RunTicks(t, srv, 10)
				if obtained(srv, "any") {
					t.Fatal("a /damage without a player cause fired the criterion")
				}
				c.ChatCommand("damage @e[type=cow,limit=1] 2 minecraft:generic by Packer")
				servertest.UntilTicks(t, srv, 20, "the criterion", func() bool { return obtained(srv, "any") })
			}},
		{"firework burst hit of a cow", []packCriterionFile{{"any", "player_hurt_entity", `{}`}},
			func(t *testing.T, srv *server.Server, c *servertest.Client) {
				srv.SpawnMobTagged("minecraft:cow", 3.5, 64, 3.5, nbt.Compound{"NoAI": nbt.Byte(1)})
				c.Settle()
				owner := servertest.UuidWords(protocol.OfflineUUID("Packer"))
				c.ChatCommand(fmt.Sprintf(`summon firework_rocket 3.5 64.5 6 {LifeTime:1,Owner:[I;%d,%d,%d,%d],FireworksItem:{id:"minecraft:firework_rocket",count:1,components:{"minecraft:fireworks":{flight_duration:1,explosions:[{shape:"small_ball",colors:[16711680]}]}}}}`, owner[0], owner[1], owner[2], owner[3]))
				servertest.UntilTicks(t, srv, 40, "the criterion", func() bool { return obtained(srv, "any") })
			}},
		{"thorns armour hurting a zombie", []packCriterionFile{{"any", "player_hurt_entity", `{}`}},
			func(t *testing.T, srv *server.Server, c *servertest.Client) {
				srv.GiveSlot("Packer", player.ArmorSlot+1, servertest.EnchantedStack(t, "minecraft:diamond_chestplate", "minecraft:thorns", 3))
				id := srv.SpawnMob("minecraft:zombie", 0.5, 64, 1.5)
				srv.SetMobTargetPlayer(id, "Packer")
				servertest.UntilTicks(t, srv, 1200, "the criterion", func() bool { return obtained(srv, "any") })
			}},
		{"interaction hit", []packCriterionFile{
			{"interaction", "player_hurt_entity", `{"entity":[` + entityCond(`{"minecraft:entity_type":"minecraft:interaction"}`) + `]}`},
			{"two", "player_hurt_entity", `{"damage":{"dealt":{"min":2}}}`},
		}, func(t *testing.T, srv *server.Server, c *servertest.Client) {
			c.ChatCommand("summon interaction 0.5 64 2 {width:1f,height:1f}")
			c.Settle()
			id := srv.FixtureIDForTest(entity.FixtureInteraction)
			c.Attack(id)
			servertest.UntilTicks(t, srv, 20, "the interaction criterion", func() bool { return obtained(srv, "interaction") })
			if obtained(srv, "two") {
				t.Fatal("an interaction's 1-damage blow fired the dealt.min 2 criterion")
			}
		}},
	})
}

func entityCond(predicate string) string {
	return `{"condition":"minecraft:entity_properties","entity":"this","predicate":` + predicate + `}`
}

func tagCond(tag string) string {
	return entityCond(`{"minecraft:nbt":"{Tags:[\"` + tag + `\"]}"}`)
}

func TestPackTameAnimalTestsItsEntityCondition(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "right", "tame_animal", `{"entity":[`+tagCond("pet")+`]}`)
	packCriterion(t, dir, "wrong", "tame_animal", `{"entity":[`+tagCond("other")+`]}`)
	srv, c := joinOp(t, cfg, "Packer")
	servertest.HoldTicks(t, srv)
	c.MoveToGround(0.5, 64, 0.5, true)
	srv.GiveSlot("Packer", player.HotbarSlot, servertest.ItemStack(t, "minecraft:bone", 64))
	c.Settle()
	id := srv.SpawnMob("minecraft:wolf", 1.5, 64, 0.5)
	srv.SetMobNoAI(id)
	c.ChatCommand("tag @e[type=minecraft:wolf] add pet")
	c.Settle()
	for range 64 {
		if srv.AdvancementObtained("Packer", "pk:right", "c") {
			break
		}
		c.UseOn(id)
		c.Settle()
	}
	if !srv.AdvancementObtained("Packer", "pk:right", "c") {
		t.Fatal("the tagged wolf's taming did not fire the criterion")
	}
	if srv.AdvancementObtained("Packer", "pk:wrong", "c") {
		t.Error("a criterion wanting another tag fired")
	}
}

func TestPackSummonedEntityTestsItsEntityCondition(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "here", "summoned_entity",
		`{"entity":[`+entityCond(`{"minecraft:entity_type":"minecraft:iron_golem","minecraft:location":{"dimension":"minecraft:overworld"}}`)+`]}`)
	packCriterion(t, dir, "nether", "summoned_entity",
		`{"entity":[`+entityCond(`{"minecraft:entity_type":"minecraft:iron_golem","minecraft:location":{"dimension":"minecraft:the_nether"}}`)+`]}`)
	cfg.GameMode = "creative"
	srv, c := joinOp(t, cfg, "Packer")
	srv.GiveSlot("Packer", player.HotbarSlot, servertest.ItemStack(t, "minecraft:carved_pumpkin", 1))
	c.Settle()
	iron := servertest.MustState(t, "minecraft:iron_block", nil)
	for _, at := range [][3]int32{{-3, 64, 3}, {-4, 65, 3}, {-3, 65, 3}, {-2, 65, 3}} {
		srv.SetBlock(at[0], at[1], at[2], iron)
	}
	c.PlaceBlock(-3, 65, 3, protocol.FaceTop)
	c.Settle()
	servertest.UntilTicks(t, srv, 20, "the golem's criterion", func() bool { return srv.AdvancementObtained("Packer", "pk:here", "c") })
	if srv.AdvancementObtained("Packer", "pk:nether", "c") {
		t.Error("a nether location fired for an overworld golem")
	}
}

func TestPackCuredZombieVillagerTestsItsConditions(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	profession := func(p string) string {
		return entityCond(`{"minecraft:nbt":"{VillagerData:{profession:\"minecraft:` + p + `\"}}"}`)
	}
	packCriterion(t, dir, "right", "cured_zombie_villager",
		`{"zombie":[`+tagCond("patient")+`],"villager":[`+profession("librarian")+`]}`)
	packCriterion(t, dir, "wrongzombie", "cured_zombie_villager", `{"zombie":[`+tagCond("other")+`]}`)
	packCriterion(t, dir, "wrongvillager", "cured_zombie_villager", `{"villager":[`+profession("farmer")+`]}`)
	srv, c := joinOp(t, cfg, "Packer")
	servertest.HoldTicks(t, srv)
	c.MoveToGround(0.5, 64, 0.5, true)
	srv.GiveSlot("Packer", player.HotbarSlot, servertest.ItemStack(t, "minecraft:golden_apple", 1))
	c.ChatCommand(`summon minecraft:zombie_villager 1.5 64 0.5 {NoAI:1b,Tags:["patient"],VillagerData:{profession:"minecraft:librarian",level:1,type:"minecraft:plains"}}`)
	id := c.AwaitSpawn(zombieVillagerType(t)).EntityID
	c.ChatCommand(`effect give @e[type=minecraft:zombie_villager] minecraft:weakness 60`)
	c.Settle()
	c.UseOn(id)
	c.AwaitEntityEvent(id, protocol.EntityStatusZombieVillagerCure)
	c.ChatCommand(`data merge entity @e[type=minecraft:zombie_villager,limit=1] {ConversionTime:2}`)
	c.Settle()
	servertest.UntilTicks(t, srv, 60, "the cure's criterion", func() bool { return srv.AdvancementObtained("Packer", "pk:right", "c") })
	for _, wrong := range []string{"wrongzombie", "wrongvillager"} {
		if srv.AdvancementObtained("Packer", "pk:"+wrong, "c") {
			t.Errorf("%s fired", wrong)
		}
	}
}

func TestPackStartedRidingTestsItsVehicle(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	vehicle := func(tag string) string {
		return `{"player":[` + entityCond(`{"minecraft:vehicle":{"minecraft:nbt":"{Tags:[\"`+tag+`\"]}"}}`) + `]}`
	}
	packCriterion(t, dir, "wrong", "started_riding", vehicle("other"))
	packCriterion(t, dir, "right", "started_riding", vehicle("mount"))
	srv, c := joinOp(t, cfg, "Packer")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	boat := srv.SpawnBoat(2.5, 64, 0.5, "minecraft:oak_boat")
	c.ChatCommand("tag @e[type=minecraft:oak_boat] add mount")
	c.Settle()
	c.UseOn(boat)
	servertest.AwaitPassengersFor(c, boat)
	servertest.UntilTicks(t, srv, 20, "the vehicle's criterion", func() bool { return srv.AdvancementObtained("Packer", "pk:right", "c") })
	if srv.AdvancementObtained("Packer", "pk:wrong", "c") {
		t.Error("a criterion wanting another vehicle tag fired")
	}
}

func zombieVillagerType(t *testing.T) int32 {
	t.Helper()
	id, ok := registry.EntityTypeID("minecraft:zombie_villager")
	if !ok {
		t.Fatal("no zombie_villager entity type")
	}
	return id
}

func TestPackHurtEntityFiresOnAPlayerLitTNTBlast(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	cow := `{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:entity_type":"minecraft:cow"}}`
	packCriterion(t, dir, "any", "player_hurt_entity", `{"entity":[`+cow+`]}`)
	packCriterion(t, dir, "dealt", "player_hurt_entity", `{"entity":[`+cow+`],"damage":{"dealt":{"min":1},"taken":{"min":1}}}`)
	packCriterion(t, dir, "huge", "player_hurt_entity", `{"entity":[`+cow+`],"damage":{"dealt":{"min":1000}}}`)
	srv, c := joinOp(t, cfg, "Packer")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	srv.SpawnMob("minecraft:cow", 20.5, 64, 4.5)
	srv.SpawnTNT(20.5, 64, 4.5, 1)
	servertest.RunTicks(t, srv, 3)
	if srv.AdvancementObtained("Packer", "pk:any", "c") {
		t.Fatal("a TNT nobody lit fired the player's player_hurt_entity")
	}
	srv.SpawnMob("minecraft:cow", 20.5, 64, 4.5)
	srv.SpawnPlayerTNT("Packer", 20.5, 64, 4.5, 1)
	servertest.UntilTicks(t, srv, 5, "the player-lit blast's hurt", func() bool { return srv.AdvancementObtained("Packer", "pk:any", "c") })
	if !srv.AdvancementObtained("Packer", "pk:dealt", "c") {
		t.Error("the blast's damage before and after armor did not match a range above zero")
	}
	if srv.AdvancementObtained("Packer", "pk:huge", "c") {
		t.Error("a criterion wanting 1000 damage fired for a TNT blast")
	}
}

func TestPackHurtEntityFiresOnASweepsSecondaryTarget(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "pig", "player_hurt_entity",
		`{"entity":[{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:entity_type":"minecraft:pig"}}]}`)
	srv, c := joinOp(t, cfg, "Packer")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	give(srv, t, "Packer", "iron_sword")
	cow := srv.SpawnMob("minecraft:cow", 0.5, 64, 2.0)
	srv.SpawnMob("minecraft:pig", 1.5, 64, 2.0)
	c.Settle()
	servertest.AwaitFullSwing(t, srv, "Packer")
	c.AttackLanded(srv, "Packer", cow)
	servertest.UntilTicks(t, srv, 20, "the pig criterion", func() bool { return srv.AdvancementObtained("Packer", "pk:pig", "c") })
}

func TestPackHurtEntityFiresOnASpearJab(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "zombie", "player_hurt_entity",
		`{"entity":[{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:entity_type":"minecraft:zombie"}}]}`)
	packCriterion(t, dir, "pig", "player_hurt_entity",
		`{"entity":[{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:entity_type":"minecraft:pig"}}]}`)
	srv, c := joinOp(t, cfg, "Packer")
	c.FacePlayer(0.5, 64, 0.5, 0, 0)
	c.Settle()
	srv.StopTick()
	srv.GiveSlot("Packer", player.HotbarSlot, servertest.ItemStack(t, "minecraft:wooden_spear", 1))
	srv.TickSurvival()
	srv.SetMobBaby(srv.SpawnMob("minecraft:zombie", 0.5, 64, 3.5), false)
	for i := 0; srv.AttackTicks("Packer") < 13; i++ {
		if i > 26 {
			t.Fatal("the spear never charged")
		}
		srv.TickSurvival()
	}
	c.Stab()
	c.Settle()
	srv.TickSurvival()
	servertest.UntilTicks(t, srv, 20, "the zombie criterion", func() bool { return srv.AdvancementObtained("Packer", "pk:zombie", "c") })
	if srv.AdvancementObtained("Packer", "pk:pig", "c") {
		t.Fatal("a jab of a zombie fired the pig criterion")
	}
}

func TestPackHurtEntityFiresOnAPlayerLitTNTBlastOfTheEnderDragon(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "dragon", "player_hurt_entity",
		`{"entity":[{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:entity_type":"minecraft:ender_dragon"}}],"damage":{"taken":{"min":0.01}}}`)
	srv, c := joinOp(t, cfg, "Packer")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	srv.SpawnMob("minecraft:ender_dragon", 20.5, 64, 4.5)
	srv.SpawnPlayerTNT("Packer", 20.5, 64, 4.5, 1)
	servertest.UntilTicks(t, srv, 5, "the player-lit blast's hurt of the dragon", func() bool { return srv.AdvancementObtained("Packer", "pk:dragon", "c") })
}

func TestPackKilledEntityByFangsIsIndirectMagic(t *testing.T) {
	cfg, data := packConfig(t)
	writePackFile(t, filepath.Join(data, "pk", "tags", "damage_type", "indirect_magic.json"), `{"values":["minecraft:indirect_magic"]}`)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "fangs", "player_killed_entity",
		`{"killing_blow":{"tags":[{"id":"#pk:indirect_magic","expected":true}],"direct_entity":{"minecraft:entity_type":"minecraft:evoker_fangs"}}}`)
	packCriterion(t, dir, "melee", "player_killed_entity", `{"killing_blow":{"direct_entity":{"minecraft:entity_type":"minecraft:player"}}}`)
	srv, c := joinOp(t, cfg, "Packer")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	id := srv.SpawnMob("minecraft:husk", 3.5, 64, 0.5)
	srv.SetMobNoAI(id)
	srv.SetMobHealth(id, 4)
	owner := nbt.Stringify(nbt.Compound{"Owner": nbt.UUIDToIntArray(protocol.OfflineUUID("Packer"))})
	srv.RunLine("summon minecraft:evoker_fangs 3.5 64 0.5 " + owner)
	servertest.UntilTicks(t, srv, 9, "the fangs' kill", func() bool { return srv.AdvancementObtained("Packer", "pk:fangs", "c") })
	if srv.AdvancementObtained("Packer", "pk:melee", "c") {
		t.Error("a fang's kill fired the direct-attack criterion")
	}
}

func TestPackKilledPlayerByFangsHasFangsDirect(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "fangs", "player_killed_entity",
		`{"killing_blow":{"tags":[{"id":"minecraft:bypasses_armor","expected":true}],"direct_entity":{"minecraft:entity_type":"minecraft:evoker_fangs"}}}`)
	srv, c := joinOp(t, cfg, "Packer")
	foe := servertest.DialServer(t, srv).Join("Foe")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	foe.MoveTo(3.5, 64, 0.5, 0, 0)
	foe.SettleKeeping()
	srv.SetPlayerGameMode("Foe", protocol.GameModeSurvival)
	srv.SetHealth("Foe", 4)
	owner := nbt.Stringify(nbt.Compound{"Owner": nbt.UUIDToIntArray(protocol.OfflineUUID("Packer"))})
	srv.RunLine("summon minecraft:evoker_fangs 3.5 64 0.5 " + owner)
	servertest.UntilTicks(t, srv, 9, "the fangs' kill of a player", func() bool { return srv.AdvancementObtained("Packer", "pk:fangs", "c") })
}

func TestPackHurtEntityFiresOnAPlayerOwnedFangsBite(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	ofType := func(name string) string {
		return `{"entity":[{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:entity_type":"minecraft:` + name + `"}}],"damage":{"dealt":{"min":5}}}`
	}
	packCriterion(t, dir, "cow", "player_hurt_entity", ofType("cow"))
	packCriterion(t, dir, "zombie", "player_hurt_entity", ofType("zombie"))
	direct := func(want string) string {
		return `{"damage":{"type":{"is_direct":` + want + `}}}`
	}
	packCriterion(t, dir, "indirect", "player_hurt_entity", direct("false"))
	packCriterion(t, dir, "direct", "player_hurt_entity", direct("true"))
	srv, c := joinOp(t, cfg, "Packer")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	cow := srv.SpawnMob("minecraft:cow", 5.5, 64, 0.5)
	srv.SetMobNoAI(cow)
	owner := servertest.UuidWords(protocol.OfflineUUID("Packer"))
	srv.RunLine(fmt.Sprintf("summon minecraft:evoker_fangs 5.5 64 0.5 {Owner:[I;%d,%d,%d,%d]}", owner[0], owner[1], owner[2], owner[3]))
	servertest.UntilTicks(t, srv, 12, "the fang bite's criterion", func() bool { return srv.AdvancementObtained("Packer", "pk:cow", "c") })
	if srv.AdvancementObtained("Packer", "pk:zombie", "c") {
		t.Fatal("a cow's bite fired the zombie criterion")
	}
	if !srv.AdvancementObtained("Packer", "pk:indirect", "c") {
		t.Fatal("a fang bite did not fire an is_direct false criterion")
	}
	if srv.AdvancementObtained("Packer", "pk:direct", "c") {
		t.Fatal("a fang bite fired an is_direct true criterion")
	}
}

func thrownHit(t *testing.T, srv *server.Server, c *servertest.Client, kind, projectile string) {
	t.Helper()
	srv.SpawnMobTagged("minecraft:"+kind, 3.5, 64, 3.5, nbt.Compound{"NoAI": nbt.Byte(1)})
	c.Settle()
	owner := servertest.UuidWords(protocol.OfflineUUID("Packer"))
	c.ChatCommand(fmt.Sprintf("summon %s 3.5 65 2 {Motion:[0d,0d,1.5d],NoGravity:1b,Owner:[I;%d,%d,%d,%d]}", projectile, owner[0], owner[1], owner[2], owner[3]))
	servertest.UntilTicks(t, srv, 20, "the criterion", func() bool { return obtained(srv, "any") })
}

func TestPackFishingRodHookedChecksRodEntityAndHookedItem(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	lureRod := `"rod":{"items":"minecraft:fishing_rod","predicates":{"minecraft:enchantments":[{"enchantments":"minecraft:lure","levels":{"min":2}}]}}`
	entityOf := func(kind string) string {
		return `"entity":[{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:entity_type":"minecraft:` + kind + `"}}]`
	}
	packCriterion(t, dir, "lure_cow", "fishing_rod_hooked",
		`{`+lureRod+`,`+entityOf("cow")+`}`)
	packCriterion(t, dir, "hooked_diamond", "fishing_rod_hooked",
		`{`+entityOf("item")+`,"item":{"items":"minecraft:diamond"}}`)
	packCriterion(t, dir, "bobber_catch", "fishing_rod_hooked",
		`{`+lureRod+`,`+entityOf("fishing_bobber")+`}`)

	srv, c := joinOp(t, cfg, "Packer")
	c.MoveTo(0.5, 64, 0.5, -90, 10)
	c.Settle()
	servertest.HoldTicks(t, srv)

	plainRod := servertest.ItemStack(t, "minecraft:fishing_rod", 1)
	lure2Rod := servertest.EnchantedStack(t, "minecraft:fishing_rod", "minecraft:lure", 2)

	castAndReel := func(yaw, pitch float32, ticks int) {
		servertest.UseHeld(c, yaw, pitch)
		c.Settle()
		servertest.RunTicks(t, srv, ticks)
		servertest.UseHeld(c, yaw, pitch)
		c.Settle()
		servertest.RunTicks(t, srv, 2)
	}

	srv.GiveSlot("Packer", player.HotbarSlot, lure2Rod)
	pig := srv.SpawnMob("minecraft:pig", 3.5, 64, 0.5)
	srv.SetMobNoAI(pig)
	castAndReel(-90, 10, 10)
	if obtained(srv, "lure_cow") {
		t.Fatal("hooking a pig with a lure II rod granted pk:lure_cow")
	}
	srv.RunLine("kill @e[type=minecraft:pig]")
	servertest.RunTicks(t, srv, 1)

	srv.GiveSlot("Packer", player.HotbarSlot, plainRod)
	cow := srv.SpawnMob("minecraft:cow", 3.5, 64, 0.5)
	srv.SetMobNoAI(cow)
	castAndReel(-90, 10, 10)
	if obtained(srv, "lure_cow") {
		t.Fatal("hooking a cow with an unenchanted rod granted pk:lure_cow")
	}

	srv.GiveSlot("Packer", player.HotbarSlot, lure2Rod)
	castAndReel(-90, 10, 10)
	if !obtained(srv, "lure_cow") {
		t.Fatal("hooking a cow with a lure II rod did not grant pk:lure_cow")
	}
	srv.RunLine("kill @e[type=minecraft:cow]")
	servertest.RunTicks(t, srv, 1)

	c.MoveTo(0.5, 64, 0.5, -90, 0)
	c.Settle()
	srv.RunLine(`summon minecraft:item 2.5 65.5 0.5 {Item:{id:"minecraft:dirt",count:1},NoGravity:1b,PickupDelay:32767}`)
	castAndReel(-90, 0, 10)
	if obtained(srv, "hooked_diamond") {
		t.Fatal("hooking a dirt item granted pk:hooked_diamond")
	}
	srv.RunLine("kill @e[type=minecraft:item]")
	servertest.RunTicks(t, srv, 1)
	srv.RunLine(`summon minecraft:item 2.5 65.5 0.5 {Item:{id:"minecraft:diamond",count:1},NoGravity:1b,PickupDelay:32767}`)
	castAndReel(-90, 0, 10)
	if !obtained(srv, "hooked_diamond") {
		t.Fatal("hooking a diamond item did not grant pk:hooked_diamond")
	}

	for x := int32(1); x <= 3; x++ {
		for z := int32(2); z <= 4; z++ {
			srv.SetBlock(x, 63, z, servertest.MustState(t, "minecraft:water", nil))
		}
	}
	c.MoveTo(2.5, 64, 1.5, 0, 40)
	c.Settle()
	servertest.UseHeld(c, 0, 40)
	c.Settle()
	servertest.RunTicks(t, srv, 20)
	if !srv.WindBobberBite("Packer") {
		t.Fatal("no bobber was out to wind a bite")
	}
	servertest.RunTicks(t, srv, 1)
	servertest.UseHeld(c, 0, 40)
	c.Settle()
	servertest.RunTicks(t, srv, 2)
	if !obtained(srv, "bobber_catch") {
		t.Fatal("catching from water with a lure II rod did not grant pk:bobber_catch")
	}
}

func TestPackSlideDownBlockTestsBlockAndState(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "honey", "slide_down_block", `{"blocks":"minecraft:honey_block"}`)
	packCriterion(t, dir, "stone", "slide_down_block", `{"blocks":"minecraft:stone"}`)
	packCriterion(t, dir, "wrongstate", "slide_down_block", `{"blocks":"minecraft:honey_block","state":{"powered":"true"}}`)
	srv, c := joinOp(t, cfg, "Packer")
	honey := servertest.MustState(t, "minecraft:honey_block", nil)
	for y := int32(64); y <= 100; y++ {
		srv.SetBlock(2, y, 0, honey)
	}
	servertest.HoldTicks(t, srv)
	y := 100.5
	c.MoveToGround(3.28, y, 0.5, false)
	c.Settle()
	for range 25 {
		y -= 0.3
		c.MoveToGround(3.28, y, 0.5, false)
		c.Settle()
		servertest.RunTicks(t, srv, 1)
	}
	if !srv.AdvancementObtained("Packer", "pk:honey", "c") {
		t.Error("sliding down a honey block did not fire the honey_block criterion")
	}
	if srv.AdvancementObtained("Packer", "pk:stone", "c") {
		t.Error("sliding down a honey block fired the stone criterion")
	}
	if srv.AdvancementObtained("Packer", "pk:wrongstate", "c") {
		t.Error("sliding down a honey block fired a criterion wanting a state property honey_block lacks")
	}
}

func TestPackKillMobNearSculkCatalystTestsEntityAndKillingBlow(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	zombie := `{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:entity_type":"minecraft:zombie"}}`
	pig := `{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:entity_type":"minecraft:pig"}}`
	packCriterion(t, dir, "right", "kill_mob_near_sculk_catalyst",
		`{"entity":[`+zombie+`],"killing_blow":{"direct_entity":{"minecraft:entity_type":"minecraft:player"}}}`)
	packCriterion(t, dir, "wrongmob", "kill_mob_near_sculk_catalyst", `{"entity":[`+pig+`]}`)
	packCriterion(t, dir, "wrongblow", "kill_mob_near_sculk_catalyst",
		`{"entity":[`+zombie+`],"killing_blow":{"is_direct":false}}`)
	srv, c := joinOp(t, cfg, "Packer")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	srv.SetBlock(4, 64, 2, servertest.MustState(t, "minecraft:sculk_catalyst", map[string]string{"bloom": "false"}))
	srv.GiveSlot("Packer", player.HotbarSlot, servertest.EnchantedStack(t, "minecraft:netherite_sword", "minecraft:sharpness", 5))
	id := srv.SpawnMob("minecraft:zombie", 1.5, 64, 2.5)
	srv.SetMobNoAI(id)
	srv.SetMobHealth(id, 4)
	c.Settle()
	servertest.AwaitFullSwing(t, srv, "Packer")
	c.AttackLanded(srv, "Packer", id)
	servertest.UntilTicks(t, srv, 20, "the sculk catalyst criterion", func() bool {
		return srv.AdvancementObtained("Packer", "pk:right", "c")
	})
	if srv.AdvancementObtained("Packer", "pk:wrongmob", "c") {
		t.Error("killing a zombie fired the pig sculk catalyst criterion")
	}
	if srv.AdvancementObtained("Packer", "pk:wrongblow", "c") {
		t.Error("a melee kill fired the indirect killing_blow sculk catalyst criterion")
	}
}

func TestPackLevitationTestsDuration(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "short", "levitation", `{"duration":{"min":5}}`)
	packCriterion(t, dir, "long", "levitation", `{"duration":{"min":20}}`)
	srv, c := joinOp(t, cfg, "Packer")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	c.ChatCommand("effect give Packer minecraft:levitation 5 0 true")
	c.Settle()
	servertest.RunTicks(t, srv, 3)
	if srv.AdvancementObtained("Packer", "pk:short", "c") {
		t.Fatal("levitating for 3 ticks fired a min-5 duration criterion")
	}
	servertest.RunTicks(t, srv, 4)
	if !srv.AdvancementObtained("Packer", "pk:short", "c") {
		t.Error("levitating for 7 ticks did not fire a min-5 duration criterion")
	}
	if srv.AdvancementObtained("Packer", "pk:long", "c") {
		t.Error("levitating for 7 ticks fired a min-20 duration criterion")
	}
	servertest.RunTicks(t, srv, 15)
	if !srv.AdvancementObtained("Packer", "pk:long", "c") {
		t.Error("levitating for 22 ticks did not fire a min-20 duration criterion")
	}
}

func TestPackVillagerTradeTestsVillagerAndItem(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "deal", "villager_trade",
		`{"villager":[`+entityCond(`{"minecraft:entity_type":"minecraft:villager","minecraft:nbt":"{VillagerData:{profession:\"minecraft:farmer\"}}"}`)+`],"item":{"items":"minecraft:bread"}}`)
	srv, connect := servertest.Start(t, cfg)
	w := servertest.WindowedOf(t, "Packer", connect())
	servertest.HoldTicks(t, srv)
	w.MoveTo(0.5, 64, 0.5, 0, 0)
	w.Settle()
	srv.GiveSlot("Packer", player.HotbarSlot, servertest.ItemStack(t, "minecraft:emerald", 16))

	offer := func(sell string) nbt.Compound {
		recipe := nbt.Compound{
			"buy":             nbt.Compound{"id": nbt.String("minecraft:emerald"), "count": nbt.Int(1)},
			"sell":            nbt.Compound{"id": nbt.String("minecraft:" + sell), "count": nbt.Int(1)},
			"maxUses":         nbt.Int(16),
			"xp":              nbt.Int(1),
			"priceMultiplier": nbt.Float(0.05),
		}
		return nbt.Compound{"Recipes": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{recipe}}}
	}
	trade := func(profession, sell string, x float64) {
		const merchantResult = int16(2)
		villager := srv.SpawnVillagerWithOffers("minecraft:"+profession, 2, offer(sell), x, 64, 0.5)
		w.UseOn(villager)
		w.SettleAndCollect(func(id int32, data []byte) {
			if id == protocol.IDPlayOpenScreen {
				w.Window = protocol.NewReader(data).ReadVarInt()
			}
		})
		w.Send(protocol.IDPlaySelectTradeIn, func(b *protocol.Buffer) { b.PutVarInt(0) })
		w.CollectContainerSlots()
		w.Click(merchantResult, 0, protocol.ClickModePickup)
		w.CloseWindow()
		w.Settle()
	}

	trade("librarian", "bread", 1.5)
	if srv.AdvancementObtained("Packer", "pk:deal", "c") {
		t.Fatal("a trade with a librarian obtained the farmer criterion")
	}
	trade("farmer", "apple", -0.5)
	if srv.AdvancementObtained("Packer", "pk:deal", "c") {
		t.Fatal("a trade for an apple obtained the bread criterion")
	}
	trade("farmer", "bread", 0.5)
	if !srv.AdvancementObtained("Packer", "pk:deal", "c") {
		t.Error("a trade with a farmer for bread did not obtain pk:deal")
	}
}

func TestPackBeeNestDestroyedTestsBlockStateBeesAndItem(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "hive", "bee_nest_destroyed",
		`{"blocks":"#minecraft:beehives","state":{"honey_level":"5"},"num_bees_inside":{"min":1,"max":2},"item":{"items":"minecraft:diamond_axe"}}`)
	packCriterion(t, dir, "empty", "bee_nest_destroyed",
		`{"blocks":["minecraft:bee_nest","minecraft:beehive"],"num_bees_inside":0}`)
	srv, c := joinOp(t, cfg, "Packer")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()

	hiveState := func(honey string) uint16 {
		s, ok := registry.FindState("minecraft:beehive", map[string]string{"facing": "north", "honey_level": honey})
		if !ok {
			t.Fatalf("missing beehive state honey_level=%s", honey)
		}
		return s
	}
	breakHive := func(honey string, bees int, tool protocol.ItemStack) {
		srv.GiveSlot("Packer", player.HotbarSlot, tool)
		srv.SetBlock(2, 64, 0, hiveState(honey))
		items := make([]nbt.Tag, bees)
		for i := range bees {
			items[i] = nbt.Compound{
				"entity_data":       nbt.Compound{"id": nbt.String("minecraft:bee")},
				"ticks_in_hive":     nbt.Int(5),
				"min_ticks_in_hive": nbt.Int(600),
			}
		}
		srv.SetBlockEntityTagAt(2, 64, 0, "minecraft:beehive", nbt.Compound{"bees": nbt.List{Elem: nbt.TypeCompound, Items: items}})
		c.BreakBlock(2, 64, 0)
		c.Settle()
		servertest.UntilTicks(t, srv, 40, "beehive broken", func() bool { return srv.BlockAt(2, 64, 0) == 0 })
	}

	plainAxe := servertest.ItemStack(t, "minecraft:diamond_axe", 1)
	silkAxe := servertest.EnchantedStack(t, "minecraft:diamond_axe", "minecraft:silk_touch", 1)
	silkPick := servertest.EnchantedStack(t, "minecraft:diamond_pickaxe", "minecraft:silk_touch", 1)

	breakHive("5", 2, plainAxe)
	if !srv.AdvancementObtained("Packer", "pk:empty", "c") {
		t.Fatal("breaking an occupied beehive without Silk Touch did not release bees before firing num_bees_inside: 0")
	}
	if srv.AdvancementObtained("Packer", "pk:hive", "c") {
		t.Fatal("breaking an occupied beehive without Silk Touch obtained num_bees_inside 1..2")
	}

	breakHive("5", 1, silkPick)
	if srv.AdvancementObtained("Packer", "pk:hive", "c") {
		t.Fatal("breaking with a Silk Touch diamond pickaxe obtained the diamond_axe criterion")
	}
	breakHive("0", 1, silkAxe)
	if srv.AdvancementObtained("Packer", "pk:hive", "c") {
		t.Fatal("breaking honey_level 0 obtained the honey_level 5 criterion")
	}
	breakHive("5", 3, silkAxe)
	if srv.AdvancementObtained("Packer", "pk:hive", "c") {
		t.Fatal("breaking with 3 bees obtained the num_bees_inside 1..2 criterion")
	}
	breakHive("5", 2, silkAxe)
	if !srv.AdvancementObtained("Packer", "pk:hive", "c") {
		t.Error("breaking a honey_level 5 beehive with 2 bees using a Silk Touch diamond axe did not obtain pk:hive")
	}
}

func TestPackDistanceTriggersTestStartPosition(t *testing.T) {
	cfg, data := packConfig(t)
	dir := filepath.Join(data, "pk", "advancement")
	packCriterion(t, dir, "nether_ok", "nether_travel",
		`{"distance":{"horizontal":{"min":5}},"start_position":{"biomes":"minecraft:plains","position":{"x":{"min":0,"max":5},"z":{"min":0,"max":5}}}}`)
	packCriterion(t, dir, "nether_desert", "nether_travel",
		`{"distance":{"horizontal":{"min":5}},"start_position":{"biomes":"minecraft:desert"}}`)
	packCriterion(t, dir, "fall_ok", "fall_from_height",
		`{"distance":{"y":{"min":5}},"start_position":{"biomes":"minecraft:plains","position":{"x":{"min":10,"max":15},"z":{"min":0,"max":5}}}}`)
	srv, c := joinOp(t, cfg, "Packer")
	srv.SetMoveChecks(false)
	servertest.HoldTicks(t, srv)

	c.ChatCommand("tp 20.5 64 2.5")
	c.Settle()
	srv.MovePlayerToDimension("Packer", world.NetherName, 0.5, 40, 0.5)
	srv.MovePlayerToDimension("Packer", world.DimensionName, 40.5, 64, 2.5)
	if srv.AdvancementObtained("Packer", "pk:nether_ok", "c") {
		t.Fatal("nether_travel from x=20.5 obtained start_position x=0..5")
	}
	if srv.AdvancementObtained("Packer", "pk:nether_desert", "c") {
		t.Fatal("nether_travel from plains obtained start_position desert")
	}

	c.ChatCommand("tp 2.5 64 2.5")
	c.Settle()
	srv.MovePlayerToDimension("Packer", world.NetherName, 0.5, 40, 0.5)
	srv.MovePlayerToDimension("Packer", world.DimensionName, 20.5, 64, 2.5)
	if !srv.AdvancementObtained("Packer", "pk:nether_ok", "c") {
		t.Error("nether_travel from (2.5, 64, 2.5) in plains did not obtain pk:nether_ok")
	}
	if srv.AdvancementObtained("Packer", "pk:nether_desert", "c") {
		t.Fatal("nether_travel from plains obtained start_position desert")
	}

	fall := func(x float64) {
		c.MoveToGround(x, 80, 2.5, true)
		c.MoveToGround(x, 79, 2.5, false)
		c.MoveToGround(x, 72, 2.5, false)
		c.MoveToGround(x, 64, 2.5, true)
		c.Settle()
		servertest.RunTicks(t, srv, 2)
	}
	fall(2.5)
	if srv.AdvancementObtained("Packer", "pk:fall_ok", "c") {
		t.Fatal("fall_from_height from x=2.5 obtained start_position x=10..15")
	}
	fall(12.5)
	if !srv.AdvancementObtained("Packer", "pk:fall_ok", "c") {
		t.Error("fall_from_height from (12.5, 80, 2.5) in plains did not obtain pk:fall_ok")
	}
}
