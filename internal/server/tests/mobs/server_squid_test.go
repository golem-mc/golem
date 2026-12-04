package mobs

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	server "github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// The squid tests: the body's own half of the water categories, driven the
// way the summon and combat tests drive the server — through a real
// connection whose operator summons into a hand-laid pond, with the loop
// stopped and the ticks driven by hand so the swims are the same every run.

// The pond: water two blocks deep, dug into the stone of the flat test
// world, with a stone ledge standing dry at its north end for the striking
// player. The player's ledge and the pond's north edge sit within a
// swing's reach of each other.
const (
	pondY            = 62
	pondXLo          = 6
	pondXHi          = 10
	pondZLo          = -12
	pondZHi          = -4
	pondCentreX      = 8.5
	pondNorth        = -4.5
	playerX, playerZ = 8.5, -2.5
)

// squidTests is the squid behaviour tests' fixture: the flat world, an
// operator to run the summons, and the pond dug into its stone. The loop is
// stopped, so the ticks the tests drive by hand are the only ones the body
// lives, and the clock stands at noon, where nothing burns.
func squidTests(t *testing.T) (*server.Server, *servertest.Client) {
	t.Helper()
	const name = "Striker"
	cfg := servertest.SpawningTestConfig()
	srv, c := servertest.Join(t, cfg, name, servertest.WriteOpsFile(t, servertest.OpRecord{
		UUID:  protocol.OfflineUUID(name).String(),
		Name:  name,
		Level: 4,
	}))
	c.MoveToGround(playerX, 64, playerZ, true)
	c.Settle()
	srv.SetDayTime(servertest.Noon)
	srv.StopTick()
	layPond(t, srv)
	return srv, c
}

// layPond digs the pond the squid tests summon into: still water two blocks
// deep into the surface of the flat stone, over the whole pond rectangle.
func layPond(t *testing.T, srv *server.Server) {
	t.Helper()
	water, ok := registry.FindState("minecraft:water", map[string]string{"level": "0"})
	if !ok {
		t.Fatal("the block registry has no still water state")
	}
	for x := int32(pondXLo); x <= pondXHi; x++ {
		for z := int32(pondZLo); z <= pondZHi; z++ {
			if !srv.SetBlock(x, pondY, z, water) || !srv.SetBlock(x, pondY+1, z, water) {
				t.Fatalf("the pond's chunk at (%d, %d) was not loaded", x, z)
			}
		}
	}
}

// summonSquid summons one of the two squids into the pond at the block
// centre given and returns its entity ID, the success line read on the way.
func summonSquid(t *testing.T, c *servertest.Client, kind string, entityType int32, x, z float64) int32 {
	t.Helper()
	return summonSquidTagged(t, c, kind, entityType, x, z, "")
}

// summonSquidTagged is summonSquid with a compound tag after the position,
// read onto the body as any summon's tag is.
func summonSquidTagged(t *testing.T, c *servertest.Client, kind string, entityType int32, x, z float64, tag string) int32 {
	t.Helper()
	return summonSquidSpawn(t, c, kind, entityType, x, z, tag).EntityID
}

// summonSquidSpawn is summonSquidTagged returning the spawn as read.
func summonSquidSpawn(t *testing.T, c *servertest.Client, kind string, entityType int32, x, z float64, tag string) servertest.SpawnedMob {
	t.Helper()
	command := "summon " + kind + " " + fmt.Sprintf("%g", x) + " 62 " + fmt.Sprintf("%g", z)
	if tag != "" {
		command += " " + tag
	}
	c.ChatCommand(command)
	servertest.AwaitSummonFeedback(t, c, kind, "entity.minecraft."+kind[len("minecraft:"):])
	return c.ExpectMobSpawn(entityType)
}

