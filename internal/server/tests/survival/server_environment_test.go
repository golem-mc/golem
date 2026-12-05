package survival

import (
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func drainMobEffects(c *servertest.Client) int {
	c.T.Helper()
	count := 0
	c.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlayUpdateMobEffect {
			count++
		}
	})
	return count
}

func expectEnvSound(srv *server.Server, t *testing.T, c *servertest.Client, sound string) {
	t.Helper()
	want, ok := registry.SoundEventID(sound)
	if !ok {
		t.Fatalf("no sound event for %s", sound)
	}
	want++
	if c.ReadTicks(srv, 100, func(id int32, data []byte) bool {
		t.Helper()
		switch id {
		case protocol.IDPlaySoundEffect:
			r := protocol.NewReader(data)
			if got := r.ReadVarInt(); got != want {
				t.Fatalf("sound = %d, want %d (%s)", got, want, sound)
			}
			if got := r.ReadVarInt(); got != int32(protocol.SoundCategoryPlayer) {
				t.Errorf("sound category = %d, want %d (the players')", got, protocol.SoundCategoryPlayer)
			}
			r.ReadI32()
			r.ReadI32()
			r.ReadI32()
			if got := r.ReadF32(); got != 0.4 {
				t.Errorf("sound volume = %v, want 0.4", got)
			}
			return true
		}
		return false
	}) {
		return
	}
	t.Fatalf("no %s sound arrived", sound)
}

func TestFireBurnsAndOutlivesItsBlock(t *testing.T) {
	t.Parallel()
	cfg := servertest.EnvironmentConfig()

	srv, connect := servertest.Start(t, cfg)
	tick := servertest.StopTicking(t, srv)
	c := connect()
	entityID := c.JoinAs("Torch")

	inFire := registry.MustID("minecraft:damage_type", "minecraft:in_fire")
	fire := servertest.BlockState(t, "minecraft:fire")
	if !srv.SetBlock(0, 64, 30, fire) {
		t.Fatal("the fire's chunk was not loaded")
	}
	c.MoveToGround(0.5, 64, 30.5, true)
	c.Settle()

	tick(1)
	got := c.ExpectHealth()
	if want := float32(19.0); got.Health != want {
		t.Errorf("after one tick in fire: health=%v, want %v", got.Health, want)
	}
	c.ExpectDamageEvent(entityID, "minecraft:in_fire", 0)
	metadata := c.ExpectMetadata()
	if metadata.EntityID != entityID || metadata.Flags&protocol.EntityFlagOnFire == 0 {
		t.Errorf("metadata after a tick in fire = %+v, want the on-fire bit set", metadata)
	}
	tick(9)
	if n := servertest.DrainDamage(c); n != 0 {
		t.Errorf("%d damage events arrived inside the invulnerability window, want none", n)
	}
	tick(1)
	c.ExpectHealth()
	c.ExpectSurvival(protocol.IDPlayDamageEvent) // the fire's or the burn's own

	c.MoveToGround(0.5, 64, 31.5, true)
	c.Settle()
	tick(40)
	burnt := 0
	doused := false
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayDamageEvent:
			r := protocol.NewReader(data)
			r.ReadVarInt()
			if got := r.ReadVarInt(); got == inFire {
				t.Error("out of the fire, the damage type is still in_fire")
			}
			burnt++
		case protocol.IDPlayEntityMetadata:
			m := servertest.ReadBurningMetadata(t, data)
			if m.EntityID == entityID && m.Flags&protocol.EntityFlagOnFire == 0 {
				doused = true
			}
		}
	})
	if burnt < 1 {
		t.Error("forty ticks out of the fire left no on-fire damage, want the burn to carry on")
	}
	if doused {
		t.Error("forty ticks out of the fire put the flame out early")
	}

	water := servertest.BlockState(t, "minecraft:water")
	if !srv.SetBlock(0, 64, 32, water) || !srv.SetBlock(0, 65, 32, water) {
		t.Fatal("the water's chunk was not loaded")
	}
	c.MoveToGround(0.5, 64, 32.5, true)
	c.Settle()
	tick(1)
	dousedByWater := false
	c.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlayEntityMetadata {
			m := servertest.ReadBurningMetadata(t, data)
			if m.EntityID == entityID && m.Flags&protocol.EntityFlagOnFire == 0 {
				dousedByWater = true
			}
		}
	})
	if !dousedByWater {
		t.Error("a tick in the water did not put the flame out of the metadata")
	}
	tick(20)
	if n := servertest.DrainDamage(c); n != 0 {
		t.Errorf("%d damage events arrived after the douse, want the burn to be out", n)
	}
}

