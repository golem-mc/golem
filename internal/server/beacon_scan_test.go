package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

// TestTickBeaconScansABeaconAtYZero: the scan of a fresh beacon starts from
// the bottom of the world, so a beacon at Y=0 is checked and publishes a beam.
// vanilla: BeaconBlockEntity.setLevel
func TestTickBeaconScansABeaconAtYZero(t *testing.T) {
	s, w := newBlockBenchServer(t, 0)
	w.Acquire(world.ChunkPos{})
	for y := int32(1); y <= world.GroundLevel; y++ { // the ground would stop the beam
		w.SetBlock(0, y, 0, registry.BlockAir.DefaultState())
	}
	w.SetBlock(0, 0, 0, registry.BlockBeacon.DefaultState())
	be := w.EnsureBlockEntity(0, 0, 0, world.KindBeacon)
	if be == nil {
		t.Fatal("no beacon block entity")
	}
	for age := int64(1); age <= 20; age++ { // the column's scan takes seven ticks
		s.tickBeacon(w, be, age)
	}
	be.Use(func(e *world.BlockEntity) {
		if !e.BeaconBeamLive {
			t.Error("a beacon at Y=0 published no beam from its first scan")
		}
	})
}
