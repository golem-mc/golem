package mobs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

type listedOffer struct {
	cost, costCount, costPredicates int32
	costCustomName                  string
	result                          int32
	maxUses, xp                     int32
	discount                        float32
}

func armorerOffers(t *testing.T, files map[string]string) []listedOffer {
	offers, _ := armorerOfferStacks(t, files)
	return offers
}

func armorerOfferStacks(t *testing.T, files map[string]string) ([]listedOffer, []protocol.ItemStack) {
	return armorerOfferStacksWithNBT(t, files, "")
}

func armorerOfferStacksWithNBT(t *testing.T, files map[string]string, extraNBT string) ([]listedOffer, []protocol.ItemStack) {
	t.Helper()
	cfg := servertest.MobTestConfig()
	cfg.GameMode = "survival"
	cfg.LevelName = t.TempDir()
	for name, content := range files {
		path := filepath.Join(cfg.LevelName, "datapacks", "p", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv, c := servertest.Join(t, cfg, "Villager", servertest.OpsListing(t, "Villager"))
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	if extraNBT != "" {
		extraNBT = "," + extraNBT
	}
	c.ChatCommand(`summon minecraft:villager 1.5 64 0.5 {NoAI:1b,VillagerData:{profession:"minecraft:armorer",level:1,type:"minecraft:plains"}` + extraNBT + `}`)
	id := c.AwaitSpawn(villagerType(t)).EntityID
	c.UseOn(id)
	var payload []byte
	c.SettleAndCollect(func(pid int32, data []byte) {
		if pid == protocol.IDPlayMerchantOffers {
			payload = data
		}
	})
	if payload == nil {
		t.Fatal("no merchant offers")
	}
	r := protocol.NewReader(payload)
	r.ReadVarInt() // window
	count := r.ReadVarInt()
	var out []listedOffer
	var stacks []protocol.ItemStack
	for range count {
		o := listedOffer{cost: r.ReadVarInt(), costCount: r.ReadVarInt()}
		predStack, predIDs, ok := r.ReadExactPredicate()
		if !ok {
			t.Fatal("failed to read cost predicate")
		}
		o.costPredicates = int32(len(predIDs))
		if predStack.CustomName != nil {
			o.costCustomName = predStack.CustomName.Text
		}
		result, _ := r.ReadSlot()
		o.result = result.ItemID
		stacks = append(stacks, result)
		if r.ReadBool() {
			r.ReadVarInt()
			r.ReadVarInt()
			if _, _, ok := r.ReadExactPredicate(); !ok {
				t.Fatal("failed to read secondary cost predicate")
			}
		}
		r.ReadBool() // out of stock
		r.ReadI32()  // uses
		o.maxUses = r.ReadI32()
		o.xp = r.ReadI32()
		r.ReadI32() // special price
		o.discount = r.ReadF32()
		r.ReadI32() // demand
		out = append(out, o)
	}
	if r.Err() != nil {
		t.Fatal(r.Err())
	}
	return out, stacks
}

func TestPackTradesChangeAVillagersOffers(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackTradeSets(nil) })
	emerald, stick := servertest.MustItemID(t, "minecraft:emerald"), servertest.MustItemID(t, "minecraft:stick")
	sword := servertest.MustItemID(t, "minecraft:iron_sword")
	t.Run("pack", func(t *testing.T) {
		offers, stacks := armorerOfferStacks(t, map[string]string{
			"pack.mcmeta": `{"pack":{"description":"p"}}`,
			"data/pk/villager_trade/stick.json": `{"wants":{"id":"minecraft:emerald","count":1},"gives":{"id":"minecraft:stick","count":1},"max_uses":3,"xp":1,` +
				`"given_item_modifier":{"function":"minecraft:set_count","count":{"type":"minecraft:uniform","min":1,"max":32}}}`,
			"data/minecraft/tags/villager_trade/armorer/level_1.json": `{"replace":true,"values":["pk:stick"]}`,
			"data/minecraft/trade_set/armorer/level_1.json":           `{"amount":1,"trades":"#minecraft:armorer/level_1","random_sequence":"pk:armorer"}`,
		})
		if len(offers) != 1 || offers[0].cost != emerald || offers[0].result != stick || offers[0].maxUses != 3 {
			t.Fatalf("offers = %+v, want emerald -> stick with max uses 3", offers)
		}
		if got := stacks[0].Count; got != 27 {
			t.Errorf("result count = %d, want 27 from the trade set's sequence", got)
		}
	})
	t.Run("dynamic", func(t *testing.T) {
		offers, stacks := armorerOfferStacksWithNBT(t, map[string]string{
			"pack.mcmeta": `{"pack":{"description":"p"}}`,
			"data/pk/villager_trade/vip.json": `{` +
				`"wants":{"id":"minecraft:emerald","count":{"type":"minecraft:uniform","min":2,"max":5},"components":{"minecraft:custom_name":"Token"}},` +
				`"gives":{"id":"minecraft:iron_sword","count":1},` +
				`"max_uses":{"type":"minecraft:uniform","min":5,"max":7},` +
				`"xp":{"type":"minecraft:uniform","min":3,"max":4},` +
				`"reputation_discount":{"type":"minecraft:uniform","min":0.25,"max":0.25},` +
				`"merchant_predicate":{"type":"minecraft:entity_properties","entity":"this","predicate":{"nbt":"{Tags:[\"vip\"]}"}},` +
				`"given_item_modifier":{"function":"minecraft:enchant_with_levels","levels":10,"include_additional_cost_component":true}}`,
			"data/pk/villager_trade/rejected.json": `{` +
				`"wants":{"id":"minecraft:emerald","count":1},"gives":{"id":"minecraft:stick","count":1},` +
				`"merchant_predicate":{"type":"minecraft:entity_properties","entity":"this","predicate":{"nbt":"{Tags:[\"other\"]}"}}}`,
			"data/minecraft/tags/villager_trade/armorer/level_1.json": `{"replace":true,"values":["pk:vip","pk:rejected"]}`,
			"data/minecraft/trade_set/armorer/level_1.json":           `{"amount":{"type":"minecraft:uniform","min":2,"max":2},"trades":"#minecraft:armorer/level_1","random_sequence":"pk:dyn"}`,
		}, `Tags:["vip"]`)
		if len(offers) != 1 {
			t.Fatalf("offers = %+v, want only the matching vip trade", offers)
		}
		o := offers[0]
		if o.cost != emerald || o.result != sword || o.costPredicates != 1 || o.costCustomName != "Token" {
			t.Fatalf("offer = %+v, want emerald (custom_name=Token) -> iron_sword", o)
		}
		if o.costCount < 12 || o.costCount > 15 {
			t.Errorf("cost count = %d, want in 12..15 (uniform 2..5 + additional_trade_cost 10)", o.costCount)
		}
		if o.maxUses < 5 || o.maxUses > 7 || o.xp < 3 || o.xp > 4 || o.discount != 0.25 {
			t.Errorf("offer = %+v, want maxUses 5..7, xp 3..4, discount 0.25", o)
		}
		if len(stacks[0].Enchantments) == 0 {
			t.Errorf("sold sword was not enchanted: %+v", stacks[0])
		}
		if _, leaked := registry.StackComponents(stacks[0])["minecraft:additional_trade_cost"]; leaked {
			t.Error("minecraft:additional_trade_cost leaked onto sold stack")
		}
	})
	t.Run("vanilla", func(t *testing.T) {
		offers := armorerOffers(t, nil)
		set, _ := registry.FindTradeSet("armorer/level_1")
		if len(offers) != set.Amount {
			t.Fatalf("%d offers, want %d", len(offers), set.Amount)
		}
		for _, o := range offers {
			if o.result == stick {
				t.Fatalf("vanilla armorer offers a stick: %v", offers)
			}
		}
	})
}
