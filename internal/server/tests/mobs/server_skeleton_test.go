package mobs

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/google/uuid"

	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

var skeletonSkip = servertest.Background.Or(servertest.BlockChanges).Or(servertest.ChunkStream).Or(servertest.EntityMoves).With(
	protocol.IDPlayWorldEvent, protocol.IDPlaySetEntityMotion, protocol.IDPlayEntityAnimation,
	protocol.IDPlayEntityEquipment, protocol.IDPlayContainerSlot, protocol.IDPlayPingResponse,
	protocol.IDPlayPlayerInfoUpdate, protocol.IDPlaySpawnEntity, protocol.IDPlayEntityMetadata,
	protocol.IDPlayRemoveEntities, protocol.IDPlaySoundEffect).Has

func waitForArrowMetadata(c *servertest.Client, srv *server.Server, a servertest.SpawnedArrow, ticks int) *servertest.ArrowMetadata {
	c.T.Helper()
	var found *servertest.ArrowMetadata
	c.ReadTicks(srv, ticks, func(gotID int32, data []byte) bool {
		if gotID == protocol.IDPlayEntityMetadata && protocol.NewReader(data).ReadVarInt() == a.EntityID {
			m := servertest.ReadArrowMetadata(c, data)
			found = &m
			return true
		}
		return false
	})
	return found
}

func TestADrawnBowFiresAnArrow(t *testing.T) {
	t.Parallel()
	srv, c, playerID := servertest.JoinAs(t, servertest.BowTestConfig(), "Archer")
	servertest.GiveBowAndArrows(srv, "Archer")

	c.MoveTo(0.5, 64, 0.5, -90, 0)
	srv.StopTick()
	servertest.DrawBow(c, -90, 0)
	c.Settle()
	for i := 0; srv.BowTicks("Archer") < 15; i++ {
		if i == 15 {
			t.Fatalf("fifteen ticks drew the bow %d ticks, want 15", srv.BowTicks("Archer"))
		}
		srv.TickSurvival()
	}
	servertest.ReleaseBow(c)
	c.SettleKeeping()
	if left := srv.BowTicks("Archer"); left != 0 {
		t.Fatalf("the release left the bow drawn %d ticks, want it spent", left)
	}
	srv.StartTick()

	arrow := servertest.ExpectArrowSpawn(srv, c)
	if arrow.OwnerID != playerID {
		t.Errorf("the arrow's data field names entity %d, want the shooter's %d", arrow.OwnerID, playerID)
	}
	speed := arrow.Vx*arrow.Vx + arrow.Vy*arrow.Vy + arrow.Vz*arrow.Vz
	if speed < 1 || speed > 16 {
		t.Errorf("the arrow flies at %v blocks a tick squared, want the one to sixteen of a draw's power", speed)
	}
	if arrow.Vy > 0.5 || arrow.Vy < -0.5 {
		t.Errorf("a level shot's rise = %v, want the flat of a level look", arrow.Vy)
	}
	if d := arrow.Y - (64 + 1.62 - 0.1); d < -0.2 || d > 0.2 {
		t.Errorf("the arrow was born at y=%v, want the shooter's eye less its tenth", arrow.Y)
	}
	if metadata := waitForArrowMetadata(c, srv, arrow, 0); metadata != nil && metadata.Crit {
		t.Errorf("a shot short of the full draw came out critical: %#v", *metadata)
	}
	if left := srv.InventorySlot("Archer", 37); left.Count != 4 {
		t.Errorf("the quiver holds %d arrows after the shot, want the four one shot left", left.Count)
	}
}

