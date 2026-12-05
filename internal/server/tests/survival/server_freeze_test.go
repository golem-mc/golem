package survival

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/registry"
)

type frozenView struct {
	entityID  int32
	flags     uint8
	air       int32
	hasAir    bool
	frozen    int32
	hasFrozen bool
}

func readFrozenMetadata(t *testing.T, data []byte) frozenView {
	t.Helper()
	r := protocol.NewReader(data)
	v := frozenView{entityID: r.ReadVarInt()}
	m, ok := servertest.ReadMetadata(r)
	if !ok {
		t.Fatal("entity metadata did not decode")
	}
	if e := servertest.MetaOf(m, protocol.MetadataIndexEntityFlags); e != nil {
		v.flags = e.ByteVal
	}
	if e := servertest.MetaOf(m, protocol.MetadataIndexAir); e != nil {
		v.hasAir, v.air = true, e.VarintVal
	}
	if e := servertest.MetaOf(m, protocol.MetadataIndexTicksFrozen); e != nil {
		v.hasFrozen, v.frozen = true, e.VarintVal
	}
	return v
}

func inPowderSnow(t *testing.T, name string, z int32) (*server.Server, *servertest.Client, func(int), int32) {
	t.Helper()
	srv, connect := servertest.Start(t, servertest.EnvironmentConfig())
	tick := servertest.StopTicking(t, srv)
	release := srv.HoldChunk(0, z)
	t.Cleanup(release)
	c := connect()
	entityID := c.JoinAs(name)
	if !srv.SetBlock(0, 64, z, servertest.BlockState(t, "minecraft:powder_snow")) {
		t.Fatal("the powder snow's chunk was not loaded")
	}
	c.MoveToGround(0.5, 64, float64(z)+0.5, true)
	c.EndTick()
	c.EndTick()
	c.Settle()
	return srv, c, tick, entityID
}

func TestPowderSnowFreezesAPlayer(t *testing.T) {
	t.Parallel()
	srv, c, tick, entityID := inPowderSnow(t, "Frozone", 80)
	srv.SetFood("Frozone", 17)

	tick(140)
	first, frozen, bitten := int32(-1), int32(-1), 0
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayEntityMetadata:
			if m := readFrozenMetadata(t, data); m.entityID == entityID && m.hasFrozen {
				if first < 0 {
					first = m.frozen
				}
				frozen = m.frozen
			}
		case protocol.IDPlayDamageEvent:
			bitten++
		}
	})
	if first != 1 {
		t.Errorf("the first frozen metadata said %d, want the 1 of the first tick in the snow", first)
	}
	if frozen != 140 {
		t.Errorf("the frozen metadata said %d after a hundred and forty ticks in the snow, want 140", frozen)
	}
	if bitten != 0 {
		t.Errorf("%d damage events arrived before the freeze was full, want none", bitten)
	}

	tick(19)
	if n := servertest.DrainDamage(c); n != 0 {
		t.Errorf("%d damage events arrived before the freeze's sixtieth, want none", n)
	}
	tick(1)
	if got := c.ExpectHealth(); got.Health != 19 {
		t.Errorf("the first freeze hurt took the health to %v, want 19", got.Health)
	}
	c.ExpectDamageEvent(entityID, "minecraft:freeze", 0)

	tick(39)
	if n := servertest.DrainDamage(c); n != 0 {
		t.Errorf("%d damage events arrived between the freeze's bites, want none", n)
	}
	tick(1)
	if got := c.ExpectHealth(); got.Health != 18 {
		t.Errorf("the second freeze hurt took the health to %v, want 18", got.Health)
	}
	c.ExpectDamageEvent(entityID, "minecraft:freeze", 0)
}

func TestAPlayerThawsOutOfPowderSnow(t *testing.T) {
	t.Parallel()
	srv, c, tick, entityID := inPowderSnow(t, "Thawed", 82)
	srv.SetFood("Thawed", 17)

	tick(140)
	frozen, bitten := int32(-1), 0
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayEntityMetadata:
			if m := readFrozenMetadata(t, data); m.entityID == entityID && m.hasFrozen {
				frozen = m.frozen
			}
		case protocol.IDPlayDamageEvent:
			bitten++
		}
	})
	if frozen != 140 {
		t.Fatalf("the frozen metadata said %d after the stand in the snow, want 140", frozen)
	}
	if bitten != 0 {
		t.Fatalf("%d damage events arrived while the freeze filled, want none", bitten)
	}

	c.MoveToGround(0.5, 64, 83.5, true)
	c.Settle()
	tick(70)
	first, frozen := int32(-1), int32(-1)
	bitten = 0
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayEntityMetadata:
			if m := readFrozenMetadata(t, data); m.entityID == entityID && m.hasFrozen {
				if first < 0 {
					first = m.frozen
				}
				frozen = m.frozen
			}
		case protocol.IDPlayDamageEvent:
			bitten++
		}
	})
	if first != 138 {
		t.Errorf("the first thawing metadata said %d, want the 138 of two off the 140", first)
	}
	if frozen != 0 {
		t.Errorf("the thaw's last metadata said %d, want the counter at nothing", frozen)
	}
	if bitten != 0 {
		t.Errorf("%d damage events arrived through the thaw, want none", bitten)
	}

	tick(30)
	frozenArrived := false
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayEntityMetadata:
			if m := readFrozenMetadata(t, data); m.entityID == entityID && m.hasFrozen {
				frozenArrived = true
			}
		case protocol.IDPlayDamageEvent:
			bitten++
		}
	})
	if frozenArrived {
		t.Error("frozen metadata arrived after the thaw, want the counter left alone at nothing")
	}
	if bitten != 0 {
		t.Errorf("%d damage events arrived after the thaw, want none", bitten)
	}
}