func TestSquidInkSpreadsAlongBodyTilt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		kind      string
		entityTyp int32
		squirt    string
		ink       int32
		baby      bool
	}{
		{"squid", "minecraft:squid", protocol.EntityTypeSquid,
			"minecraft:entity.squid.squirt", protocol.ParticleSquidInk, false},
		{"glow squid", "minecraft:glow_squid", protocol.EntityTypeGlowSquid,
			"minecraft:entity.glow_squid.squirt", protocol.ParticleGlowSquidInk, false},
		{"baby glow squid", "minecraft:glow_squid", protocol.EntityTypeGlowSquid,
			"minecraft:entity.glow_squid.squirt", protocol.ParticleGlowSquidInk, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, c := squidTests(t)
			const vx, vy, vz = 0.08, 0.02, -0.07
			const ticks = 6 // Before the first tentacle pump can change the motion.
			tag := fmt.Sprintf("{Motion:[%g,%g,%g],Rotation:[0f,0f]", vx, vy, vz)
			minScale := 0.3
			if tc.baby {
				tag += ",Age:-24000"
				minScale = 0.1
			}
			spawn := summonSquidSpawn(t, c, tc.kind, tc.entityTyp, pondCentreX, pondNorth, tag+"}")
			srv.TickMobs(ticks)
			c.Settle()

			// Squid.aiStep eases the rotations by a tenth per tick. The ink
			// uses the previous tick's angles (Squid.rotateVector).
			turned := 1 - math.Pow(0.9, ticks-1)
			sp, cp := math.Sincos(-math.Atan2(math.Hypot(vx, vz), vy) * turned)
			sy, cy := math.Sincos(math.Atan2(vx, vz) * turned)
			wantX := spawn.X + ticks*vx + sp*sy
			wantY := spawn.Y + ticks*vy + 0.5 - cp
			wantZ := spawn.Z + ticks*vz + sp*cy

			c.Attack(spawn.EntityID)
			var ink []servertest.ParticleTail
			squirted := false
			c.SettleAndCollect(func(packetID int32, data []byte) {
				r := protocol.NewReader(data)
				switch packetID {
				case protocol.IDPlaySoundEffect:
					sound := r.ReadVarInt()
					name, _ := servertest.SoundEventName(sound - 1)
					if sound == 0 {
						name = r.ReadString(32767)
					}
					if name == tc.squirt {
						squirted = true
						if got := r.ReadVarInt(); got != protocol.SoundCategoryNeutral {
							t.Errorf("squirt category = %d, want neutral", got)
						}
					}
				case protocol.IDPlayLevelParticles:
					if r.ReadVarInt() == tc.ink {
						ink = append(ink, servertest.ReadParticleTail(t, r))
						if r.Err() != nil || r.Remaining() != 0 {
							t.Errorf("ink packet has %d bytes left, decode error %v", r.Remaining(), r.Err())
						}
					}
				}
			})
			if !squirted {
				t.Error("punch made no squirt sound")
			}
			if len(ink) != 30 {
				t.Fatalf("punch sent %d ink packets, want 30 single particles with individual velocities", len(ink))
			}
			directions := make(map[[3]float32]struct{})
			const tolerance = 0.0005
			for i, p := range ink {
				if p.Count != 0 || p.Speed != 0.1 || p.LongDistance || p.AlwaysShow {
					t.Errorf("ink packet %d has count %d, speed %g and flags %v/%v, want 0, 0.1 and false/false",
						i, p.Count, p.Speed, p.LongDistance, p.AlwaysShow)
				}
				if math.Abs(p.X-wantX) > tolerance || math.Abs(p.Y-wantY) > tolerance || math.Abs(p.Z-wantZ) > tolerance {
					t.Errorf("ink origin %d = (%g,%g,%g), want (%g,%g,%g)", i, p.X, p.Y, p.Z, wantX, wantY, wantZ)
				}
				// Undo the yaw and pitch to check the plume in body space.
				dx, dy, dz := float64(p.DX), float64(p.DY), float64(p.DZ)
				x := dx*cy - dz*sy
				z := dz*cy + dx*sy
				scale := -dy*cp + z*sp
				if scale < minScale-tolerance || scale > minScale+2+tolerance ||
					math.Abs(x) > 0.3*scale+tolerance || math.Abs(z*cp+dy*sp) > 0.3*scale+tolerance {
					t.Errorf("ink direction %d = (%g,%g,%g), outside the rotated spread", i, dx, dy, dz)
				}
				directions[[3]float32{p.DX, p.DY, p.DZ}] = struct{}{}
			}
			if len(directions) != len(ink) {
				t.Errorf("got %d distinct ink velocities for %d particles", len(directions), len(ink))
			}
		})
	}
}