func TestAFullyDrawnArrowHitsAMobInFront(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.BowTestConfig(), "Archer")
	servertest.GiveBowAndArrows(srv, "Archer")

	cowID := srv.SpawnMob("minecraft:cow", 10.5, 64, 0.5)
	cow := c.ExpectMobSpawn(protocol.EntityTypeCow)
	if cow.EntityID != cowID {
		t.Fatalf("spawned cow's entity ID = %d, want the one SpawnMob reported (%d)", cow.EntityID, cowID)
	}

	c.MoveTo(0.5, 64, 0.5, -90, 12)
	servertest.DrawBow(c, -90, 12)
	servertest.HoldDraw(t, srv, "Archer", 24)
	srv.MoveMob(cowID, 4.5, 0.5)
	servertest.ReleaseBow(c)

	hurt := false
	for gotID, data := range c.Stream() {
		switch gotID {
		case protocol.IDPlayEntityMetadata:
			m, ok := servertest.MetadataFor(c.T, data, cowID)
			if !ok {
				continue
			}
			if e := servertest.MetaOf(m, protocol.MetadataIndexLivingHealth); e != nil && e.Typ == protocol.MetadataFloat && e.FloatVal < 10 {
				hurt = true
			}
		case protocol.IDPlayEntityEvent:
			r := protocol.NewReader(data)
			if r.ReadI32() == cowID && r.ReadU8() == protocol.EntityStatusDeath {
				hurt = true
			}
		}
		if hurt {
			break
		}
	}
	if !hurt {
		t.Fatal("a full draw at a cow four blocks off never hurt or killed it")
	}
}

func TestASkeletonShootsAPlayerAtNight(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BowTestConfig())
	srv.SetDifficulty(rules.DifficultyHard)
	srv.SetDayTime(18000) // midnight, whose dark is no daylight burn
	c := connect()
	playerID := c.JoinAs("Prey")

	skeletonID := srv.SpawnMob("minecraft:skeleton", 8.5, 64, 0.5)
	skeleton := c.ExpectSkeletonSpawn(skeletonID)
	identity, ok := srv.MobUUID(skeletonID)
	if !ok {
		t.Fatal("skeleton has no UUID")
	}
	if skeleton.Health != 20 {
		t.Errorf("spawned skeleton's health = %v, want the vanilla twenty", skeleton.Health)
	}
	if skeleton.SpeedAttribute != 0.25 {
		t.Errorf("spawned skeleton's speed = %v, want the vanilla 0.25", skeleton.SpeedAttribute)
	}
	if !skeleton.BowInHand {
		t.Error("spawned skeleton holds nothing in its main hand, want the bow")
	}

	c.MoveTo(0.5, 86, 0.5, 0, 0)
	c.MoveToGround(0.5, 64, 0.5, true)

	var (
		healthDropped bool
		damageEvent   bool
		deathData     []byte
	)
	pumpTicks(c, srv, 500, skeletonSkip, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlaySetHealth:
			h := servertest.ExpectHealthReport(c, data)
			if h.Health < 20 {
				healthDropped = true
			}
		case protocol.IDPlayDamageEvent:
			r := protocol.NewReader(data)
			if victim := r.ReadVarInt(); victim != playerID {
				return false
			}
			if got := r.ReadVarInt(); got != registry.MustID("minecraft:damage_type", rules.DamageTypeArrow.Name()) {
				return false
			}
			if got := r.ReadVarInt(); got != skeletonID+1 {
				c.T.Errorf("damage cause ID = %d, want the skeleton's %d", got, skeletonID+1)
			}
			if got := r.ReadVarInt(); got == 0 || got == skeletonID+1 {
				c.T.Errorf("damage direct ID = %d, want the arrow's own, above the skeleton's", got)
			}
			damageEvent = true
		case protocol.IDPlayCombatDeath:
			deathData = data
			return true
		}
		return false
	})
	if !healthDropped {
		t.Error("the skeleton's shots never dropped the player's health")
	}
	if !damageEvent {
		t.Error("the arrow's blow never came with its damage event")
	}
	if deathData == nil {
		t.Fatal("the skeleton's shot never landed fatally")
	}
	want := protocol.Buffer{}
	want.PutVarInt(playerID)
	want.PutText(rules.DeathMessage(rules.DamageTypeArrow, servertest.PlayerDisplayComponent("Prey"),
		&rules.Killer{Name: servertest.EntityDisplayComponent("minecraft:skeleton", "entity.minecraft.skeleton", uuid.MustParse(identity))}))
	if !bytes.Equal(deathData, want.Bytes()) {
		t.Errorf("combat death = % X, want the arrow's own message % X", deathData, want.Bytes())
	}
}