func TestIgnitionClearsTheFreeze(t *testing.T) {
	t.Parallel()
	srv, c, tick, entityID := inPowderSnow(t, "Thawing", 94)
	srv.SetFood("Thawing", 17)

	tick(140)
	frozen := int32(-1)
	c.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlayEntityMetadata {
			if m := readFrozenMetadata(t, data); m.entityID == entityID && m.hasFrozen {
				frozen = m.frozen
			}
		}
	})
	if frozen != 140 {
		t.Fatalf("the frozen metadata before the flame said %d, want 140", frozen)
	}

	if !srv.SetBlock(0, 64, 94, servertest.BlockState(t, "minecraft:fire")) {
		t.Fatal("the fire's chunk was not loaded")
	}
	c.Settle()
	tick(1)
	frozen = -1
	c.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlayEntityMetadata {
			if m := readFrozenMetadata(t, data); m.entityID == entityID && m.hasFrozen {
				frozen = m.frozen
			}
		}
	})
	if frozen != 138 {
		t.Errorf("the frozen metadata on the douse's first flame tick said %d, want the 138 of the thaw alone", frozen)
	}

	tick(19)
	frozen = -1
	c.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlayEntityMetadata {
			if m := readFrozenMetadata(t, data); m.entityID == entityID && m.hasFrozen {
				frozen = m.frozen
			}
		}
	})
	if frozen != 0 {
		t.Errorf("the frozen metadata once the flame took said %d, want the cleared nought", frozen)
	}
}

func TestPowderSnowSlowsTheFrozen(t *testing.T) {
	t.Parallel()
	_, c, tick, entityID := inPowderSnow(t, "Slowpoke", 96)
	tick(140)

	full := func(e servertest.AttrEntry) bool {
		for _, m := range e.Modifiers {
			if m.Id == "minecraft:powder_snow" && math.Abs(m.Amount+0.05) < 1e-9 {
				return true
			}
		}
		return false
	}
	e := c.AwaitAttributes(entityID, servertest.AttrMovementSpeed, full)[servertest.AttrMovementSpeed]
	if got := e.Value(); math.Abs(got-0.05) > 1e-6 {
		t.Errorf("the frozen movement speed = %v, want the 0.05 of a full freeze", got)
	}
}

func inPowderSnowPit(t *testing.T) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
	c.Settle()
	srv.StopTick()
	release := srv.HoldChunk(5, 5)
	t.Cleanup(release)
	srv.SetPaused(true)
	srv.SetDayTime(18000)

	snow := servertest.BlockState(t, "minecraft:powder_snow")
	stone := servertest.BlockState(t, "minecraft:stone")
	for x := int32(4); x <= 6; x++ {
		for z := int32(4); z <= 6; z++ {
			srv.SetBlock(x, 63, z, stone)
			srv.SetBlock(x, 64, z, snow)
			srv.SetBlock(x, 65, z, snow)
		}
	}
	if got := srv.BlockAt(5, 64, 5); got != snow {
		t.Fatal("the pit's chunk was not loaded")
	}
	return srv, c
}

func summonIntoPowderSnow(t *testing.T, srv *server.Server, c *servertest.Client, kind string) int32 {
	t.Helper()
	c.ChatCommand("summon minecraft:" + kind + " 5.5 64 5.5 {NoAI:1b}")
	typeID, ok := registry.EntityTypeID("minecraft:" + kind)
	if !ok {
		t.Fatalf("no entity type for minecraft:%s", kind)
	}
	id := c.ExpectSummonedMob(typeID)
	c.Settle()
	return id
}

func TestACowInPowderSnowFreezes(t *testing.T) {
	t.Parallel()
	srv, c := inPowderSnowPit(t)
	cowID := summonIntoPowderSnow(t, srv, c, "cow")

	srv.TickMobs(140)
	first, frozen, bitten := int32(-1), int32(-1), 0
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayEntityMetadata:
			if m := readFrozenMetadata(t, data); m.entityID == cowID && m.hasFrozen {
				if first < 0 {
					first = m.frozen
				}
				frozen = m.frozen
			}
		case protocol.IDPlayDamageEvent:
			bitten++
		}
	})
	if first != 1 {
		t.Errorf("the cow's first frozen metadata said %d, want 1", first)
	}
	if frozen != 140 {
		t.Errorf("the cow's frozen metadata said %d after a hundred and forty ticks, want 140", frozen)
	}
	if bitten != 0 {
		t.Errorf("%d damage events arrived before the cow's freeze was full, want none", bitten)
	}

	srv.TickMobs(19)
	bitten = 0
	c.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlayDamageEvent {
			bitten++
		}
	})
	if bitten != 0 {
		t.Errorf("%d damage events arrived before the cow's freeze's fortieth, want none", bitten)
	}

	srv.TickMobs(1)
	bitten, froze := 0, false
	c.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlayDamageEvent {
			return
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != cowID {
			return
		}
		bitten++
		if got, want := r.ReadVarInt(), registry.MustID("minecraft:damage_type", "minecraft:freeze"); got == want {
			froze = true
		}
		if got := r.ReadVarInt(); got != 0 {
			t.Errorf("the freeze's cause ID = %d, want nobody behind it", got)
		}
		if got := r.ReadVarInt(); got != 0 {
			t.Errorf("the freeze's direct ID = %d, want nobody behind it", got)
		}
		if r.ReadBool() {
			t.Error("the freeze's event carries a position, which only /damage gives")
		}
	})
	if bitten != 1 || !froze {
		t.Errorf("the frozen cow's bite came to %d events, %v freeze-named, want one freeze hurt", bitten, froze)
	}
}
