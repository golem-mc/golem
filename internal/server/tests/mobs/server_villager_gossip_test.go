package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

const gossipVillager = `minecraft:villager 1.5 64 0.5 {NoAI:1b,VillagerData:{profession:"minecraft:librarian",level:1,type:"minecraft:plains"},` +
	`Offers:{Recipes:[{buy:{id:"minecraft:emerald",count:10},sell:{id:"minecraft:paper",count:1},maxUses:16,priceMultiplier:0.2f}]}}`

func villagerType(t *testing.T) int32 {
	t.Helper()
	id, ok := registry.EntityTypeID("minecraft:villager")
	if !ok {
		t.Fatal("no villager entity type")
	}
	return id
}

func openedSpecialPrice(t *testing.T, c *servertest.Client, id int32) int32 {
	t.Helper()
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
	window := r.ReadVarInt()
	r.ReadVarInt() // offers
	r.ReadVarInt() // cost item
	r.ReadVarInt() // cost count
	r.ReadVarInt() // predicate
	r.ReadSlot()
	r.ReadBool() // costB
	r.ReadBool() // out of stock
	r.ReadI32()  // uses
	r.ReadI32()  // max uses
	r.ReadI32()  // xp
	special := r.ReadI32()
	c.Send(protocol.IDPlayCloseContainerIn, func(b *protocol.Buffer) { b.PutVarInt(window) })
	c.Settle()
	return special
}

func TestHeroOfTheVillageDiscountsAVillagersTrades(t *testing.T) {
	t.Parallel()
	const name = "Hero"
	srv, c, _ := servertest.JoinAs(t, servertest.MobTestConfig(), name, servertest.OpsListing(t, name))
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	c.ChatCommand("summon " + gossipVillager)
	id := c.AwaitSpawn(villagerType(t)).EntityID
	c.ChatCommand("effect give @s minecraft:hero_of_the_village 60 0")
	c.Settle()
	if got := openedSpecialPrice(t, c, id); got != -3 {
		t.Errorf("special price with the effect = %d, want -3", got)
	}
	c.ChatCommand("effect clear @s")
	c.Settle()
	if got := openedSpecialPrice(t, c, id); got != 0 {
		t.Errorf("special price without it = %d, want 0", got)
	}
}

func TestHurtingAVillagerRaisesItsPrices(t *testing.T) {
	t.Parallel()
	const name = "Brute"
	srv, c, _ := servertest.JoinAs(t, servertest.MobTestConfig(), name, servertest.OpsListing(t, name))
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	c.ChatCommand("summon " + gossipVillager)
	id := c.AwaitSpawn(villagerType(t)).EntityID
	c.Attack(id)
	c.AwaitEntityEvent(id, protocol.EntityStatusVillagerAngry)
	c.ExpectMobDamageEvent(id, "minecraft:player_attack", c.PlayerEntityID+1)
	if got := openedSpecialPrice(t, c, id); got != 5 {
		t.Errorf("special price after a hit = %d, want 5", got)
	}
}

func TestVillagersGossipAboutAMobAttacker(t *testing.T) {
	t.Parallel()
	const name = "Witness"
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, name, servertest.OpsListing(t, name))
	servertest.HoldTicks(t, srv)
	const witness = "@e[tag=witness,limit=1]"
	const husk = "@e[type=husk,limit=1]"
	srv.RunLine("difficulty easy")
	srv.RunLine(`summon villager 2.5 64 2.5 {Age:-24000,NoAI:1b,Tags:["witness"]}`)
	id := c.AwaitSpawn(villagerType(t)).EntityID
	srv.RunLine(`summon husk 6.5 64 2.5 {NoAI:1b}`)
	target := entityData(t, c, husk+" UUID")
	check := func(villager, kind string) {
		t.Helper()
		path := ` Gossips[{Target:` + target + `,Type:"` + kind + `"}].Value`
		if got := dataQuery(c, "data get entity "+villager+path); got != "25" {
			t.Errorf("%s: want %s 25 about %s, got %s", villager, kind, target, entityData(t, c, villager+" Gossips"))
		}
	}
	srv.RunLine("damage " + witness + " 3 minecraft:mob_attack by " + husk)
	servertest.RunTicks(t, srv, 1)
	c.SettleAndCollect(func(pid int32, data []byte) {
		if pid == protocol.IDPlayEntityEvent {
			r := protocol.NewReader(data)
			if r.ReadI32() == id && r.ReadU8() == protocol.EntityStatusVillagerAngry {
				t.Error("villager sent the angry status for a husk attack")
			}
		}
	})
	check(witness, "minor_negative")

	srv.RunLine(`summon villager 4.5 64 6.5 {Age:-24000,NoAI:1b,Tags:["hidden"]}`)
	srv.RunLine("fill 4 64 4 4 65 4 stone")
	srv.RunLine(`summon villager 4.5 64 2.5 {Tags:["victim"],attributes:[{id:"minecraft:movement_speed",base:0.0d}]}`)
	srv.RunLine(`summon villager 4.5 64 13.5 {NoAI:1b,Tags:["adult"]}`)
	servertest.RunTicks(t, srv, 21)
	srv.RunLine("fill 3 64 2 3 65 2 stone")
	srv.RunLine("fill 4 64 4 4 65 4 air")
	srv.RunLine(`summon villager 4.5 64 3.5 {NoAI:1b,Tags:["unaware"]}`)
	kill := func(tag string) {
		t.Helper()
		got := srv.RunLine("damage @e[tag=" + tag + ",limit=1] 100 minecraft:mob_attack by " + husk)
		if len(got) != 1 || got[0].Translate != "commands.damage.success" {
			t.Fatalf("damage to %s returned %v", tag, got)
		}
	}
	kill("victim")
	check(witness, "major_negative")
	check("@e[tag=adult,limit=1]", "major_negative")
	if got := entityData(t, c, "@e[tag=hidden,limit=1] Gossips"); got != "[]" {
		t.Errorf("child hidden during sensing has gossip %s", got)
	}
	if got := entityData(t, c, "@e[tag=unaware,limit=1] Gossips"); got != "[]" {
		t.Errorf("villager summoned after the sensor ran has gossip %s", got)
	}
	srv.RunLine("fill 3 64 2 3 65 2 air")
	servertest.RunTicks(t, srv, 20)
	kill("unaware")
	servertest.RunTicks(t, srv, 1)
	check(witness, "major_negative")
}
