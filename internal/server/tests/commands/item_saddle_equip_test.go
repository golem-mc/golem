package commands

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

// vanilla: LivingEntity.setItemSlot, LivingEntity.onEquipItem
func TestItemReplaceSaddleSlotPostsEquip(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"pig", "mannequin"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			cfg := config.Default()
			cfg.OnlineMode = false
			cfg.ViewDistance = config.MinDistance
			cfg.SimulationDistance = config.MinDistance
			srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
			servertest.HoldTicks(t, srv)

			c.ChatCommand("summon " + kind + ` 5.5 64 5.5 {Tags:["s"],NoAI:1b,NoGravity:1b,Silent:1b}`)
			c.ExpectSystemChatPastMobs()
			c.ChatCommand("setblock 5 64 9 minecraft:sculk_sensor")
			c.ExpectSystemChatPastMobs()
			servertest.RunTicks(t, srv, 40)
			if tag, _ := srv.BlockEntityTagAt(5, 64, 9); tag != nil {
				if got, _ := nbt.IntField(tag, "last_vibration_frequency"); got != 0 {
					t.Fatalf("sensor already heard frequency %d", got)
				}
			}
			c.ChatCommand("item replace entity @e[tag=s,limit=1] saddle with minecraft:saddle")
			c.ExpectSystemChatPastMobs()
			servertest.RunTicks(t, srv, 40)
			tag, _ := srv.BlockEntityTagAt(5, 64, 9)
			if got, _ := nbt.IntField(tag, "last_vibration_frequency"); got != 5 {
				t.Errorf("saddle fill gave frequency %d, want 5 (equip)", got)
			}
			c.ChatCommand("execute if data entity @e[tag=s,limit=1] equipment.saddle")
			if got := c.ExpectSystemChatPastMobs(); !bytes.Equal(got, conditionalPassCountForTest(1)) {
				t.Errorf("equipment.saddle not saved: %x", got)
			}
			// A merge reloads the slot through the entity tag.
			c.ChatCommand("item replace entity @e[tag=s,limit=1] saddle with minecraft:air")
			c.ExpectSystemChatPastMobs()
			c.ChatCommand(`data merge entity @e[tag=s,limit=1] {equipment:{saddle:{id:"minecraft:saddle",count:1}}}`)
			c.ExpectSystemChatPastMobs()
			c.ChatCommand("execute if data entity @e[tag=s,limit=1] equipment.saddle")
			if got := c.ExpectSystemChatPastMobs(); !bytes.Equal(got, conditionalPassCountForTest(1)) {
				t.Errorf("equipment.saddle not reloaded by /data merge: %x", got)
			}
		})
	}
}
