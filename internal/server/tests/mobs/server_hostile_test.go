package mobs

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestABurningZombieBurnsInTheSun(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig()
	cfg.GameMode = "creative"

	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Sunwatcher"), func(s *server.Server) { s.SetTimeSync(0) })
	srv.SetPaused(true)
	c := connect().Join("Sunwatcher")
	c.ChatCommand("time set noon")
	c.Settle()

	zombieID := srv.SpawnMob("minecraft:zombie", 4.5, 64, 4.5)
	onFire := false
	burned := false
	c.ReadTicksSkipping(srv, servertest.HostileTicks, servertest.HostileSkip, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayEntityMetadata:
			m := servertest.ReadZombieMetadata(c, data)
			if m.EntityID != zombieID {
				return false // another body's state, read past
			}
			if m.HasFire && m.OnFire {
				onFire = true
			}
			if onFire && m.HasHealth && m.Health < 20 {
				burned = true
				return true
			}
		}
		return false
	})
	if !onFire {
		t.Error("a zombie in the noonday sun never caught fire")
	}
	if !burned {
		t.Error("the standing fire never hurt the zombie")
	}
}

func TestAZombieReplansAroundABlockPlacedOnItsPath(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig()

	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Builder"))
	srv.SetDayTime(18000)
	c := connect().Join("Builder")
	c.MoveToGround(12.5, 64, 0.5, true)
	c.Settle()

	zombieID := srv.SpawnMobSeeded("minecraft:zombie", -5.5, 64, 0.5, 1)
	srv.SetMobBaby(zombieID, false)
	c.ExpectMobSpawn(protocol.EntityTypeZombie)
	servertest.HoldTicks(t, srv)
	servertest.WaitForTicks(t, srv, 200, func() bool {
		x, _, _, ok := srv.MobPos(zombieID)
		return ok && x > -2
	})
	c.ChatCommand("fill 4 64 -6 4 65 4 minecraft:stone")
	c.ChatCommand("fill 4 64 6 4 65 6 minecraft:stone")
	c.Settle()
	servertest.WaitForTicks(t, srv, 140, func() bool {
		x, _, _, ok := srv.MobPos(zombieID)
		return ok && x > 5
	})
}

func TestAPeacefulWorldHasNoZombies(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig()

	srv, c := servertest.Join(t, cfg, "Pacifist")

	zombieID := srv.SpawnMob("minecraft:zombie", 4.5, 64, 4.5)
	c.ExpectMobSpawn(protocol.EntityTypeZombie)

	srv.SetDifficulty(0) // peaceful

	removed := false
	c.ReadTicksSkipping(srv, servertest.HostileTicks, servertest.HostileSkip, func(id int32, data []byte) bool {
		if id == protocol.IDPlayRemoveEntities {
			r := protocol.NewReader(data)
			if got := r.ReadVarInt(); got != 1 {
				c.T.Errorf("removed entities = %d, want 1", got)
			}
			if got := r.ReadVarInt(); got != zombieID {
				c.T.Errorf("removed entity = %d, want the zombie's %d", got, zombieID)
			}
			removed = true
			return true
		}
		return false
	})
	if !removed {
		t.Error("the peaceful world never took its zombie away")
	}
	if n := srv.MobCount(); n != 0 {
		t.Errorf("the peaceful world keeps %d mobs, want the zombie gone from the herd too", n)
	}
}

