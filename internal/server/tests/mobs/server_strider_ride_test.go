package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

func striderBoostTime(c *servertest.Client, id int32, boost *int32) func(int32, []byte) {
	return func(packet int32, data []byte) {
		if packet != protocol.IDPlayEntityMetadata {
			return
		}
		if m, ok := servertest.MetadataFor(c.T, data, id); ok {
			if e := servertest.MetaOf(m, protocol.MetadataIndexStriderBoost); e != nil {
				*boost = e.VarintVal
			}
		}
	}
}

func TestStriderJockeysRespectMonsterSpawningRules(t *testing.T) {
	t.Parallel()
	for _, rule := range []string{world.RuleSpawnMobs.String(), world.RuleSpawnMonsters.String()} {
		for _, reason := range []string{"summon", "natural"} {
			t.Run(rule+"/"+reason, func(t *testing.T) {
				srv, _ := striderWorld(t)
				srv.SetGameRule(rule, false)
				fallbackParent := srv.SpawnMobSeeded("minecraft:strider", 20.5, 64, 20.5, 164, reason == "natural")
				piglins, babies, fallback := 0, 0, false
				for _, m := range srv.Mobs() {
					if m.Kind == "minecraft:zombified_piglin" {
						piglins++
					}
					if m.Kind == "minecraft:strider" && m.Vehicle != 0 {
						if !m.Baby {
							t.Errorf("grown strider %d rides %d", m.ID, m.Vehicle)
						}
						babies++
						fallback = fallback || m.Vehicle == fallbackParent
					}
				}
				if piglins != 0 || babies == 0 {
					t.Errorf("%d piglin and %d baby jockeys with %s off, want no piglins and some babies", piglins, babies, rule)
				}
				if !fallback {
					t.Error("the blocked piglin roll did not fall through to a baby strider")
				}
			})
		}
	}
}

func TestAStriderWalksToNearbyLava(t *testing.T) {
	t.Parallel()
	srv, _ := striderWorld(t)
	layLava(t, srv, 11, 10, 14, 14)
	id := srv.SpawnMob("minecraft:strider", 5.5, 64, 12.5)
	for range 250 {
		srv.TickMobs(1)
	}
	x, _, _, ok := srv.MobPos(id)
	if !ok {
		t.Fatal("the strider is gone")
	}
	if x < 11 {
		t.Errorf("strider at x=%v after 250 ticks, want it at the lava's edge from x=11", x)
	}
}

func TestARiderStepsOffAStriderOntoDryGroundNotIntoLava(t *testing.T) {
	t.Parallel()
	srv, c := striderWorld(t)
	layLava(t, srv, 4, 4, 6, 6)
	for z := int32(4); z <= 6; z++ {
		srv.SetBlock(6, 63, z, servertest.BlockState(t, "minecraft:stone"))
	}
	c.ChatCommand("summon minecraft:strider 5.5 64 5.5 " + striderSaddleTag)
	spawn := c.ExpectMobSpawn(striderTypeID(t))
	srv.TickMobs(10)
	c.UseOn(spawn.EntityID)
	c.Settle()
	c.SendSneak(true)
	c.Settle()
	pos := srv.PlayerPosition("Rider")
	if pos.Y < 63.95 || pos.Y > 64.05 || pos.X < 6 || pos.X >= 7 {
		t.Errorf("rider stands at (%v, %v, %v), want on the stone at y=64 over x=6", pos.X, pos.Y, pos.Z)
	}
}
