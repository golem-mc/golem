package blocks

import (
	"sync/atomic"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestServerSideBreaksPostBlockDestroy(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		run  func(t *testing.T, srv *server.Server, c *servertest.Client)
	}{
		{"setblock destroy", func(t *testing.T, srv *server.Server, c *servertest.Client) {
			servertest.Setblock(t, c, 6, 65, 0, "glass")
			c.ChatCommand("setblock 6 65 0 air destroy")
		}},
		{"fill destroy", func(t *testing.T, srv *server.Server, c *servertest.Client) {
			servertest.Setblock(t, c, 6, 65, 0, "glass")
			c.ChatCommand("fill 6 65 0 6 65 0 air destroy")
		}},
		{"arrow on chorus flower", func(t *testing.T, srv *server.Server, c *servertest.Client) {
			servertest.Setblock(t, c, 6, 65, 0, "chorus_flower")
			srv.ShootArrow(8, 65.5, 0.5, -3, 0, 0)
		}},
		{"arrow on decorated pot", func(t *testing.T, srv *server.Server, c *servertest.Client) {
			servertest.Setblock(t, c, 6, 65, 0, "decorated_pot")
			srv.ShootArrow(8, 65.5, 0.5, -3, 0, 0)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := flameScene(t)
			var destroyed atomic.Int32
			srv.ObserveGameEvents(func(event string, _, _, _ float64) {
				if event == "minecraft:block_destroy" {
					destroyed.Add(1)
				}
			})
			tc.run(t, srv, c)
			c.Settle()
			servertest.DriveTargetTicks(srv, 8)
			if destroyed.Load() == 0 {
				t.Error("no block_destroy game event")
			}
		})
	}
}
