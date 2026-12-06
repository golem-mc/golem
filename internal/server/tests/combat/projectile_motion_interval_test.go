package combat

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestFallingBodiesSendMotionOncePerUpdateInterval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		spawn func(*server.Server) int32
		max   int
	}{
		{"arrow", func(s *server.Server) int32 { return s.ShootArrow(2.5, 70, 0.5, 0.3, 1.5, 0) }, 4},
		{"tnt", func(s *server.Server) int32 { return s.SpawnTNT(2.5, 90, 0.5, 80) }, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.BowTestConfig(), "Player", func(s *server.Server) {
				servertest.FreezeUntilHeld(t, s)
			})
			servertest.HoldTicks(t, srv)
			id := tc.spawn(srv)
			servertest.RunTicks(t, srv, 40)
			motions := 0
			c.ReadTicks(srv, 0, func(packet int32, data []byte) bool {
				if packet == protocol.IDPlaySetEntityMotion && protocol.NewReader(data).ReadVarInt() == id {
					motions++
				}
				return false
			})
			if motions == 0 || motions > tc.max {
				t.Errorf("%d motion packets in 40 ticks, want 1 to %d", motions, tc.max)
			}
		})
	}
}
