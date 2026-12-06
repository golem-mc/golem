package advancements

import (
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestPackEntityUseInteractions(t *testing.T) {
	cfg, data := packConfig(t)
	const adv = "pk:entity_use"
	writePackFile(t, filepath.Join(data, "pk", "advancement", "entity_use.json"), `{"criteria":{
		"i":{"trigger":"minecraft:player_interacted_with_entity"}
	}}`)
	srv, c := joinOp(t, cfg, "Packer")
	servertest.HoldTicks(t, srv)
	pos := srv.PlayerPosition("Packer")
	x, y, z := pos.X+1.5, pos.Y, pos.Z

	for _, tc := range []struct {
		name  string
		item  string
		spawn func() int32
		want  bool
	}{
		{"milk a cow", "bucket", func() int32 { return srv.SpawnMob("minecraft:cow", x, y, z) }, true},
		{"bucket a cod", "water_bucket", func() int32 { return srv.SpawnMob("minecraft:cod", x, y, z) }, true},
		{"enter a boat", "", func() int32 { return srv.SpawnBoat(x, y, z, "minecraft:oak_boat") }, true},
		{"enter a minecart", "", func() int32 { return srv.SpawnMinecart(x, y, z) }, true},
		{"equip an armor stand", "iron_helmet", func() int32 { return srv.SpawnArmorStand(x, y, z) }, true},
		{"dye a sheep", "red_dye", func() int32 { return srv.SpawnMob("minecraft:sheep", x, y, z) }, true},
		{"empty hand on a cow", "", func() int32 { return srv.SpawnMob("minecraft:cow", x, y, z) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.ChatCommand("advancement revoke @s only " + adv)
			c.Settle()
			held := protocol.ItemStack{}
			if tc.item != "" {
				held = servertest.ItemStack(t, "minecraft:"+tc.item, 1)
			}
			srv.GiveSlot("Packer", player.HotbarSlot, held)
			id := tc.spawn()
			srv.SetMobNoAI(id)
			c.InteractAt(id, protocol.HandMain, 0, 0.5, 0)
			c.Settle()
			if got := srv.AdvancementObtained("Packer", adv, "i"); got != tc.want {
				t.Errorf("obtained = %t, want %t", got, tc.want)
			}
			c.ChatCommand("kill @e[type=!player,distance=..10]")
			c.Settle()
		})
	}
}
