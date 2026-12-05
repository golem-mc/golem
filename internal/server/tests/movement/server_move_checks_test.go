package movement

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/registry"
)

func withMoveChecks(s *server.Server) { s.SetMoveChecks(true) }

func joinWithMoveChecks(t *testing.T, cfg *config.Config, name string, setup ...func(*server.Server)) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := servertest.Join(t, cfg, name, append([]func(*server.Server){withMoveChecks}, setup...)...)
	return srv, c
}

func expectNoTeleport(srv *server.Server, c *servertest.Client) {
	c.T.Helper()
	c.ReadTicks(srv, servertest.QuietTicks, func(id int32, _ []byte) bool {
		if id == protocol.IDPlaySyncPosition {
			c.T.Fatalf("step sent back to (%v, %v, %v), want it taken",
				c.LastTeleport.X, c.LastTeleport.Y, c.LastTeleport.Z)
		}
		return false
	})
}

func TestAMoveTooFarIsSentBack(t *testing.T) {
	_, c := joinWithMoveChecks(t, servertest.SurvivalTestConfig(), "Bolt")
	from := c.Pos()
	c.MoveTo(from.X+50, from.Y, from.Z, 90, 10)
	got := servertest.ExpectTeleport(t, c)
	if got.X != from.X || got.Y != from.Y || got.Z != from.Z {
		t.Fatalf("sent back to (%v, %v, %v), want where the body stood (%v, %v, %v)",
			got.X, got.Y, got.Z, from.X, from.Y, from.Z)
	}
	if got.Yaw != from.Yaw || got.Pitch != from.Pitch {
		t.Fatalf("sent back facing %v/%v, want %v/%v", got.Yaw, got.Pitch, from.Yaw, from.Pitch)
	}
}

func TestAMoveWithinTheBudgetIsTaken(t *testing.T) {
	srv, c := joinWithMoveChecks(t, servertest.SurvivalTestConfig(), "Stroll")
	from := c.Pos()
	c.MoveTo(from.X+6, from.Y, from.Z+6, 0, 0)
	expectNoTeleport(srv, c)
}

func TestAMoveIntoAWallIsSentBack(t *testing.T) {
	srv, c := joinWithMoveChecks(t, servertest.SurvivalTestConfig(), "Bump")
	from := c.Pos()
	srv.SetBlock(int32(from.X)+2, int32(from.Y), int32(from.Z), registry.MustState("minecraft:stone", nil))
	srv.SetBlock(int32(from.X)+2, int32(from.Y)+1, int32(from.Z), registry.MustState("minecraft:stone", nil))
	c.MoveTo(from.X+2, from.Y, from.Z, 0, 0)
	got := servertest.ExpectTeleport(t, c)
	if got.X != from.X {
		t.Fatalf("sent back to x=%v, want %v", got.X, from.X)
	}
}

func halfScale(t *testing.T, name string) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := joinWithMoveChecks(t, servertest.SurvivalTestConfig(), name, servertest.OpsListing(t, name))
	c.ChatCommand("attribute @s minecraft:scale base set 0.5")
	servertest.AwaitSystemChatSaying(t, c, "commands.attribute.base_value.set.success")
	return srv, c
}

func TestAStepAlongTheGroundIsTaken(t *testing.T) {
	srv, c := joinWithMoveChecks(t, servertest.SurvivalTestConfig(), "Walker")
	from := c.Pos()
	c.MoveTo(from.X+0.3, from.Y, from.Z+0.3, 0, 0)
	expectNoTeleport(srv, c)
}

func TestASpectatorMovesThroughTheGround(t *testing.T) {
	cfg := servertest.SurvivalTestConfig()
	cfg.GameMode = "spectator"
	srv, c := joinWithMoveChecks(t, cfg, "Ghost")
	from := c.Pos()
	c.MoveTo(from.X, from.Y-3, from.Z, 0, 0)
	expectNoTeleport(srv, c)
}

func afterTick(t *testing.T, srv *server.Server) {
	t.Helper()
	since := srv.TicksRun()
	servertest.WaitFor(t, srv, 600, func() bool { return srv.TicksRun() > since })
}

func TestAStepIntoALilyPadsOuterPixelIsTaken(t *testing.T) {
	srv, c := joinWithMoveChecks(t, servertest.SurvivalTestConfig(), "Padder")
	from := c.Pos()
	px := int32(math.Floor(from.X)) + 1
	srv.SetBlock(px, int32(from.Y), int32(from.Z), registry.MustState("minecraft:lily_pad", nil))
	c.MoveTo(float64(px)-0.25, from.Y, from.Z, 0, 0)
	expectNoTeleport(srv, c)
}