func TestAKillingAZombieDropsRottenFleshAndPlaysItsDeath(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig()
	cfg.GameMode = "creative"

	srv, connect := servertest.Start(t, cfg)
	srv.SetDayTime(18000) // midnight, whose dark is no daylight burn
	c := connect().Join("Gravedigger")

	sword, ok := registry.ItemID("minecraft:diamond_sword")
	if !ok {
		t.Fatal("the item registry has no diamond sword")
	}
	srv.GiveSlot("Gravedigger", player.HotbarSlot, protocol.ItemStack{ItemID: sword, Count: 1})
	servertest.AwaitFullSwing(t, srv, "Gravedigger")

	srv.LootSequenceSeed("minecraft:entities/zombie", 1)
	zombieID := srv.SpawnMob("minecraft:zombie", 2.5, 64, 1.5)
	c.ExpectMobSpawn(protocol.EntityTypeZombie)

	srv.StopTick()
	for range 3 {
		servertest.RecoverByHand(t, srv, "Gravedigger")
		x, _, z, ok := srv.MobPos(zombieID)
		if !ok {
			t.Fatalf("the zombie is gone before its blows")
		}
		c.MoveToGround(x, 64, z-1.5, true)
		c.Attack(zombieID)
		servertest.SwingLanded(t, srv, "Gravedigger")
	}
	srv.StartTick()

	dead := false
	deathSound := false
	var drops []protocol.ItemStack
	c.ReadTicksSkipping(srv, servertest.HostileTicks, servertest.HostileSkip, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayEntityEvent:
			r := protocol.NewReader(data)
			r.ReadI32()
			if r.ReadU8() == protocol.EntityStatusDeath {
				dead = true
			}
		case protocol.IDPlaySoundEffect:
			r := protocol.NewReader(data)
			sound := r.ReadVarInt()
			var name string
			if sound == 0 {
				name = r.ReadString(32767) // an inline definition
			} else {
				name, _ = servertest.SoundEventName(sound - 1)
			}
			if name == "minecraft:entity.zombie.death" {
				deathSound = true
				if got := r.ReadVarInt(); got != protocol.SoundCategoryHostile {
					c.T.Errorf("the death sound played in category %d, want the hostile bracket", got)
				}
			}
		case protocol.IDPlaySpawnEntity:
			if d := servertest.ParseItemSpawn(data); d.EntityID != 0 {
				c.ReadDropStack(&d)
				drops = append(drops, d.Stack)
			}
		}
		return dead && deathSound && len(drops) > 0
	})
	if !dead {
		t.Error("the zombie never died")
	}
	if !deathSound {
		t.Error("the death never played the zombie's death sound")
	}
	if len(drops) == 0 {
		t.Fatal("the dead zombie laid nothing down")
	}
	flesh, _ := registry.ItemID("minecraft:rotten_flesh")
	rare := map[string]bool{"minecraft:iron_ingot": true, "minecraft:carrot": true, "minecraft:potato": true}
	fleshDropped := false
	for _, stack := range drops {
		name, _ := registry.ItemName(stack.ItemID)
		if stack.ItemID != flesh {
			if !rare[name] || stack.Count != 1 {
				t.Errorf("the dead zombie dropped %d %s, want rotten flesh or one of the rare drops", stack.Count, name)
			}
			continue
		}
		fleshDropped = true
		if stack.Count < 1 || stack.Count > 2 {
			t.Errorf("the dead zombie dropped %d rotten flesh, want the table's range of one to two", stack.Count)
		}
	}
	if !fleshDropped {
		t.Error("the dead zombie dropped no rotten flesh")
	}

	c.ExpectHostilePacket(srv, protocol.IDPlayRemoveEntities, func(c *servertest.Client, data []byte) {
		r := protocol.NewReader(data)
		count := r.ReadVarInt()
		ids := make([]int32, 0, count)
		for range count {
			ids = append(ids, r.ReadVarInt())
		}
		if !slices.Contains(ids, zombieID) {
			c.Pushback = append(c.Pushback, servertest.PushedPacket{Id: protocol.IDPlayRemoveEntities, Data: data})
			return
		}
	})
}

func TestAMobFarFromEveryPlayerDespawnsUnlessItStays(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		kind string
		tag  nbt.Compound
		gone bool
	}{
		{"zombie", "minecraft:zombie", nbt.Compound{}, true},
		{"wild tadpole", "minecraft:tadpole", nbt.Compound{}, true},
		{"bucketed tadpole", "minecraft:tadpole", nbt.Compound{"FromBucket": nbt.Byte(1)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.HostileTestConfig()
			srv, _ := servertest.Join(t, cfg, "Lighthouse")
			release := srv.HoldChunk(200, 0)
			defer release()

			srv.SpawnMobTagged(tt.kind, 200.5, 64, 0.5, tt.tag)
			if n := srv.MobCount(); n != 1 {
				t.Fatalf("the held chunk keeps %d mobs, want the planted mob", n)
			}
			if tt.gone {
				servertest.UntilTicks(t, srv, servertest.HostileTicks, "the mob to despawn", func() bool { return srv.MobCount() == 0 })
				return
			}
			srv.TickMobs(20)
			if n := srv.MobCount(); n != 1 {
				t.Fatalf("%d mobs left, want the bucketed tadpole to stay", n)
			}
		})
	}
}