func TestDrowning(t *testing.T) {
	t.Parallel()
	cfg := servertest.EnvironmentConfig()

	srv, connect := servertest.Start(t, cfg)
	tick := servertest.StopTicking(t, srv)
	c := connect()
	entityID := c.JoinAs("Diver")
	srv.SetFood("Diver", 17)

	water := servertest.BlockState(t, "minecraft:water")
	if !srv.SetBlock(0, 64, 50, water) || !srv.SetBlock(0, 65, 50, water) {
		t.Fatal("the water's chunk was not loaded")
	}
	c.MoveToGround(0.5, 64, 50.5, true)
	c.Settle()

	tick(100)
	air := int32(-1)
	sawAir := false
	bitten := 0
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayEntityMetadata:
			m := servertest.ReadBurningMetadata(t, data)
			if m.EntityID == entityID && m.HasAir {
				air, sawAir = m.Air, true
			}
		case protocol.IDPlayDamageEvent:
			bitten++
		}
	})
	if !sawAir {
		t.Fatal("a hundred ticks under water sent no air metadata")
	}
	if want := int32(rules.MaxAirSupply - 100); air != want {
		t.Errorf("the air metadata said %d after a hundred ticks under water, want %d", air, want)
	}
	if bitten != 0 {
		t.Errorf("%d damage events arrived with breath to spare, want none", bitten)
	}

	tick(rules.MaxAirSupply + 19 - 100)
	if n := servertest.DrainDamage(c); n != 0 {
		t.Errorf("%d damage events arrived a tick before the floor, want the bite to wait for it", n)
	}
	tick(1)
	expectDrownEvent(t, c, entityID)
	got := c.ExpectHealth()
	if want := float32(18.0); got.Health != want {
		t.Errorf("at the drowning floor: health=%v, want %v", got.Health, want)
	}
	c.ExpectDamageEvent(entityID, "minecraft:drown", 0)

	tick(19)
	if n := servertest.DrainDamage(c); n != 0 {
		t.Errorf("%d damage events arrived before the next drowning was due", n)
	}
	tick(1)
	expectDrownEvent(t, c, entityID)
	got = c.ExpectHealth()
	if want := float32(16.0); got.Health != want {
		t.Errorf("at the second drowning: health=%v, want %v", got.Health, want)
	}
	c.ExpectDamageEvent(entityID, "minecraft:drown", 0)
}

func expectDrownEvent(t *testing.T, c *servertest.Client, entityID int32) {
	t.Helper()
	for id, got := range c.Packets(servertest.ExpectTimeout) {
		if id == protocol.IDPlayEntityMetadata && protocol.NewReader(got).ReadVarInt() == entityID {
			continue
		}
		c.Unread(servertest.PushedPacket{Id: id, Data: got})
		break
	}
	r := protocol.NewReader(c.ExpectSurvival(protocol.IDPlayEntityEvent))
	if got := r.ReadI32(); got != entityID {
		t.Errorf("entity event for %d, want %d", got, entityID)
	}
	if got := r.ReadU8(); got != protocol.EntityEventDrown {
		t.Errorf("entity event = %d, want %d (the drowning's own)", got, protocol.EntityEventDrown)
	}
}

func TestDrowningRecover(t *testing.T) {
	t.Parallel()
	cfg := servertest.EnvironmentConfig()

	srv, connect := servertest.Start(t, cfg)
	tick := servertest.StopTicking(t, srv)
	c := connect()
	entityID := c.JoinAs("Surfacer")

	water := servertest.BlockState(t, "minecraft:water")
	if !srv.SetBlock(0, 64, 52, water) || !srv.SetBlock(0, 65, 52, water) {
		t.Fatal("the water's chunk was not loaded")
	}
	c.MoveToGround(0.5, 64, 52.5, true)
	c.Settle()

	tick(150)
	c.MoveToGround(0.5, 64, 51.5, true)
	c.Settle()
	tick(10)
	air := int32(-1)
	bitten := 0
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayEntityMetadata:
			m := servertest.ReadBurningMetadata(t, data)
			if m.EntityID == entityID && m.HasAir {
				air = m.Air
			}
		case protocol.IDPlayDamageEvent:
			bitten++
		}
	})
	if want := int32(rules.MaxAirSupply - 150 + 40); air != want {
		t.Errorf("the air metadata said %d after the climb, want %d", air, want)
	}
	if bitten != 0 {
		t.Errorf("%d damage events arrived while surfacing, want none", bitten)
	}
}

