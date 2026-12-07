package items

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func useBlockEffects(t *testing.T, c *servertest.Client, x, y, z, face int32) (map[string]int, int) {
	t.Helper()
	c.PlaceBlockAt(x, y, z, face, 0.5)
	sounds := map[string]int{}
	particles := 0
	c.SettleAndCollect(func(id int32, data []byte) {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlaySoundEffect:
			if sid := r.ReadVarInt(); sid > 0 {
				if name, ok := servertest.SoundEventName(sid - 1); ok {
					r.ReadVarInt() // the sound category
					sounds[name]++
				}
			}
		case protocol.IDPlayLevelParticles:
			particles++
		}
	})
	return sounds, particles
}

func TestAWaterBottleTurnsDirtIntoMud(t *testing.T) {
	t.Cleanup(func() { advancement.ApplyPackHiding(nil, nil) })
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()
	servertest.WritePackFile(t, cfg, "mud", "mud/advancement/use.json", `{"criteria":{
		"any":{"trigger":"minecraft:any_block_use"},
		"before":{"trigger":"minecraft:item_used_on_block","conditions":{"location":{"type":"minecraft:match_tool","predicate":{"items":"minecraft:potion","count":1}}}},
		"empty":{"trigger":"minecraft:any_block_use","conditions":{"location":{"type":"minecraft:match_tool","predicate":{"items":"minecraft:air","count":0}}}},
		"bottle":{"trigger":"minecraft:any_block_use","conditions":{"location":{"type":"minecraft:match_tool","predicate":{"items":"minecraft:glass_bottle"}}}}
	}}`)
	srv, c, _ := servertest.JoinAs(t, cfg, "Mudder")
	c.Settle()

	srv.SetBlock(3, 63, 0, registry.BlockStates["minecraft:dirt"])
	srv.GiveSlot("Mudder", player.HotbarSlot, servertest.WaterBottle(t))
	sounds, particles := useBlockEffects(t, c, 3, 63, 0, protocol.FaceTop)

	if got, want := srv.BlockAt(3, 63, 0), registry.BlockStates["minecraft:mud"]; got != want {
		t.Fatalf("the dirt after the water bottle = %d, want %d (mud)", got, want)
	}
	if got := srv.InventorySlot("Mudder", player.HotbarSlot); got.ItemID != servertest.MustItemID(t, "minecraft:glass_bottle") || got.Count != 1 {
		t.Errorf("the hand after the bottle = %+v, want one glass bottle", got)
	}
	for _, criterion := range []string{"any", "before", "empty", "bottle"} {
		if got := srv.AdvancementObtained("Mudder", "mud:use", criterion); got != (criterion != "bottle") {
			t.Errorf("%s criterion obtained = %t", criterion, got)
		}
	}
	if sounds["minecraft:entity.generic.splash"] != 1 {
		t.Errorf("the sounds heard = %v, want one entity.generic.splash", sounds)
	}
	if sounds["minecraft:item.bottle.empty"] != 1 {
		t.Errorf("the sounds heard = %v, want one item.bottle.empty", sounds)
	}
	if particles != 5 {
		t.Errorf("the splash particles = %d packets, want 5", particles)
	}
}
