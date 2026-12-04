package fluids

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// TestPouringIntoAnExistingSourceOrWaterloggedSlabPlaysTheEmptySoundForObservers:
// a pour that changes nothing still plays the sound, centred on the cell.
// vanilla: BucketItem.emptyContents
func TestPouringIntoAnExistingSourceOrWaterloggedSlabPlaysTheEmptySoundForObservers(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	cfg.ViewDistance = config.MinDistance
	cfg.SimulationDistance = config.MinDistance
	srv, c := servertest.Join(t, cfg, "Pourer")
	other := servertest.DialServer(t, srv)
	other.Join("Watcher")
	c.Settle()
	other.Settle()
	servertest.HoldTicks(t, srv)
	slab, ok := registry.FindState("minecraft:stone_slab", map[string]string{"type": "bottom", "waterlogged": "true"})
	if !ok {
		t.Fatal("no waterlogged slab state")
	}
	srv.SetBlock(10, 63, 2, registry.BlockStone.DefaultState())
	for name, state := range map[string]uint16{
		"source":           registry.BlockWater.DefaultState(),
		"waterlogged slab": slab,
	} {
		srv.SetBlock(10, 64, 2, state)
		srv.GiveSlot("Pourer", player.HotbarSlot, servertest.ItemStack(t, "minecraft:water_bucket", 1))
		c.FacePlayer(10.5, 64, 3.5, 180, 60)
		c.Settle()
		other.Settle()
		servertest.UseHeld(c, 180, 60)
		c.Settle()
		heard, _, _ := servertest.CollectSoundsSettled(other)
		if n := servertest.CountSounds(heard, "minecraft:item.bucket.empty", protocol.SoundCategoryBlock); n != 1 {
			t.Fatalf("%s: empty sounds heard = %d, want 1 (%v)", name, n, heard)
		}
		for _, h := range heard {
			if h.Name == "minecraft:item.bucket.empty" && (h.X != 84 || h.Y != 516 || h.Z != 20) {
				t.Errorf("%s: sound at %d,%d,%d eighths, want 84,516,20", name, h.X, h.Y, h.Z)
			}
		}
	}
}
