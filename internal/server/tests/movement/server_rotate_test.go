package movement

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
)

// expectPlayerRotation reads until a Player Rotation arrives or the timeout
// runs out, and returns its yaw, pitch and the two relative flags.
func expectPlayerRotation(t *testing.T, c *servertest.Client) (yaw, pitch float32, relYaw, relPitch bool) {
	t.Helper()
	data, ok := servertest.ReadUntil(t, c, servertest.ExpectTimeout, protocol.IDPlayPlayerRotation)
	if !ok {
		t.Fatal("no player rotation arrived")
	}
	r := protocol.NewReader(data)
	y, relY, p, relP := r.ReadF32(), r.ReadBool(), r.ReadF32(), r.ReadBool()
	return y, p, relY, relP
}

// TestRotateTurnsTheRunner checks the plain form of /rotate: the player's
// client is told the new angles outright, and the feedback names the target
// as vanilla words it.
func TestRotateTurnsTheRunner(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	// /rotate is a gamemaster's command, so the runner is listed as an
	// operator.
	_, c := servertest.Dial(t, cfg, servertest.OpsListing(t, "Testificate"))
	c.Login("Testificate")
	c.Configure()
	c.SpawnedAt()
	c.SkipJoin()

	c.ChatCommand("rotate @s 90 0")
	servertest.AwaitCommandFeedbackText(t, c, "commands.rotate.success", servertest.PlayerDisplayComponent("Testificate"))
	if yaw, pitch, relYaw, relPitch := expectPlayerRotation(t, c); yaw != 90 || pitch != 0 || relYaw || relPitch {
		t.Errorf("rotation = %v %v rel=%v/%v, want 90 0 absolute", yaw, pitch, relYaw, relPitch)
	}
	c.Settle()

	// Relative angles turn from where the player is now.
	c.ChatCommand("rotate @s ~-90 ~10")
	if yaw, pitch, _, _ := expectPlayerRotation(t, c); yaw != 0 || pitch != 10 {
		t.Errorf("relative rotation = %v %v, want 0 10", yaw, pitch)
	}
	c.Settle()

	// The pitch clamps where the yaw wraps.
	c.ChatCommand("rotate @s 0 200")
	if _, pitch, _, _ := expectPlayerRotation(t, c); pitch != 90 {
		t.Errorf("pitch 200 = %v, want 90", pitch)
	}
	c.Disconnect()
}

// rotateZombieUUID is the identity TestRotateFacingAnchors summons its zombie
// under.
var rotateZombieUUID = uuid.UUID{0, 0, 0, 1, 0, 0, 0, 2, 0, 0, 0, 3, 0, 0, 0, 4}

// TestRotateMobTellsEveryWatcher checks that each player watching a rotated mob
// is sent both the Entity Rotation and the Head Rotation.
func TestRotateMobTellsEveryWatcher(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	_, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Testificate"))
	a, b := connect(), connect()
	for i, c := range []*servertest.Client{a, b} {
		c.Login([]string{"Testificate", "Watcher"}[i])
		c.Configure()
		c.SpawnedAt()
		c.SkipJoin()
	}

	a.ChatCommand("summon minecraft:zombie 3.5 64 0.5 {NoAI:1b,UUID:[I;1,2,3,4]}")
	a.Settle()
	b.Settle()
	a.ChatCommand("rotate @e[type=minecraft:zombie,limit=1] 90 0")
	servertest.AwaitCommandFeedbackText(t, a, "commands.rotate.success", servertest.EntityDisplayComponent("minecraft:zombie", "entity.minecraft.zombie", rotateZombieUUID))

	// 90 degrees is 64 in the byte angle the packets carry.
	const wantAngle = 64
	for name, c := range map[string]*servertest.Client{"first": a, "second": b} {
		rotYaw, headYaw := -1, -1
		c.SettleAndCollect(func(id int32, data []byte) {
			r := protocol.NewReader(data)
			switch id {
			case protocol.IDPlayEntityRotation:
				r.ReadVarInt()
				r.ReadBool() // onGround
				rotYaw = int(r.ReadU8())
			case protocol.IDPlayHeadRotation:
				r.ReadVarInt()
				headYaw = int(r.ReadU8())
			}
		})
		if rotYaw != wantAngle || headYaw != wantAngle {
			t.Errorf("%s watcher got entity yaw %d, head yaw %d, want both %d", name, rotYaw, headYaw, wantAngle)
		}
	}

	// Facing on a non-player turns the mob in place and tells watchers (east = -90° = byte 192).
	a.ChatCommand("rotate @e[type=minecraft:zombie,limit=1] facing 13.5 64 0.5")
	servertest.AwaitCommandFeedbackText(t, a, "commands.rotate.success", servertest.EntityDisplayComponent("minecraft:zombie", "entity.minecraft.zombie", rotateZombieUUID))
	const wantEast = 192
	for name, c := range map[string]*servertest.Client{"first": a, "second": b} {
		rotYaw, headYaw := -1, -1
		c.SettleAndCollect(func(id int32, data []byte) {
			r := protocol.NewReader(data)
			switch id {
			case protocol.IDPlayEntityRotation:
				r.ReadVarInt()
				r.ReadBool() // onGround
				rotYaw = int(r.ReadU8())
			case protocol.IDPlayHeadRotation:
				r.ReadVarInt()
				headYaw = int(r.ReadU8())
			}
		})
		if rotYaw != wantEast || headYaw != wantEast {
			t.Errorf("%s watcher after facing east got entity yaw %d, head yaw %d, want both %d", name, rotYaw, headYaw, wantEast)
		}
	}
}