func TestSquidFleesWhenHurt(t *testing.T) {
	t.Parallel()
	for _, kind := range []registry.EntityType{registry.EntityTypeSquid, registry.EntityTypeGlowSquid} {
		t.Run(kind.Name(), func(t *testing.T) {
			srv, c := squidTests(t)
			// Keep the flee vector in the water and prevent the punch from moving the squid.
			c.MoveToGround(pondCentreX, pondY, pondNorth, false)
			squid := summonSquidSpawn(t, c, kind.Name(), int32(kind), pondCentreX, pondNorth-2,
				`{attributes:[{id:"minecraft:knockback_resistance",base:1d}]}`)

			c.Attack(squid.EntityID)
			c.Settle()

			// Check while the attacker is remembered, before the far wall can turn the squid.
			for range 100 {
				srv.TickMobs(1)
				for _, m := range srv.Mobs() {
					if m.ID == squid.EntityID && squid.Z-m.Z >= 1 && math.Abs(m.X-squid.X) <= 0.01 {
						return
					}
				}
			}
			t.Fatal("struck squid did not swim at least 1 block straight down the pond within 100 ticks")
		})
	}
}

func TestBeachedSquidMovesBeforeUpdatingVelocity(t *testing.T) {
	t.Parallel()
	const operator = "Observer"
	srv, c := servertest.Join(t, servertest.MobTestConfig(), operator, servertest.OpsListing(t, operator),
		func(s *server.Server) { servertest.FreezeUntilHeld(t, s) })
	servertest.HoldTicks(t, srv)

	type offset struct{ x, y float64 }
	cases := []struct {
		name string
		x, y float64
		tag  string
		want [2]offset
		id   int32
	}{
		{name: "slide", x: 8.5, y: 64, tag: "{NoAI:0b,Motion:[0.5d,0d,0d]}",
			want: [2]offset{{x: 0.5}, {x: 0.5}}},
		{name: "fall", x: 11.5, y: 69, tag: "{NoAI:0b,Motion:[0d,0d,0d]}",
			want: [2]offset{{}, {y: -0.0784}}},
		{name: "levitate", x: 14.5, y: 69,
			tag:  `{NoAI:0b,Motion:[0d,0.2d,0d],active_effects:[{id:"minecraft:levitation",amplifier:1b,duration:200}]}`,
			want: [2]offset{{y: 0.2}, {y: 0.298}}},
	}
	for i := range cases {
		tc := &cases[i]
		c.ChatCommand(fmt.Sprintf("summon minecraft:squid %g %g 0.5 %s", tc.x, tc.y, tc.tag))
		tc.id = c.AwaitSpawn(protocol.EntityTypeSquid).EntityID
	}
	for tick := range 2 {
		servertest.RunTicks(t, srv, 1)
		for _, tc := range cases {
			x, y, _, ok := srv.MobPos(tc.id)
			if !ok {
				t.Fatalf("%s: squid missing on tick %d", tc.name, tick+1)
			}
			dx, dy := x-tc.x, y-tc.y
			want := tc.want[tick]
			if math.Abs(dx-want.x) > 0.01 || math.Abs(dy-want.y) > 0.0001 {
				t.Errorf("%s tick %d: displacement (X, Y) = (%.4f, %.4f), want (%.4f, %.4f)",
					tc.name, tick+1, dx, dy, want.x, want.y)
			}
		}
	}
}