func TestAWitherRoseWithersAStandingBody(t *testing.T) {
	t.Parallel()
	cfg := servertest.EnvironmentConfig()
	cfg.Difficulty = "normal"

	srv, connect := servertest.Start(t, cfg)
	tick := servertest.StopTicking(t, srv)
	c := connect()
	entityID := c.JoinAs("Withered")
	srv.SetFood("Withered", 17)

	rose := servertest.BlockState(t, "minecraft:wither_rose")
	if !srv.SetBlock(10, 64, 50, rose) {
		t.Fatal("the wither rose's chunk was not loaded")
	}
	c.MoveToGround(10.5, 64, 50.7, true)
	c.Settle()

	tick(1)
	c.ExpectMobEffectAdded(entityID, registry.MustMobEffect("minecraft:wither"), 0, 40)

	tick(1)
	var bitten bool
	var health float32 = -1
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlaySetHealth:
			health = servertest.ExpectHealthReport(c, data).Health
		case protocol.IDPlayDamageEvent:
			r := protocol.NewReader(data)
			victim, kind := r.ReadVarInt(), r.ReadVarInt()
			if victim == entityID && kind == registry.MustID("minecraft:damage_type", "minecraft:wither") {
				bitten = true
			}
		}
	})
	if !bitten {
		t.Error("the wither the rose planted never bit the body")
	}
	if health != 19 {
		t.Errorf("after the wither's first bite: health=%v, want 19", health)
	}
}

func TestSneakingUnderABlockCrawls(t *testing.T) {
	t.Parallel()
	cfg := servertest.EnvironmentConfig()

	srv, connect := servertest.Start(t, cfg)
	tick := servertest.StopTicking(t, srv)
	c := connect()
	c.JoinAs("Crawler")
	srv.SetFood("Crawler", 17)

	c.MoveToGround(0.5, 64, 60.5, true)
	c.Settle()

	c.Send(protocol.IDPlayPlayerInput, func(b *protocol.Buffer) { b.PutU8(protocol.InputSneak) })
	if got := c.ExpectMetadata(); got.Pose != protocol.PoseSneaking {
		t.Errorf("pose = %d, want %d (crouching)", got.Pose, protocol.PoseSneaking)
	}

	trapdoor := servertest.BlockStateWith(t, "minecraft:oak_trapdoor",
		"facing=north,half=bottom,open=false,powered=false,waterlogged=false")
	if !srv.SetBlock(0, 65, 60, trapdoor) {
		t.Fatal("the crawl's chunk was not loaded")
	}
	c.Settle()
	tick(1)
	if got := c.ExpectMetadata(); got.Pose != protocol.PoseSwimming {
		t.Errorf("pose = %d, want %d (swimming, the crawl)", got.Pose, protocol.PoseSwimming)
	}

	tick(12)
	if n := servertest.DrainDamage(c); n != 0 {
		t.Errorf("%d damage events arrived once the body crawled, want none", n)
	}
}

