package entities

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// rconData reads the first matching entity's numeric NBT path through /data get.
func rconData(t *testing.T, srv *server.Server, selector, path string) float64 {
	t.Helper()
	out := srv.RunRconLine("data get entity " + selector + " " + path)
	if len(out) != 1 || len(out[0].With) != 2 {
		t.Fatalf("no %s for %s: %v", path, selector, out)
	}
	v, err := strconv.ParseFloat(strings.TrimRight(out[0].With[1].Plain(), "df"), 64)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// vanilla: BigDripleafBlock.entityInside, canEntityTilt
func TestMannequinTiltsBigDripleaf(t *testing.T) {
	t.Parallel()
	srv, _ := joinMannequinOp(t, "Tilter")
	unstable := servertest.MustState(t, "minecraft:big_dripleaf", map[string]string{"facing": "north", "tilt": "unstable", "waterlogged": "false"})
	srv.RunRconLine("fill 0 -61 3 6 -50 8 air")
	srv.RunRconLine("setblock 2 -61 5 clay")
	srv.RunRconLine("setblock 2 -60 5 big_dripleaf[facing=north]")
	srv.RunRconLine("summon mannequin 2.5 -58.8 5.5")
	servertest.RunTicks(t, srv, 5)
	if got := srv.BlockAt(2, -60, 5); got != unstable {
		t.Errorf("the leaf under the mannequin is state %d after 5 ticks, want tilt=unstable %d", got, unstable)
	}
	servertest.RunTicks(t, srv, 35)
	if y := rconData(t, srv, "@e[type=mannequin,limit=1]", "Pos[1]"); y >= -59.5 {
		t.Errorf("mannequin y = %v after 40 ticks, want it dropped through below -59.5", y)
	}
}

// honeySeed makes the mannequins' slide effects reproducible.
const honeySeed = 1

// honeyLane is one honey wall of TestHoneyWallsSlideOrbsFallingBlocksAndMannequins and the body
// sliding down it.
type honeyLane struct {
	name, summon, tag string
	z                 int
	// drop is how far the body is below its start after 10 ticks.
	drop float64
	// effects: whether the slide's sound and particle event are owed.
	effects bool
	silent  bool
	id      int32
	motions int
	events  int
	sounds  int
}

// vanilla: HoneyBlock.entityInside, isSlidingDown, doSlideMovement,
// maybeDoSlideEffects (living entities only), ServerEntity.sendChanges
func TestHoneyWallsSlideOrbsFallingBlocksAndMannequins(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "Slider")
	srv.SetLevelSeed(honeySeed)
	lanes := []*honeyLane{
		{name: "orb", summon: "experience_orb", tag: "{Motion:[0.2d,0.0d,0.0d]}", z: 4, drop: 1.283},
		{name: "falling_block", summon: "falling_block", tag: `{Motion:[0.2d,0.0d,0.0d],BlockState:{Name:"minecraft:white_concrete_powder"},Time:1}`, z: 6, drop: 1.408},
		{name: "mannequin", summon: "mannequin", tag: "{Motion:[0.2d,0.0d,0.0d]}", z: 8, drop: 1.125, effects: true},
		{name: "silent_mannequin", summon: "mannequin", tag: "{Motion:[0.2d,0.0d,0.0d],Silent:1b}", z: 10, drop: 1.125, effects: true, silent: true},
	}
	srv.RunRconLine("fill 0 -61 0 6 -15 14 air")
	srv.RunRconLine("gamemode spectator Slider")
	srv.RunRconLine("tp Slider 0.5 -30 0.5")
	for _, l := range lanes {
		z := strconv.Itoa(l.z)
		srv.RunRconLine("fill 3 -60 " + z + " 3 -21 " + z + " honey_block")
		srv.RunRconLine("summon " + l.summon + " 2.5 -30.0 " + z + ".5 " + l.tag)
	}
	slide := soundID(t, "minecraft:block.honey_block.slide")
	byID := map[int32]*honeyLane{}
	var slideMotion, slideMove bool
	read := func(n int, fallingGate bool) {
		t.Helper()
		c.ReadTicks(srv, n, func(id int32, data []byte) bool {
			r := protocol.NewReader(data)
			switch id {
			case protocol.IDPlaySpawnEntity:
				eid := r.ReadVarInt()
				r.ReadUUID()
				typ := r.ReadVarInt()
				r.ReadF64()
				r.ReadF64()
				z := r.ReadF64()
				for _, l := range lanes {
					want := map[string]int32{"experience_orb": protocol.EntityTypeExperienceOrb, "falling_block": protocol.EntityTypeFallingBlock}[l.summon]
					if l.summon == "mannequin" {
						want = protocol.EntityTypeMannequin
					}
					if typ == want && int(z) == l.z {
						l.id = eid
						byID[eid] = l
					}
				}
			case protocol.IDPlaySetEntityMotion:
				if l := byID[r.ReadVarInt()]; l != nil {
					l.motions++
					if fallingGate && l.summon == "falling_block" {
						vx, vy, vz := r.ReadLpVec3()
						if vx != 0 || math.Abs(vy+0.125) > 0.001 || vz != 0 {
							t.Errorf("falling block slide motion = (%v, %v, %v), want (0, about -0.125, 0)", vx, vy, vz)
						}
						slideMotion = true
					}
				}
			case protocol.IDPlayTeleportEntity, protocol.IDPlayEntityPosition, protocol.IDPlayEntityPositionRot:
				if l := byID[r.ReadVarInt()]; fallingGate && l != nil && l.summon == "falling_block" {
					if !slideMotion {
						t.Error("falling block position correction came before the slide motion")
					}
					slideMove = true
				}
			case protocol.IDPlayEntityEvent:
				if l := byID[r.ReadI32()]; l != nil && r.ReadU8() == protocol.EntityEventHoneySlideParticles {
					l.events++
				}
			case protocol.IDPlaySoundEffect:
				if s := servertest.DecodePlaySoundEffect(t, data); s.RegistryID == slide {
					for _, l := range lanes {
						if s.Z >= int32(8*l.z) && s.Z < int32(8*(l.z+1)) {
							l.sounds++
						}
					}
				}
			}
			return false
		})
	}
	read(10, false)
	for _, l := range lanes {
		if l.id == 0 {
			t.Fatalf("%s: no spawn packet for the watcher", l.name)
		}
		sel := "@e[type=" + l.summon + ",limit=1,sort=nearest,x=2.5,y=-30,z=" + strconv.Itoa(l.z) + ".5,distance=..1.9]"
		if y, want := rconData(t, srv, sel, "Pos[1]"), -30.0-l.drop; y-want > 0.05 || want-y > 0.05 {
			t.Errorf("%s: y after 10 ticks = %v, want %v", l.name, y, want)
		}
		if l.summon != "falling_block" && l.motions == 0 {
			t.Errorf("%s: the watcher was sent no Set Entity Motion while it slid", l.name)
		}
	}
	// The falling block's next update is its 21st tracking pass.
	// vanilla: EntityTypes.FALLING_BLOCK updateInterval 20
	read(10, false)
	read(1, true)
	if !slideMotion || !slideMove {
		t.Errorf("falling block tracking pass 21: motion sent = %v, position correction sent = %v, want both", slideMotion, slideMove)
	}
	read(1, false)
	for _, l := range lanes {
		switch {
		case !l.effects && (l.events != 0 || l.sounds != 0):
			t.Errorf("%s: %d particle events and %d sounds, want none for a body vanilla gives no slide effects", l.name, l.events, l.sounds)
		case l.effects && l.events == 0:
			t.Errorf("%s: no honey slide particle event reached its watcher in 22 ticks", l.name)
		case l.effects && !l.silent && l.sounds == 0:
			t.Errorf("%s: no slide sound in 22 ticks", l.name)
		case l.silent && l.sounds != 0:
			t.Errorf("%s: %d slide sounds from a Silent mannequin", l.name, l.sounds)
		}
	}
}

