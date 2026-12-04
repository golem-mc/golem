package fluids

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestPouringIntoAnExistingSourcePlaysTheEmptySoundForObservers(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.GameMode = "survival"
	srv, connect := servertest.Start(t, cfg)
	c := connect().Join("Pourer")
	other := connect().Join("Watcher")
	c.Settle()
	other.Settle()
	servertest.HoldTicks(t, srv)
	srv.SetBlock(10, 63, 2, registry.BlockStone.DefaultState())
	srv.SetBlock(10, 64, 2, registry.BlockWater.DefaultState())
	srv.GiveSlot("Pourer", player.HotbarSlot, servertest.ItemStack(t, "minecraft:water_bucket", 1))
	c.FacePlayer(10.5, 64, 3.5, 180, 60)
	c.Settle()
	servertest.UseHeld(c, 180, 60)
	c.Settle()
	heard, _, _ := servertest.CollectSoundsSettled(other)
	if n := servertest.CountSounds(heard, "minecraft:item.bucket.empty", protocol.SoundCategoryBlock); n != 1 {
		t.Fatalf("empty sounds heard = %d, want 1 (%v)", n, heard)
	}
	for _, h := range heard {
		if h.Name == "minecraft:item.bucket.empty" && (h.X != 84 || h.Y != 516 || h.Z != 20) {
			t.Errorf("sound at %d,%d,%d eighths, want 84,516,20", h.X, h.Y, h.Z)
		}
	}
}
