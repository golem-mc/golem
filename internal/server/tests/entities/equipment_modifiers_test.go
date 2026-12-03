package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// equipAttrValue reads `attribute <target> <id> get`.
func equipAttrValue(t *testing.T, c *servertest.Client, target, id string) string {
	t.Helper()
	reply := standCommandText(t, c, "attribute "+target+" "+id+" get", "commands.attribute.value.get.success")
	return reply.With[len(reply.With)-1].Plain()
}

// vanilla: LivingEntity.collectEquipmentChanges
func TestArmorStandAppliesEquipmentModifiers(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "StandArmor")
	c.ChatCommand(`summon armor_stand 2.5 64 2.5`)
	servertest.RunTicks(t, srv, 20)
	c.ChatCommand("item replace entity " + livingStand + " armor.head with diamond_helmet")
	if got := equipAttrValue(t, c, livingStand, "minecraft:armor"); got != "3.0" {
		t.Errorf("stand armor = %s, want 3", got)
	}
}

// vanilla: LivingEntity.collectEquipmentChanges
func TestSaddleSlotAppliesModifiers(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "PigSaddle")
	c.ChatCommand(`summon pig 2.5 64 2.5 {NoAI:1b}`)
	servertest.RunTicks(t, srv, 20)
	const pig = "@e[type=pig,limit=1]"
	base := equipAttrValue(t, c, pig, "minecraft:movement_speed")
	c.ChatCommand(`item replace entity ` + pig + ` saddle with saddle[attribute_modifiers=[{type:"movement_speed",amount:0.1,id:"a:b",operation:"add_value",slot:"saddle"}]]`)
	c.Settle()
	servertest.RunTicks(t, srv, 20)
	if got := equipAttrValue(t, c, pig, "minecraft:movement_speed"); got != "0.35" || base != "0.25" {
		t.Errorf("pig speed = %s (base %s), want 0.35 (0.25)", got, base)
	}
}

// vanilla: LivingEntity.collectEquipmentChanges, Mannequin has no canUseSlot override
func TestMannequinBodySlot(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "BodyMannequin")
	c.ChatCommand(`summon mannequin 1.5 64 1.5 {immovable:1b}`)
	awaitMannequin(t, c, srv)
	const m = "@e[type=mannequin,limit=1]"
	standCommandText(t, c, `data merge entity `+m+` {equipment:{body:{id:"leather_chestplate",components:{"minecraft:attribute_modifiers":[{type:"armor",amount:5,id:"a:b",operation:"add_value",slot:"body"}]}}}}`, "commands.data.entity.modified")
	if got := equipAttrValue(t, c, m, "minecraft:armor"); got != "5.0" {
		t.Errorf("mannequin armor = %s, want 5", got)
	}
	got := standCommandText(t, c, "data get entity "+m+" equipment.body.id", "commands.data.entity.query").With[1].Plain()
	if got != `"minecraft:leather_chestplate"` {
		t.Errorf("equipment.body.id = %s", got)
	}
}
