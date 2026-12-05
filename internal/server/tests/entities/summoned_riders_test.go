package entities

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestSummonedVehiclesSeatTheirPassengers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		summons   []string
		tags      []string
		wantY     map[string]string
		vehicles  []string
		seen      int64
		mountOn   string
		mountHold string
	}{
		{
			name: "item, tnt and end crystal",
			summons: []string{
				`summon item 3.5 64 3.5 {Item:{id:"minecraft:stone",count:1},NoGravity:1b,PickupDelay:32767,Age:-32768,Passengers:[{id:"minecraft:text_display",Tags:["it_text"]},{id:"minecraft:pig",NoAI:1b,NoGravity:1b,Tags:["it_pig"]}]}`,
				`summon tnt 6.5 64 3.5 {fuse:32000,NoGravity:1b,Passengers:[{id:"minecraft:text_display",Tags:["tnt_text"]},{id:"minecraft:pig",NoAI:1b,NoGravity:1b,Tags:["tnt_pig"]}]}`,
				`summon end_crystal 9.5 64 3.5 {ShowBottom:0b,Passengers:[{id:"minecraft:text_display",Tags:["ec_text"]},{id:"minecraft:pig",NoAI:1b,NoGravity:1b,Tags:["ec_pig"]}]}`,
			},
			wantY: map[string]string{
				"it_text": "64.25", "it_pig": "64.25",
				"tnt_text": "64.98", "tnt_pig": "64.98",
				"ec_text": "66", "ec_pig": "66",
			},
			vehicles: []string{"item", "tnt", "end_crystal"},
			seen:     6,
			mountOn:  "item",
		},
		{
			name: "armor stand, mannequin, boat and carts",
			summons: []string{
				`summon armor_stand 3.5 64 3.5 {NoGravity:1b,Passengers:[{id:"minecraft:pig",NoAI:1b,NoGravity:1b,Tags:["stand_pig"]}]}`,
				`summon mannequin 6.5 64 3.5 {NoGravity:1b,Passengers:[{id:"minecraft:pig",NoAI:1b,NoGravity:1b,Tags:["man_pig"]},{id:"minecraft:text_display",Tags:["man_text"]}]}`,
				`summon oak_boat 9.5 64 3.5 {NoGravity:1b,Passengers:[{id:"minecraft:text_display",Tags:["boat_text"]}]}`,
				`summon minecart 12.5 64 3.5 {Passengers:[{id:"minecraft:marker",Tags:["cart_marker"]}]}`,
				`summon chest_minecart 15.5 64 3.5 {Passengers:[{id:"minecraft:interaction",Tags:["chest_hit"]}]}`,
			},
			tags: []string{"stand_pig", "man_pig", "man_text", "boat_text", "cart_marker", "chest_hit"},
			wantY: map[string]string{
				"stand_pig": "65.97", "man_pig": "65.79", "man_text": "65.79",
				"boat_text": "64.1", "cart_marker": "64.1",
			},
			vehicles:  []string{"oak_boat", "armor_stand", "mannequin", "minecart", "chest_minecart"},
			seen:      6,
			mountOn:   "armor_stand",
			mountHold: "minecraft:pig",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Rider", servertest.OpsListing(t, "Rider"))
			servertest.HoldTicks(t, srv)
			c.Settle()

			for _, s := range tc.summons {
				c.ChatCommand(s)
			}
			c.Settle()
			servertest.RunTicks(t, srv, 3)
			c.Settle()

			for _, tag := range tc.tags {
				c.ChatCommand("execute if entity @e[tag=" + tag + "]")
				c.ExpectCommandFeedbackText("commands.execute.conditional.pass_count", protocol.Text{Number: new(int64(1))})
			}
			for tag, want := range tc.wantY {
				selector := "@e[tag=" + tag + ",limit=1]"
				if got := livingData(t, c, selector, "Pos[1]"); !strings.HasPrefix(got, want) {
					t.Errorf("%s y = %s, want %s", selector, got, want)
				}
			}
			for _, vehicle := range tc.vehicles {
				c.ChatCommand("execute as @e[type=" + vehicle + "] on passengers run summon marker ~ ~ ~ {Tags:[\"seen\"]}")
				c.Settle()
			}
			c.ChatCommand("execute if entity @e[type=marker,tag=seen]")
			c.ExpectCommandFeedbackText("commands.execute.conditional.pass_count", protocol.Text{Number: new(tc.seen)})

			c.ChatCommand(`summon villager 18.5 64 3.5 {NoAI:1b,NoGravity:1b,Tags:["vil"]}`)
			c.Settle()
			c.ChatCommand(`ride @e[tag=vil,limit=1] mount @e[type=` + tc.mountOn + `,limit=1]`)
			servertest.AwaitSystemChatSaying(t, c, "commands.ride.mount.success")
			if tc.mountHold != "" {
				if got := livingData(t, c, "@e[type="+tc.mountOn+",limit=1]", "Passengers"); !strings.Contains(got, tc.mountHold) {
					t.Errorf("%s Passengers = %s", tc.mountOn, got)
				}
			}
			c.ChatCommand(`ride @e[tag=vil,limit=1] dismount`)
			servertest.AwaitSystemChatSaying(t, c, "commands.ride.dismount.success")
		})
	}
}