func TestSquidFallLanding(t *testing.T) {
	t.Parallel()
	for _, kind := range []registry.EntityType{registry.EntityTypeSquid, registry.EntityTypeGlowSquid} {
		t.Run(kind.Name(), func(t *testing.T) {
			srv, c := squidTests(t)
			servertest.HoldTicks(t, srv)
			cases := []struct {
				block  string
				health float64
				id     int32
			}{
				{block: "water", health: 10},
				{block: "cobweb", health: 10},
				{block: "sweet_berry_bush[age=3]", health: 10},
				{block: "stone", health: 2},
				{block: "hay_block", health: 9},
			}
			for i := range cases {
				tc := &cases[i]
				x := 2 + i*3
				if tc.block != "stone" {
					c.ChatCommand(fmt.Sprintf("setblock %d 63 0 %s", x, tc.block))
					servertest.AwaitCommandFeedback(t, c, "commands.setblock.success", strconv.Itoa(x), "63", "0")
				}
				c.ChatCommand(fmt.Sprintf(`summon %s %d.5 75 0.5 {PersistenceRequired:1b,attributes:[{id:"minecraft:movement_speed",base:0d}]}`, kind.Name(), x))
				tc.id = c.ExpectMobSpawn(int32(kind)).EntityID
			}
			servertest.RunTicks(t, srv, 80)
			for _, tc := range cases {
				if health, ok := srv.MobHealth(tc.id); !ok || health != tc.health {
					t.Errorf("health after falling onto %s = %v (present %v), want %v", tc.block, health, ok, tc.health)
				}
			}
		})
	}
}

func TestSquidStalagmiteLanding(t *testing.T) {
	t.Parallel()
	srv, c := squidTests(t)
	servertest.HoldTicks(t, srv)
	c.ChatCommand("setblock 8 64 0 pointed_dripstone[vertical_direction=up,thickness=tip]")
	servertest.AwaitCommandFeedback(t, c, "commands.setblock.success", "8", "64", "0")
	c.ChatCommand(`summon squid 8.5 69.5 0.5 {PersistenceRequired:1b}`)
	spawn := c.AwaitSpawn(protocol.EntityTypeSquid)

	packet := c.ExpectWithinTicks(srv, 32, protocol.IDPlayDamageEvent)
	r := protocol.NewReader(packet)
	if got := r.ReadVarInt(); got != spawn.EntityID {
		t.Errorf("damaged entity = %d, want squid %d", got, spawn.EntityID)
	}
	if got := registry.DamageType(r.ReadVarInt() + 1); got != registry.DamageTypeStalagmite {
		t.Errorf("landing damage type = %v, want stalagmite", got)
	}
}

func expectSquidData(t *testing.T, c *servertest.Client, squid servertest.SpawnedMob, path, value string) {
	t.Helper()
	c.ChatCommand("data get entity " + squid.Uuid.String() + " " + path)
	servertest.AwaitCommandFeedbackText(t, c, "commands.data.entity.query",
		squidDisplay(squid), servertest.NBTArg(value))
}

func squidDisplay(squid servertest.SpawnedMob) protocol.Text {
	kind := registry.EntityType(squid.TypeID).Name()
	return servertest.EntityDisplayComponent(kind, "entity."+strings.Replace(kind, ":", ".", 1), squid.Uuid)
}

