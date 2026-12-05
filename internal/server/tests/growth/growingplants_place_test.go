package growth

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

type plantPlacement struct {
	item, head, body, base string
	dy                     int32 // growth direction
	face                   int32 // face of the head the item is used on
}

var plantPlacements = []plantPlacement{
	{"minecraft:kelp", "minecraft:kelp", "minecraft:kelp_plant", "minecraft:sand", 1, protocol.FaceTop},
	{"minecraft:twisting_vines", "minecraft:twisting_vines", "minecraft:twisting_vines_plant", "minecraft:stone", 1, protocol.FaceTop},
	{"minecraft:weeping_vines", "minecraft:weeping_vines", "minecraft:weeping_vines_plant", "minecraft:stone", -1, protocol.FaceBottom},
	{"minecraft:glow_berries", "minecraft:cave_vines", "minecraft:cave_vines_plant", "minecraft:stone", -1, protocol.FaceBottom},
}

func TestPlacingAGrowingPlant(t *testing.T) {
	t.Parallel()
	for _, tc := range plantPlacements {
		t.Run(tc.item, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Gardener", servertest.OpsListing(t, "Gardener"))
			srv.StopTick()
			item, _ := registry.ItemID(tc.item)
			srv.GiveSlot("Gardener", player.HotbarSlot, protocol.ItemStack{ItemID: item, Count: 64})

			const y = 66
			build := func(x, headDY int32) {
				if tc.item == "minecraft:kelp" {
					for dy := int32(0); dy <= 3; dy++ {
						servertest.SetFarmBlock(t, c, srv, x, y+dy*tc.dy, 0, "minecraft:water", nil)
					}
				}
				servertest.SetFarmBlock(t, c, srv, x, y-tc.dy, 0, tc.base, nil)
				servertest.SetFarmBlock(t, c, srv, x, y+headDY, 0, tc.head, map[string]string{"age": "3"})
			}
			place := func(x, y, face int32) {
				c.PlaceBlock(x, y, 0, face)
				c.SettleKeeping()
				srv.FlushBlockAcks()
				c.ExpectBlockAck()
			}

			t.Run("on the head", func(t *testing.T) {
				const trials = 8
				ages := map[string]bool{}
				for i := range int32(trials) {
					x := i - 5
					build(x, 0)
					place(x, y, tc.face)

					name, props := servertest.StateProps(srv.BlockAt(x, y, 0))
					if name != tc.body {
						t.Fatalf("trial %d: the old head stands as %s %v, want %s", i, name, props, tc.body)
					}
					name, props = servertest.StateProps(srv.BlockAt(x, y+tc.dy, 0))
					if name != tc.head {
						t.Fatalf("the new tip stands as %s %v, want %s", name, props, tc.head)
					}
					age, err := strconv.Atoi(props["age"])
					if err != nil || age < 0 || age > 24 {
						t.Fatalf("the new tip has age %q, want 0 to 24", props["age"])
					}
					ages[props["age"]] = true
				}
				if len(ages) < 2 {
					t.Errorf("%d placements all gave age %v, want a random age", trials, ages)
				}
			})

			t.Run("below the head", func(t *testing.T) {
				build(3, tc.dy)
				baseFace := int32(protocol.FaceTop)
				if tc.dy < 0 {
					baseFace = protocol.FaceBottom
				}
				place(3, y-tc.dy, baseFace)

				if name, props := servertest.StateProps(srv.BlockAt(3, y, 0)); name != tc.body {
					t.Errorf("the plant laid below the head stands as %s %v, want %s", name, props, tc.body)
				}
				if name, props := servertest.StateProps(srv.BlockAt(3, y+tc.dy, 0)); name != tc.head || props["age"] != "3" {
					t.Errorf("the head stands as %s %v, want %s at age 3", name, props, tc.head)
				}
			})
		})
	}
}