// collectRotateLookAt settles the client after a /rotate facing command and
// returns the single Player Look At it received, failing if any Player
// Rotation arrived instead.
func collectRotateLookAt(t *testing.T, c *servertest.Client) servertest.LookAtView {
	t.Helper()
	var (
		got     servertest.LookAtView
		lookAtN int
		rotN    int
	)
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayLookAt:
			lookAtN++
			r := protocol.NewReader(data)
			v := servertest.LookAtView{FromEyes: r.ReadVarInt() == 1, X: r.ReadF64(), Y: r.ReadF64(), Z: r.ReadF64()}
			if r.ReadBool() {
				v.Entity = r.ReadVarInt()
				v.ToEyes = r.ReadVarInt() == 1
			}
			if err := r.Err(); err != nil {
				t.Fatalf("player look at: %v", err)
			}
			got = v
		case protocol.IDPlayPlayerRotation:
			rotN++
		}
	})
	if rotN != 0 {
		t.Errorf("got %d Player Rotation packet(s), want 0 for /rotate facing", rotN)
	}
	if lookAtN != 1 {
		t.Fatalf("got %d Player Look At packet(s), want 1", lookAtN)
	}
	return got
}

// TestRotateFacingSendsPlayerLookAt checks that both forms of /rotate ...
// facing on a player send Player Look At rather than Player Rotation, carrying
// the source anchor and, in the entity form, the target entity ID and anchor.
// vanilla: RotateCommand.rotate, LookAt.perform, ServerPlayer.lookAt
func TestRotateFacingSendsPlayerLookAt(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	_, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Mover"))
	mover := connect().Join("Mover")
	helper := connect().Join("Helper")
	helperID := mover.ExpectPlayerAdded("Helper")
	mover.Settle()

	// Position form, default feet anchor; integer block coords centre X/Z.
	mover.ChatCommand("rotate @s facing 0 64 0")
	got := collectRotateLookAt(t, mover)
	if got.FromEyes || got.Entity != 0 || got.X != 0.5 || got.Y != 64 || got.Z != 0.5 {
		t.Errorf("facing 0 64 0 = %+v, want feet position (0.5, 64, 0.5)", got)
	}

	// Position form with eyes source anchor.
	mover.ChatCommand("execute anchored eyes run rotate @s facing 10.5 70 -5.5")
	got = collectRotateLookAt(t, mover)
	if !got.FromEyes || got.Entity != 0 || got.X != 10.5 || got.Y != 70 || got.Z != -5.5 {
		t.Errorf("anchored eyes facing 10.5 70 -5.5 = %+v, want eyes position (10.5, 70, -5.5)", got)
	}

	// Place Helper at a known spot so the entity form's fallback coordinates
	// can be checked alongside the entity ID and both anchors.
	mover.ChatCommand("tp Helper 5.5 64 0.5")
	servertest.ExpectTeleport(t, helper)
	mover.Settle()

	// Entity form across all four (source anchor, target anchor) combinations.
	for _, tc := range []struct {
		cmd      string
		fromEyes bool
		toEyes   bool
		wantY    float64
	}{
		{"rotate @s facing entity Helper", false, false, 64},
		{"rotate @s facing entity Helper feet", false, false, 64},
		{"rotate @s facing entity Helper eyes", false, true, 65.62},
		{"execute anchored eyes run rotate @s facing entity Helper feet", true, false, 64},
		{"execute anchored eyes run rotate @s facing entity Helper eyes", true, true, 65.62},
	} {
		mover.ChatCommand(tc.cmd)
		got = collectRotateLookAt(t, mover)
		if got.FromEyes != tc.fromEyes || got.Entity != helperID || got.ToEyes != tc.toEyes ||
			got.X != 5.5 || got.Y != tc.wantY || got.Z != 0.5 {
			t.Errorf("%q = %+v, want {FromEyes:%v X:5.5 Y:%v Z:0.5 Entity:%d ToEyes:%v}",
				tc.cmd, got, tc.fromEyes, tc.wantY, helperID, tc.toEyes)
		}
	}

	// Relative rotation after a facing turn uses the server's updated angles.
	mover.ChatCommand("tp @s 0.5 64 0.5 0 0")
	servertest.ExpectTeleport(t, mover)
	mover.Settle()
	mover.ChatCommand("rotate @s facing 10.5 64 0.5")
	got = collectRotateLookAt(t, mover)
	if got.FromEyes || got.Entity != 0 || got.X != 10.5 || got.Y != 64 || got.Z != 0.5 {
		t.Errorf("facing east = %+v, want feet (10.5, 64, 0.5)", got)
	}
	mover.ChatCommand("rotate @s ~0 ~0")
	if yaw, pitch, _, _ := expectPlayerRotation(t, mover); yaw != -90 || pitch != 0 {
		t.Errorf("after facing east, relative ~0 ~0 = (%v, %v), want (-90, 0)", yaw, pitch)
	}

	helper.Disconnect()
	mover.Disconnect()
}
