package movement

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
)

func readPlayerRotation(t *testing.T, data []byte) (yaw, pitch float32, relYaw, relPitch bool) {
	t.Helper()
	r := protocol.NewReader(data)
	y, relY, p, relP := r.ReadF32(), r.ReadBool(), r.ReadF32(), r.ReadBool()
	if err := r.Err(); err != nil {
		t.Fatalf("player rotation: %v", err)
	}
	return y, p, relY, relP
}

func TestRotateTurnsTheRunner(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Testificate", servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)

	c.ChatCommand("rotate @s 90 0")
	servertest.AwaitCommandFeedbackText(t, c, "commands.rotate.success", servertest.PlayerDisplayComponent("Testificate"))
	data := c.ExpectWithinTicks(srv, 0, protocol.IDPlayPlayerRotation)
	if yaw, pitch, relYaw, relPitch := readPlayerRotation(t, data); yaw != 90 || pitch != 0 || relYaw || relPitch {
		t.Errorf("rotation = %v %v rel=%v/%v, want 90 0 absolute", yaw, pitch, relYaw, relPitch)
	}

	c.ChatCommand("rotate @s ~-90 ~10")
	data = c.ExpectWithinTicks(srv, 0, protocol.IDPlayPlayerRotation)
	if yaw, pitch, relYaw, relPitch := readPlayerRotation(t, data); yaw != -90 || pitch != 10 || !relYaw || !relPitch {
		t.Errorf("relative rotation = %v %v rel=%v/%v, want -90 10 relative", yaw, pitch, relYaw, relPitch)
	}
	if pos := srv.PlayerPosition("Testificate"); pos.Yaw != 0 || pos.Pitch != 10 {
		t.Errorf("stored rotation = %v %v, want 0 10", pos.Yaw, pos.Pitch)
	}

	c.ChatCommand("rotate @s 0 200")
	data = c.ExpectWithinTicks(srv, 0, protocol.IDPlayPlayerRotation)
	if _, pitch, _, relative := readPlayerRotation(t, data); pitch != 200 || relative {
		t.Errorf("packet pitch = %v, relative = %v, want 200 absolute", pitch, relative)
	}
	if pitch := srv.PlayerPosition("Testificate").Pitch; pitch != 90 {
		t.Errorf("stored pitch = %v, want 90", pitch)
	}

	c.ChatCommand("execute rotated 100 20 run rotate @s ~10 5")
	data = c.ExpectWithinTicks(srv, 0, protocol.IDPlayPlayerRotation)
	if yaw, pitch, relYaw, relPitch := readPlayerRotation(t, data); yaw != 110 || pitch != 5 || !relYaw || relPitch {
		t.Errorf("mixed rotation = %v %v rel=%v/%v, want 110 5 rel=true/false", yaw, pitch, relYaw, relPitch)
	}
	if pos := srv.PlayerPosition("Testificate"); pos.Yaw != 110 || pos.Pitch != 5 {
		t.Errorf("stored mixed rotation = %v %v, want 110 5", pos.Yaw, pos.Pitch)
	}
	c.Disconnect()
}

var rotateZombieUUID = uuid.UUID{0, 0, 0, 1, 0, 0, 0, 2, 0, 0, 0, 3, 0, 0, 0, 4}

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
			got = servertest.ReadLookAt(t, data)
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

func TestRotateFacingSendsPlayerLookAt(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"
	cfg.ViewDistance = config.MinDistance
	cfg.SimulationDistance = config.MinDistance

	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Mover"))
	mover := connect().Join("Mover")
	helper := connect().Join("Helper")
	helperID := mover.ExpectPlayerAdded("Helper")

	mover.ChatCommand("tp Helper 5.5 64 0.5")
	servertest.ExpectTeleport(t, helper)
	mover.Settle()
	servertest.HoldTicks(t, srv)

	mover.ChatCommand("rotate @s facing 10 64 0")
	got := collectRotateLookAt(t, mover)
	if got.FromEyes || got.Entity != 0 || got.X != 10.5 || got.Y != 64 || got.Z != 0.5 {
		t.Errorf("facing 10 64 0 = %+v, want feet position (10.5, 64, 0.5)", got)
	}

	if pos := srv.PlayerPosition("Mover"); pos.Yaw != -90 || pos.Pitch != 0 {
		t.Errorf("after facing east, stored rotation = (%v, %v), want (-90, 0)", pos.Yaw, pos.Pitch)
	}

	mover.ChatCommand("execute anchored eyes run rotate @s facing 10.5 70 -5.5")
	got = collectRotateLookAt(t, mover)
	if !got.FromEyes || got.Entity != 0 || got.X != 10.5 || got.Y != 70 || got.Z != -5.5 {
		t.Errorf("anchored eyes facing 10.5 70 -5.5 = %+v, want eyes position (10.5, 70, -5.5)", got)
	}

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

	helper.Disconnect()
	mover.Disconnect()
}
