package entities

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestDispensedItemsCarryTheirCustomDataToTheEntity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		item, entity string
		named        bool
		target       string
		ticks        int
	}{
		{"armor_stand", "armor_stand", false, "air", 2},
		{"oak_boat", "oak_boat", false, "water", 2},
		{"minecart", "minecart", false, "rail", 2},
		{"cod_bucket", "cod", false, "water", 2},
		{"arrow", "arrow", true, "air", 2},
		{"lingering_potion", "area_effect_cloud", true, "air", 60},
	} {
		t.Run(tc.item, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.MobTestConfig(), "Dispenser", servertest.OpsListing(t, "Dispenser"))
			c.ChatCommand("setblock 4 64 1 minecraft:" + tc.target + "")
			c.ChatCommand(`setblock 4 64 0 minecraft:dispenser[facing=south]{Items:[{Slot:0b,id:"minecraft:` + tc.item +
				`",count:1,components:{"minecraft:custom_name":"Nm","minecraft:custom_data":{foo:1b},"minecraft:potion_contents":{potion:"minecraft:poison"}}}]}`)
			servertest.RunTicks(t, srv, 2)
			srv.Dispense(4, 64, 0, protocol.FaceSouth)
			servertest.RunTicks(t, srv, tc.ticks)
			got := awaitEntityDataCompound(t, srv, c, "@e[type=minecraft:"+tc.entity+",limit=1]")
			if !strings.Contains(got, "data: {foo: 1b}") {
				t.Errorf("%s: /data get entity = %s, want data: {foo: 1b}", tc.item, got)
			}
			if tc.named && !strings.Contains(got, `CustomName: "Nm"`) {
				t.Errorf("%s: /data get entity = %s, want CustomName: \"Nm\"", tc.item, got)
			}
		})
	}
}
