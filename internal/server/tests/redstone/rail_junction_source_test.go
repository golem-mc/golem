package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestRailJunctionSwitchesForADistantSignalSource(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		setup    []string
		expected string
	}{
		{"torch under the support", []string{"setblock 5 62 5 redstone_torch"}, "south_west"},
		{"torch two blocks north", []string{"setblock 5 64 3 redstone_torch"}, "south_east"},
		{"stone beside", []string{"setblock 5 64 4 stone"}, "east_west"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.AttachActor(t)
			servertest.HoldTicks(t, srv)
			servertest.Setblock(t, c, 5, 64, 5, "rail")
			servertest.Setblock(t, c, 4, 64, 5, "rail")
			servertest.Setblock(t, c, 6, 64, 5, "rail")
			servertest.Setblock(t, c, 5, 64, 6, "rail")
			servertest.RunTicks(t, srv, 5)
			for _, cmd := range tc.setup {
				c.ChatCommand(cmd)
				c.Settle()
			}
			servertest.RunTicks(t, srv, 5)
			_, props := servertest.StateProps(srv.BlockAt(5, 64, 5))
			if props["shape"] != tc.expected {
				t.Fatalf("shape = %s, want %s", props["shape"], tc.expected)
			}
		})
	}
}