// vanilla: FallingBlockEntity.getRequiresPrecisePosition, ServerEntity.sendChanges
func TestFallingBlockWallCollisionSendsAbsoluteSyncAfterMotion(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "WallWatcher")
	srv.RunRconLine("fill 0 -33 0 6 -27 8 air")
	srv.RunRconLine("gamemode spectator WallWatcher")
	srv.RunRconLine("tp WallWatcher 0.5 -30 0.5")
	srv.RunRconLine("setblock 3 -30 5 stone")
	srv.RunRconLine(`summon falling_block 2.0 -30 5.5 {NoGravity:1b,Motion:[0.031d,0.0d,0.0d],BlockState:{Name:"minecraft:sand"},Time:1}`)
	spawn := c.AwaitFallingSpawn()

	c.ExpectNoneWithinTicks(srv, 20, func(packet int32, data []byte) bool {
		return packet == protocol.IDPlaySetEntityMotion && protocol.NewReader(data).ReadVarInt() == spawn.EntityID
	})
	// Physics tick 20 hits the wall, so the next tracking pass sends the stop and an absolute sync.
	var stopped, synced bool
	c.ReadTicks(srv, 1, func(packet int32, data []byte) bool {
		r := protocol.NewReader(data)
		switch packet {
		case protocol.IDPlaySetEntityMotion:
			if r.ReadVarInt() == spawn.EntityID {
				if vx, vy, vz := r.ReadLpVec3(); vx != 0 || vy != 0 || vz != 0 {
					t.Errorf("motion at the wall = (%v, %v, %v), want zero", vx, vy, vz)
				}
				stopped = true
			}
		case protocol.IDPlayTeleportEntity:
			if sync := servertest.ParseEntityPositionSync(data); sync.ID == spawn.EntityID {
				if !stopped {
					t.Error("absolute sync came before the stop motion")
				}
				if math.Abs(sync.X-2.51) > 0.001 || sync.Y != spawn.Y || sync.Z != spawn.Z || sync.OnGround {
					t.Errorf("absolute sync at wall = %+v, want airborne at (2.51, %v, %v)", sync, spawn.Y, spawn.Z)
				}
				synced = true
			}
		}
		return false
	})
	if !stopped || !synced {
		t.Errorf("tracking pass 21: stop motion sent = %v, absolute sync sent = %v, want both", stopped, synced)
	}
}

// vanilla: Entity.checkInsideBlocks, HoneyBlock.entityInside
func TestMannequinHoneyContactIsSwept(t *testing.T) {
	t.Parallel()
	srv, _ := joinMannequinOp(t, "Sweeper")
	srv.RunRconLine("fill 0 -61 0 6 -40 12 air")
	srv.RunRconLine("setblock 3 -56 5 honey_block")
	srv.RunRconLine("summon mannequin 2.75 -55.5 4.0 {Motion:[0.0d,-0.6d,1.3d]}")
	servertest.RunTicks(t, srv, 1)
	if vy := rconData(t, srv, "@e[type=mannequin,limit=1]", "Motion[1]"); vy < -0.13 || vy > -0.12 {
		t.Errorf("vertical speed after one tick = %v, want -0.1274 (slid past the honey block)", vy)
	}
}
