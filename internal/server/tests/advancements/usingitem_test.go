package advancements

import (
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestUsingAnyItemObtainsUsingItem(t *testing.T) {
	for _, item := range []string{"spyglass", "bow", "shield", "bread", "crossbow"} {
		t.Run(item, func(t *testing.T) {
			cfg, data := packConfig(t)
			dir := filepath.Join(data, "pk", "advancement")
			writePackFile(t, filepath.Join(dir, "any.json"), `{"criteria":{"u":{"trigger":"minecraft:using_item"}}}`)
			writePackFile(t, filepath.Join(dir, "bow.json"), `{"criteria":{"u":{"trigger":"minecraft:using_item",`+
				`"conditions":{"item":{"items":"minecraft:bow"}}}}}`)
			srv, c := servertest.Join(t, cfg, "User")
			servertest.HoldTicks(t, srv)
			srv.SetFood("User", 10)
			srv.GiveSlot("User", 37, servertest.ItemStack(t, "minecraft:arrow", 5))
			srv.GiveSlot("User", player.HotbarSlot, servertest.ItemStack(t, "minecraft:"+item, 1))
			servertest.RunTicks(t, srv, 1)
			c.UseItemRightClicks(protocol.HandMain)
			c.Settle()
			servertest.UntilTicks(t, srv, 20, "using the item obtains using_item", func() bool {
				return srv.AdvancementObtained("User", "pk:any", "u")
			})
			if got := srv.AdvancementObtained("User", "pk:bow", "u"); got != (item == "bow") {
				t.Errorf("using a %s: the bow-only advancement obtained = %t", item, got)
			}
		})
	}
}
