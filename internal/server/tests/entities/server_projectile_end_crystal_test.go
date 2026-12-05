package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func crystalFlight(t *testing.T, ticks int, invulnerable bool, start func(srv *server.Server)) (removed, exploded bool, left int, srv *server.Server) {
	t.Helper()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = config.MinDistance
	cfg.SimulationDistance = config.MinDistance
	srv, c := servertest.Join(t, cfg, "Watcher")
	c.MoveToGrounded(0.5, 64, 0.5, 0, 0, true)
	var id int32
	if invulnerable {
		id = srv.SpawnInvulnerableEndCrystal(5.5, 70, 0.5)
	} else {
		id = srv.SpawnEndCrystal(5.5, 70, 0.5)
	}
	c.Settle()
	servertest.HoldTicks(t, srv)
	start(srv)
	servertest.RunTicks(t, srv, ticks)
	c.SettleAndCollect(func(pid int32, data []byte) {
		switch pid {
		case protocol.IDPlayRemoveEntities:
			r := protocol.NewReader(data)
			for range r.ReadVarInt() {
				if r.ReadVarInt() == id {
					removed = true
				}
			}
		case protocol.IDPlayExplosion:
			exploded = true
		}
	})
	return removed, exploded, srv.EndCrystalCount(), srv
}

func TestAnArrowBlowsUpAnEndCrystal(t *testing.T) {
	t.Parallel()
	removed, exploded, left, _ := crystalFlight(t, 1, false, func(srv *server.Server) { srv.ShootArrow(1.5, 70.5, 0.5, 3.25, 0, 0) })
	if !removed || !exploded || left != 0 {
		t.Errorf("removed=%v exploded=%v crystals left=%d, want removed, exploded, none", removed, exploded, left)
	}
}

func TestAWindChargePassesThroughAnEndCrystal(t *testing.T) {
	t.Parallel()
	removed, exploded, left, _ := crystalFlight(t, 4, false, func(srv *server.Server) {
		srv.ThrowThrown(entity.ThrownWindCharge, 1.5, 70.5, 0.5, -90, 0, 0, 1)
	})
	if removed || exploded || left != 1 {
		t.Errorf("removed=%v exploded=%v crystals left=%d, want the crystal standing", removed, exploded, left)
	}
}

func TestOnlyFireLeavesAnEndCrystalStanding(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		kind  entity.ThrownKind
		stand bool
	}{
		{"small fireball", entity.ThrownSmallFireball, true},
		{"snowball", entity.ThrownSnowball, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			removed, exploded, left, _ := crystalFlight(t, 6, false, func(srv *server.Server) {
				srv.ThrowThrown(tc.kind, 1.5, 70.5, 0.5, -90, 0, 0, 1)
			})
			if stood := !removed && !exploded && left == 1; stood != tc.stand {
				t.Errorf("removed=%v exploded=%v crystals left=%d, want standing=%v", removed, exploded, left, tc.stand)
			}
		})
	}
}
