package commands

import (
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// A block written by a command relights its column, whether it emits light
// or covers the sky. vanilla: LevelChunk.setBlockState
func TestSetblockRelights(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Tester")
	servertest.HoldTicks(t, srv)

	setblock := func(line string) {
		t.Helper()
		if out := srv.RunRconLine(line); len(out) != 1 || out[0].Translate != "commands.setblock.success" {
			t.Fatalf("%q failed: %+v", line, out)
		}
		// The chunk worker can be busy generating terrain while ticks advance.
		// Hold ticks so they cannot book other relights during this wait.
		done := make(chan struct{})
		go func() {
			srv.WaitRelights()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(servertest.ExpectTimeout):
			t.Fatalf("%q: relight worker did not finish", line)
		}
	}

	stone := registry.BlockStone.DefaultState()
	// A sealed stone room over x, z in [1,9], y in [64,67]; the floor at
	// y=63 is the flat world's stone.
	for x := int32(1); x <= 9; x++ {
		for z := int32(1); z <= 9; z++ {
			for y := int32(64); y <= 67; y++ {
				if x != 1 && x != 9 && z != 1 && z != 9 && y != 67 {
					continue
				}
				srv.SetBlock(x, y, z, stone)
			}
		}
	}
	srv.RelightAt(4, 4)

	setblock("setblock 3 65 5 light[level=15]")
	if got := srv.BlockLightAt(5, 65, 5); got != 13 {
		t.Fatalf("block light two cells from the light block = %d, want 13", got)
	}
	setblock("setblock 3 65 5 air")
	if got := srv.BlockLightAt(5, 65, 5); got != 0 {
		t.Fatalf("block light after removing the light block = %d, want 0", got)
	}

	if got := srv.SkyLightAt(20, 64, 20); got != 15 {
		t.Fatalf("open cell sky light = %d, want 15", got)
	}
	setblock("setblock 20 66 20 stone")
	if got := srv.SkyLightAt(20, 64, 20); got != 14 {
		t.Fatalf("sky light under the roof = %d, want 14", got)
	}
	setblock("setblock 20 66 20 air")
	if got := srv.SkyLightAt(20, 64, 20); got != 15 {
		t.Fatalf("sky light after removing the roof = %d, want 15", got)
	}
}
