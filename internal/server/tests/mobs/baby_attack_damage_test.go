package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: Hoglin.ageBoundaryReached, Zoglin.setBaby, Goat.ageBoundaryReached
func TestAgeSetsMobAttackDamageBase(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, effectModifierConfig(), "Keeper", servertest.OpsListing(t, "Keeper"))
	servertest.HoldTicks(t, srv)

	const attack = "minecraft:attack_damage"
	checkBase := func(tag, want string) {
		t.Helper()
		if got := attributeReply(c, "attribute @e[tag="+tag+",limit=1] "+attack+" base get", "commands.attribute.base_value.get.success"); got != want {
			t.Errorf("%s attack damage base = %q, want %s", tag, got, want)
		}
	}
	for _, tc := range []struct {
		kind, babyTag, babyNBT, babyBase, adultBase string
	}{
		{"hoglin", "piglet", "Age:-24000", "0.5", "6.0"},
		{"zoglin", "zoglet", "IsBaby:1b", "0.5", "6.0"},
		{"goat", "kid", "Age:-24000", "1.0", "2.0"},
	} {
		c.ChatCommand("summon " + tc.kind + " 5 64 5 {NoAI:1b,Tags:[" + tc.babyTag + "]," + tc.babyNBT + "}")
		checkBase(tc.babyTag, tc.babyBase)
		c.ChatCommand("summon " + tc.kind + " 5 64 5 {NoAI:1b,Tags:[adult_" + tc.kind + "]}")
		checkBase("adult_"+tc.kind, tc.adultBase)
	}

	// LivingEntity reads the saved base and modifiers before AgeableMob sets Age.
	c.ChatCommand(`summon hoglin 7 64 5 {Age:-2,NoAI:1b,Tags:[growing],attributes:[{id:"minecraft:attack_damage",base:10d,modifiers:[{id:"test:bonus",amount:2d,operation:"add_value"}]}]}`)
	checkBase("growing", "0.5")
	const growing = "@e[tag=growing,limit=1]"
	if got := attributeGet(c, growing, attack); got != "2.5" {
		t.Errorf("growing hoglin attack damage = %q, want 2.5", got)
	}
	if got := dataQuery(c, `data get entity `+growing+` attributes[{id:"minecraft:attack_damage"}].base`); got != "0.5d" {
		t.Errorf("saved attack damage base = %q, want 0.5d", got)
	}
	c.ChatCommand(`summon hoglin 15 64 15 {Age:-24000,TimeInOverworld:297,Tags:[converting]}`)
	c.Settle()
	servertest.RunTicks(t, srv, 5)
	checkBase("growing", "6.0")
	if got := attributeGet(c, growing, attack); got != "8.0" {
		t.Errorf("grown hoglin attack damage = %q, want 8.0", got)
	}
	if got := attributeGet(c, "@e[type=zoglin,tag=converting,limit=1]", attack); got != "0.5" {
		t.Errorf("converted baby zoglin attack damage = %q, want 0.5", got)
	}
}

// vanilla: HoglinBase.hurtAndThrowTarget
func TestBabyHoglinDealsItsEditedAttackDamage(t *testing.T) {
	t.Parallel()
	c, _, srv := hoglinWorld2(t)
	c.ChatCommand(`summon hoglin 5.5 64 0.5 {Age:-24000,Tags:[attacker]}`)
	c.ChatCommand("attribute @e[tag=attacker,limit=1] minecraft:attack_damage base set 10")
	c.Settle()

	servertest.UntilTicks(t, srv, 200, "the baby hoglin's blow", func() bool {
		return srv.PlayerHealth("Slayer") < 20
	})
	if lost := 20 - srv.PlayerHealth("Slayer"); lost != 10 {
		t.Errorf("the blow cost %v health, want 10", lost)
	}
}