func TestCreativeIsUntouchedByTheEnvironment(t *testing.T) {
	t.Parallel()
	cfg := servertest.EnvironmentConfig()
	cfg.GameMode = "creative"

	srv, connect := servertest.Start(t, cfg)
	tick := servertest.StopTicking(t, srv)
	c := connect()
	c.JoinAs("Untouchable")

	lava := servertest.BlockState(t, "minecraft:lava")
	water := servertest.BlockState(t, "minecraft:water")
	if !srv.SetBlock(30, 64, 20, lava) || !srv.SetBlock(30, 64, 30, water) || !srv.SetBlock(30, 65, 30, water) {
		t.Fatal("the test's chunks were not loaded")
	}
	c.MoveToGround(30.5, 64, 20.5, true)
	c.Settle()
	tick(30)
	hurt, burnt := 0, false
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayDamageEvent:
			hurt++
		case protocol.IDPlayEntityMetadata:
			m := servertest.ReadBurningMetadata(t, data)
			if m.Flags&protocol.EntityFlagOnFire != 0 {
				burnt = true
			}
		}
	})
	if hurt != 0 {
		t.Errorf("%d damage events arrived for a creative player in lava, want none", hurt)
	}
	if burnt {
		t.Error("a creative player in lava shows the on-fire bit")
	}
	c.MoveToGround(30.5, 64, 30.5, true)
	c.Settle()
	tick(rules.MaxAirSupply + 40)
	hurt = 0
	c.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlayDamageEvent {
			hurt++
		}
	})
	if hurt != 0 {
		t.Errorf("%d damage events arrived for a creative player under water, want none", hurt)
	}
}

type bite struct{ x, y, z int32 }

func TestAnEnvironmentBlockBitesOnTheTenTickRhythm(t *testing.T) {
	t.Parallel()
	rows := []struct {
		name        string
		blocks      []bite
		block       string
		standX      float64
		z           float64
		damageType  string
		first, next float32
		afterFirst  func(t *testing.T, srv *server.Server, c *servertest.Client, entityID int32)
		afterBites  func(t *testing.T, srv *server.Server, c *servertest.Client, tick func(int))
	}{
		{"lava", []bite{{0, 64, 20}}, "minecraft:lava", 0.5, 20.5, "minecraft:lava", 16, 12,
			func(t *testing.T, srv *server.Server, c *servertest.Client, entityID int32) {
				expectEnvSound(srv, t, c, "minecraft:entity.generic.burn")
				metadata := c.ExpectMetadata()
				if metadata.EntityID != entityID || metadata.Flags&protocol.EntityFlagOnFire == 0 {
					t.Errorf("metadata after a tick in lava = %+v, want the on-fire bit set for the player's own body", metadata)
				}
			}, nil},
		{"cactus", []bite{{10, 64, 50}}, "minecraft:cactus", 10.5, 50.7, "minecraft:cactus", 19, 18, nil, nil},
		{"suffocation", []bite{{10, 64, 60}, {10, 65, 60}}, "minecraft:stone", 10.5, 60.5, "minecraft:in_wall", 19, 18, nil,
			func(t *testing.T, srv *server.Server, c *servertest.Client, tick func(int)) {
				if !srv.SetBlock(10, 65, 60, 0) {
					t.Fatal("the wall's chunk was not loaded")
				}
				c.Settle()
				tick(20)
				if n := servertest.DrainDamage(c); n != 0 {
					t.Errorf("%d damage events arrived with the wall gone, want none", n)
				}
			}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			srv, connect := servertest.Start(t, servertest.EnvironmentConfig())
			tick := servertest.StopTicking(t, srv)
			c := connect()
			entityID := c.JoinAs("Singed")
			srv.SetFood("Singed", 17)

			state := servertest.BlockState(t, row.block)
			for _, at := range row.blocks {
				if !srv.SetBlock(at.x, at.y, at.z, state) {
					t.Fatal("the block's chunk was not loaded")
				}
			}
			c.MoveToGround(row.standX, 64, row.z, true)
			c.Settle()

			tick(1)
			if got := c.ExpectHealth(); got.Health != row.first {
				t.Errorf("after one tick: health=%v, want %v", got.Health, row.first)
			}
			c.ExpectDamageEvent(entityID, row.damageType, 0)
			if row.afterFirst != nil {
				row.afterFirst(t, srv, c, entityID)
			}
			tick(9)
			if n := servertest.DrainDamage(c); n != 0 {
				t.Errorf("%d damage events arrived inside the invulnerability window, want none", n)
			}
			tick(1)
			if got := c.ExpectHealth(); got.Health != row.next {
				t.Errorf("after the second bite: health=%v, want %v", got.Health, row.next)
			}
			c.ExpectDamageEvent(entityID, row.damageType, 0)
			if row.afterBites != nil {
				row.afterBites(t, srv, c, tick)
			}
		})
	}
}
