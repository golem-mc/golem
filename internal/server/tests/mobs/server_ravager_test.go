package mobs

import (
	"math"
	"math/rand"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const (
	ravagerKind = "minecraft:ravager"
	ravagerHero = "Slayer"
)

func ravagerWorld(t *testing.T) (*server.Server, *servertest.Client, int32) {
	t.Helper()
	srv, c := servertest.Dial(t, servertest.HostileTestConfig())
	srv.SetDifficulty(rules.DifficultyNormal)
	id := c.JoinAs(ravagerHero)
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	return srv, c, id
}

func TestARavagersBlowHurtsTwelveAndShovesAlongItsFacing(t *testing.T) {
	t.Parallel()
	srv, c, playerID := ravagerWorld(t)
	id := srv.SpawnMob(ravagerKind, 3.5, 64, 0.5)
	srv.SetMobNoAI(id)
	srv.SetPlayerVelocity(ravagerHero, 0, 0, 0)
	if !srv.StrikePlayerWith(id, ravagerHero, 12) {
		t.Fatal("the strike found no ravager or player")
	}
	if hp := srv.PlayerHealth(ravagerHero); hp != 8 {
		t.Errorf("health = %v, want 8 after the blow of 12", hp)
	}
	var got [][3]float64
	c.ReadTicks(srv, 1, func(pid int32, data []byte) bool {
		if pid != protocol.IDPlaySetEntityMotion {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() == playerID {
			vx, vy, vz := r.ReadLpVec3()
			got = append(got, [3]float64{vx, vy, vz})
		}
		return false
	})
	if len(got) == 0 {
		t.Fatal("the blow shoved nobody")
	}
	vx, vy, vz := rules.KnockbackExtra(0.5-3.5, 0, 0, 0.75, 1, true, rand.New(rand.NewSource(1)))
	vx, vy, vz = vx*0.546, (vy-0.08)*0.98, vz*0.546
	if math.Abs(got[0][0]-vx) > 0.01 || math.Abs(got[0][1]-vy) > 0.01 || math.Abs(got[0][2]-vz) > 0.01 {
		t.Errorf("shove = %v, want (%v, %v, %v)", got[0], vx, vy, vz)
	}
}

func TestAShieldedRavagerBlowStunsOrThrows(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.HostileTestConfig(), servertest.OpsListing(t, ravagerHero))
	srv.SetDifficulty(rules.DifficultyNormal)
	c := connect().Join(ravagerHero)
	c.MoveToGround(0.5, 64, 0.5, true)
	srv.GiveSlot(ravagerHero, player.OffHandSlot, protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:shield"), Count: 1})
	c.UseItemRightClicks(protocol.HandOff)
	c.Settle()
	servertest.HoldTicks(t, srv)
	id := srv.SpawnMob(ravagerKind, 0.5, 64, 3.5)
	srv.SetMobNoAI(id)
	servertest.RunTicks(t, srv, 10)
	var stuns, throws int
	for range 60 {
		if stuns > 0 && throws > 0 {
			break
		}
		srv.SetMobRavagerTicks(id, 0, 0, 0)
		srv.SetPlayerVelocity(ravagerHero, 0, 0, 0)
		if !srv.StrikePlayerWith(id, ravagerHero, 12) {
			t.Fatal("the strike found no ravager or player")
		}
		if hp := srv.PlayerHealth(ravagerHero); hp != 20 {
			t.Fatalf("health = %v, want the shield to have blocked the blow", hp)
		}
		vx, _, vz := srv.PlayerVelocity(ravagerHero)
		_, stun, _, _ := srv.MobRavagerTicks(id)
		switch {
		case stun == 40 && math.Abs(vx) < 1e-6 && math.Abs(vz+0.05) < 1e-6:
			stuns++
		case stun == 0 && math.Abs(vx) < 1e-6 && math.Abs(vz+4.0/3) < 1e-6:
			throws++
		default:
			t.Fatalf("stun = %d with velocity (%v, %v), want 40 ticks and (0, -0.05) or no stun and (0, -1.3333)", stun, vx, vz)
		}
	}
	if stuns == 0 || throws == 0 {
		t.Errorf("stuns = %d, throws = %d over the blows, want both", stuns, throws)
	}
}

func TestARavagerBreaksTheLeavesItMeets(t *testing.T) {
	t.Parallel()
	for _, griefing := range []bool{true, false} {
		srv, _, _ := ravagerWorld(t)
		srv.SetGameRule("mob_griefing", griefing)
		leaves := registry.MustState("minecraft:oak_leaves", map[string]string{"persistent": "true"})
		wall := 0
		for x := int32(-40); x <= 40; x++ {
			for y := int32(64); y <= 68; y++ {
				if srv.SetBlock(x, y, 6, leaves) {
					wall++
				}
			}
		}
		if wall == 0 {
			t.Fatal("the leaf wall was not placed")
		}
		srv.SetBlock(4, 64, 9, servertest.MustState(t, "minecraft:sculk_sensor", nil))
		id := srv.SpawnMob(ravagerKind, 0.5, 64, 8.2)
		servertest.RunTicks(t, srv, 20)
		srv.PushMob(id, 0, 0, -0.6)
		servertest.RunTicks(t, srv, 6)
		broken := false
		for x := int32(-8); x <= 8; x++ {
			if srv.BlockAt(x, 64, 6) != leaves {
				broken = true
			}
		}
		if broken != griefing {
			t.Errorf("mob_griefing %v: leaves broken = %v", griefing, broken)
		}
		_, props := servertest.StatePropsOf(t, srv, 4, 64, 9)
		if heard := props["sculk_sensor_phase"] != "inactive"; heard != griefing {
			t.Errorf("mob_griefing %v: sensor phase %q", griefing, props["sculk_sensor_phase"])
		}
	}
}

func riddenRavager(t *testing.T, srv *server.Server, rider string) int32 {
	t.Helper()
	id := srv.SpawnMob(ravagerKind, 6.5, 64, 0.5)
	if !srv.LinkMobsForTest(id, srv.SpawnMob(rider, 6.5, 64, 0.5)) {
		t.Fatal("the rider was not seated")
	}
	return id
}

func ravagerGores(c *servertest.Client, srv *server.Server, playerID, id int32, n int) bool {
	var gored bool
	pumpTicks(c, srv, n, servertest.HostileSkip, func(pid int32, data []byte) bool {
		if pid == protocol.IDPlayDamageEvent {
			r := protocol.NewReader(data)
			victim, _, cause := r.ReadVarInt(), r.ReadVarInt(), r.ReadVarInt()
			gored = victim == playerID && cause == id+1
		}
		return gored
	})
	return gored
}

func TestARavagerRiddenByAPillagerStillAttacks(t *testing.T) {
	t.Parallel()
	srv, c, playerID := ravagerWorld(t)
	id := riddenRavager(t, srv, "minecraft:pillager")
	if !ravagerGores(c, srv, playerID, id, 400) {
		t.Error("the ridden ravager never hit the player in 400 ticks")
	}
}

func TestARavagersRoarThrowsAfterTheHurtKnockback(t *testing.T) {
	t.Parallel()
	srv, _, _ := ravagerWorld(t)
	noAI := nbt.Compound{"NoAI": nbt.Byte(1)}
	id := srv.SpawnMobTagged(ravagerKind, 0.5, 64, 8.5, nbt.Compound{"NoAI": nbt.Byte(1), "StunTick": nbt.Int(5)})
	cow := srv.SpawnMobTagged("minecraft:cow", -3.5, 64, 8.5, noAI)
	witch := srv.SpawnMobTagged("minecraft:witch", -1.5, 64, 8.5, noAI)
	if id == 0 || cow == 0 || witch == 0 {
		t.Fatal("a mob was refused")
	}
	servertest.RunTicks(t, srv, 30)
	for _, c := range []struct {
		id   int32
		want float64
	}{{cow, -1.4}, {witch, -2.4}} {
		vx, vy, _, ok := srv.MobVelocity(c.id)
		if !ok {
			t.Fatalf("mob %d is gone", c.id)
		}
		if math.Abs(vx-c.want) > 1e-6 || math.Abs(vy-0.2) > 1e-6 {
			t.Errorf("mob %d motion = (%v, %v), want (%v, 0.2)", c.id, vx, vy, c.want)
		}
	}
}

func TestARavagersRoarHurtsAndThrowsMannequinsAndStands(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		kind       string
		griefing   bool
		health     float64
		vx, vy, vz float64
	}{
		{"immovable mannequin", "mannequin", true, 14, 2, 0.2, 0},
		{"marker stand", "armor_stand", true, 20, 2, 0.2, 0},
		{"stand without griefing", "armor_stand", false, 20, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, _, _ := ravagerWorld(t)
			srv.RunLine("fill -9 63 -9 9 70 9 barrier")
			srv.RunLine("fill -8 64 -8 8 69 8 air")
			srv.SetGameRule("mob_griefing", tc.griefing)
			ravager := srv.SpawnMob(ravagerKind, 5.5, 64, 5.5)
			srv.SetMobNoAI(ravager)
			srv.SetMobRavagerTicks(ravager, 0, 0, 12)
			var body int32
			var state func() (float64, float64, float64, float64)
			if tc.kind == "mannequin" {
				body = srv.SpawnMannequinForTest(7.5, 64, 5.5)
				state = func() (float64, float64, float64, float64) { return srv.MannequinStateForTest(body, true) }
			} else {
				srv.RunLine("summon armor_stand 7.5 64 5.5 {Marker:1b}")
				body = srv.ArmorStandsInDimension("minecraft:overworld")[0].ID
				state = func() (float64, float64, float64, float64) {
					vx, vy, vz, _ := srv.ArmorStandVelocity(body)
					return 20, vx, vy, vz
				}
			}
			state()
			servertest.RunTicks(t, srv, 10)
			health, vx, vy, vz := state()
			if health != tc.health || math.Abs(vx-tc.vx) > 1e-6 || math.Abs(vy-tc.vy) > 1e-6 || math.Abs(vz-tc.vz) > 1e-6 {
				t.Errorf("health %v motion [%v %v %v], want %v [%v %v %v]", health, vx, vy, vz, tc.health, tc.vx, tc.vy, tc.vz)
			}
		})
	}
}
