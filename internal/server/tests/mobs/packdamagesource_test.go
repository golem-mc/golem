package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestAPackLootTableReadsTheDamageSourceOfAKill(t *testing.T) {
	const name = "Slayer"
	type blow struct {
		what string
		hit  func(srv *server.Server, c *servertest.Client, id int32)
		want []string
	}
	for _, tc := range []struct {
		name  string
		pools [][2]string
		blows []blow
	}{
		{"predicate fields", [][2]string{
			{`"tags":[{"id":"minecraft:is_fire","expected":true},{"id":"minecraft:is_explosion","expected":false}]`, "diamond"},
			{`"is_direct":true`, "emerald"},
			{`"direct_entity":{"minecraft:entity_type":"minecraft:arrow"}`, "gold_ingot"},
			{`"source_entity":{"minecraft:flags":{"is_sneaking":false}}`, "stick"},
		}, []blow{
			{"an arrow kill", func(srv *server.Server, _ *servertest.Client, _ int32) {
				srv.ShootPlayerArrow(name, 0.5, 65, 5.5, 2, 0, 0)
			}, []string{"gold_ingot", "stick"}},
			{"a fire kill", func(srv *server.Server, _ *servertest.Client, id int32) {
				srv.HurtMobByWorld(id, 5, "minecraft:in_fire")
			}, []string{"diamond", "emerald"}},
			{"a melee kill", func(srv *server.Server, c *servertest.Client, id int32) {
				servertest.AwaitFullSwing(t, srv, name)
				c.Attack(id)
				c.Settle()
			}, []string{"emerald", "stick"}},
		}},
		{"projectile entities", [][2]string{
			{`"direct_entity":{"minecraft:entity_type":"minecraft:arrow"}`, "gold_ingot"},
			{`"direct_entity":{"minecraft:entity_type":"minecraft:trident"}`, "iron_ingot"},
			{`"direct_entity":{"minecraft:entity_type":"minecraft:fireball"}`, "coal"},
			{`"is_direct":false`, "stick"},
		}, []blow{
			{"a trident kill", func(srv *server.Server, _ *servertest.Client, id int32) {
				srv.HurtMobByPlayerProjectile(id, name, 5, "minecraft:trident")
			}, []string{"iron_ingot", "stick"}},
			{"a ghast fireball kill", func(srv *server.Server, c *servertest.Client, id int32) {
				srv.RunLine(`summon minecraft:ghast 4.5 70 9.5 {NoAI:1b}`)
				ghast := c.ExpectMobSpawn(protocol.EntityTypeGhast).EntityID
				srv.HurtMobByMob(id, ghast, 5, "minecraft:fireball")
			}, []string{"coal", "stick"}},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(func() { registry.ApplyPackLoot(nil, nil, nil) })
			cfg := servertest.MobTestConfig()
			cfg.LevelName = t.TempDir()
			pools := ""
			for i, p := range tc.pools {
				if i > 0 {
					pools += ","
				}
				pools += `{"rolls":1,"condition":{"type":"minecraft:damage_source_properties","predicate":{` +
					p[0] + `}},"entries":[{"type":"minecraft:item","name":"minecraft:` + p[1] + `"}]}`
			}
			servertest.WritePackFile(t, cfg, "ds", "minecraft/loot_table/entities/zombie.json", `{"pools":[`+pools+`]}`)
			srv, c := servertest.Join(t, cfg, name, servertest.OpsListing(t, name))
			servertest.HoldTicks(t, srv)
			c.MoveToGround(2.5, 64, 5.5, true)
			c.Settle()

			for _, b := range tc.blows {
				srv.RunLine("kill @e[type=minecraft:item]")
				c.Settle()
				srv.RunLine(`summon minecraft:zombie 4.5 64 5.5 {NoAI:1b,Health:0.5f}`)
				id := c.ExpectMobSpawn(protocol.EntityTypeZombie).EntityID
				b.hit(srv, c, id)
				servertest.RunTicks(t, srv, 5)
				c.Settle()
				got := map[string]int32{}
				for _, it := range srv.ItemsInDimension("minecraft:overworld") {
					got[it.Item] += it.Count
				}
				if len(got) != len(b.want) {
					t.Errorf("%s dropped %v, want %v", b.what, got, b.want)
					continue
				}
				for _, item := range b.want {
					if got["minecraft:"+item] != 1 {
						t.Errorf("%s dropped %v, want %v", b.what, got, b.want)
					}
				}
			}
		})
	}
}