func expectSquidDamage(t *testing.T, c *servertest.Client, srv *server.Server, squid int32, damageType registry.DamageType) {
	t.Helper()
	if !c.ReadTicks(srv, 5, func(id int32, data []byte) bool {
		if id != protocol.IDPlayDamageEvent {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != squid {
			return false
		}
		if got := registry.DamageType(r.ReadVarInt() + 1); got != damageType || r.Err() != nil {
			t.Errorf("damage type = %v, want %v (read error %v)", got, damageType, r.Err())
		}
		return true
	}) {
		t.Fatalf("no damage event for squid %d within 5 ticks", squid)
	}
}

func TestSquidHurtWithoutAttackerRefuses(t *testing.T) {
	t.Parallel()
	srv, c := squidTests(t)
	servertest.HoldTicks(t, srv)

	squid := summonSquidSpawn(t, c, "minecraft:squid", protocol.EntityTypeSquid, pondCentreX, pondNorth, `{NoAI:1b,PersistenceRequired:1b}`)
	damage := "damage " + squid.Uuid.String() + " 1"
	c.ChatCommand(damage)
	servertest.AwaitCommandError(t, c, "commands.damage.invulnerable")
	expectSquidData(t, c, squid, "Health", "9.0f")

	servertest.RunTicks(t, srv, 10)
	c.Attack(squid.EntityID)
	c.Settle()
	servertest.RunTicks(t, srv, 10)
	c.ChatCommand(damage)
	servertest.AwaitCommandFeedbackText(t, c, "commands.damage.success", protocol.Text{Text: "1.0"}, squidDisplay(squid))

	servertest.RunTicks(t, srv, 91)
	c.ChatCommand(damage)
	servertest.AwaitCommandError(t, c, "commands.damage.invulnerable")

	servertest.RunTicks(t, srv, 10)
	c.ChatCommand(`summon cow 8.5 64 -6.5 {NoAI:1b}`)
	servertest.AwaitSummonFeedback(t, c, "minecraft:cow", "entity.minecraft.cow")
	cow := c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.ChatCommand(damage + " generic by " + cow.Uuid.String())
	servertest.AwaitCommandFeedbackText(t, c, "commands.damage.success", protocol.Text{Text: "1.0"}, squidDisplay(squid))

	c.ChatCommand("kill " + cow.Uuid.String())
	servertest.AwaitCommandFeedbackText(t, c, "commands.kill.success.single",
		servertest.EntityDisplayComponent("minecraft:cow", "entity.minecraft.cow", cow.Uuid))
	servertest.RunTicks(t, srv, 24)
	c.ChatCommand(damage)
	servertest.AwaitCommandError(t, c, "commands.damage.invulnerable")
	expectSquidData(t, c, squid, "Health", "4.0f")
}

func TestGlowSquidDarkTicksRequireAttacker(t *testing.T) {
	t.Parallel()
	srv, c := squidTests(t)
	servertest.HoldTicks(t, srv)

	squid := summonSquidSpawn(t, c, "minecraft:glow_squid", protocol.EntityTypeGlowSquid, pondCentreX, pondNorth, `{NoAI:1b,PersistenceRequired:1b}`)
	c.ChatCommand("damage " + squid.Uuid.String() + " 1")
	servertest.AwaitCommandError(t, c, "commands.damage.invulnerable")
	expectSquidData(t, c, squid, "DarkTicksRemaining", "0")

	servertest.RunTicks(t, srv, 10)
	c.Attack(squid.EntityID)
	c.Settle()
	expectSquidData(t, c, squid, "DarkTicksRemaining", "100")
}

func TestOwnerlessArrowDeflectsOffFreshSquid(t *testing.T) {
	t.Parallel()
	srv, c := squidTests(t)
	servertest.HoldTicks(t, srv)

	squid := summonSquidSpawn(t, c, "minecraft:squid", protocol.EntityTypeSquid, pondCentreX, pondNorth, `{NoAI:1b,PersistenceRequired:1b}`)
	c.ChatCommand(`summon arrow 8.5 62.4 -6.0 {Motion:[0d,0d,1.0d],NoGravity:1b}`)
	servertest.AwaitSummonFeedback(t, c, "minecraft:arrow", "entity.minecraft.arrow")
	c.Settle()

	expectSquidDamage(t, c, srv, squid.EntityID, registry.DamageTypeArrow)
	expectSquidData(t, c, squid, "Health", "8.0f")

	c.ChatCommand("data get entity @e[type=arrow,limit=1] Motion[2]")
	msg, ok := protocol.ReadText(protocol.NewReader(c.ExpectPlay(protocol.IDPlaySystemChat)))
	if !ok || msg.Translate != "commands.data.entity.query" || len(msg.With) != 2 {
		t.Fatalf("/data get arrow Motion[2] returned %+v", msg)
	}
	motion := msg.With[1].Plain()
	number, double := strings.CutSuffix(motion, "d")
	z, err := strconv.ParseFloat(number, 64)
	if !double || err != nil || math.IsNaN(z) || math.IsInf(z, 0) || z >= 0 {
		t.Errorf("arrow Motion[2] = %q, want a finite negative double", motion)
	}
}

func TestLightningHurtsFreshSquid(t *testing.T) {
	t.Parallel()
	srv, c := squidTests(t)
	servertest.HoldTicks(t, srv)

	squid := summonSquidSpawn(t, c, "minecraft:squid", protocol.EntityTypeSquid, pondCentreX, pondNorth, `{NoAI:1b,PersistenceRequired:1b}`)
	c.ChatCommand(fmt.Sprintf("summon lightning_bolt %g %d %g", pondCentreX, pondY, pondNorth))
	servertest.AwaitSummonFeedback(t, c, "minecraft:lightning_bolt", "entity.minecraft.lightning_bolt")

	expectSquidDamage(t, c, srv, squid.EntityID, registry.DamageTypeLightningBolt)
	expectSquidData(t, c, squid, "Health", "5.0f")
}

func TestPlayerOwnedTNTHurtDarkensGlowSquid(t *testing.T) {
	t.Parallel()
	srv, c := squidTests(t)
	servertest.HoldTicks(t, srv)

	squid := summonSquidSpawn(t, c, "minecraft:glow_squid", protocol.EntityTypeGlowSquid, pondCentreX, pondNorth, `{NoAI:1b,PersistenceRequired:1b}`)
	if id := srv.SpawnPlayerTNT("Striker", pondCentreX, pondY, pondNorth-7, 1); id == 0 {
		t.Fatal("player-owned TNT did not spawn")
	}
	c.Settle()
	servertest.RunTicks(t, srv, 1)
	expectSquidData(t, c, squid, "DarkTicksRemaining", "100")
}

func TestLivingLlamaSpitOwnerDarkensGlowSquid(t *testing.T) {
	t.Parallel()
	srv, c := squidTests(t)
	servertest.HoldTicks(t, srv)

	c.ChatCommand(`summon glow_squid 8.5 64 -4.5 {NoAI:1b,NoGravity:1b,PersistenceRequired:1b}`)
	servertest.AwaitSummonFeedback(t, c, "minecraft:glow_squid", "entity.minecraft.glow_squid")
	squid := c.ExpectMobSpawn(protocol.EntityTypeGlowSquid)
	c.ChatCommand(`summon mannequin 1.5 64 -2.5 {UUID:[I;0,0,0,8],immovable:1b}`)
	servertest.AwaitSummonFeedback(t, c, "minecraft:mannequin", "entity.minecraft.mannequin")
	c.ChatCommand(`summon llama_spit 8.5 65.5 -4.5 {Owner:[I;0,0,0,8],Motion:[0.0,-1.0,0.0]}`)
	servertest.AwaitSummonFeedback(t, c, "minecraft:llama_spit", "entity.minecraft.llama_spit")
	servertest.RunTicks(t, srv, 1)
	if health, ok := srv.MobHealth(squid.EntityID); !ok || health != 9 {
		t.Fatalf("glow squid health after llama spit = %v (present %v), want 9", health, ok)
	}
	expectSquidData(t, c, squid, "DarkTicksRemaining", "100")
}
