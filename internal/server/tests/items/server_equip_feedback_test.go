package items

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func sensorBeside(t *testing.T, srv *server.Server, name string) [3]int32 {
	t.Helper()
	at := srv.PlayerPosition(name)
	cell := [3]int32{int32(at.X) + 5, int32(at.Y), int32(at.Z)}
	srv.SetBlock(cell[0], cell[1], cell[2], servertest.MustState(t, "minecraft:sculk_sensor", nil))
	return cell
}

func smallWindowed(t *testing.T) (*server.Server, *servertest.WindowedClient) {
	t.Helper()
	cfg := servertest.SurvivalTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Dial(t, cfg)
	c.ViewAsk = config.MinDistance
	w := servertest.WindowedOf(t, "Testificate", c)
	servertest.HoldTicks(t, srv)
	return srv, w
}

func expectEquipSound(t *testing.T, srv *server.Server, w *servertest.WindowedClient, sound string) {
	t.Helper()
	want, ok := registry.SoundEventID(sound)
	if !ok {
		t.Fatalf("no sound event %s", sound)
	}
	r := protocol.NewReader(w.ExpectWithinTicks(srv, 0, protocol.IDPlaySoundEffect))
	if got := r.ReadVarInt() - 1; got != want {
		t.Errorf("sound id = %d, want %d (%s)", got, want, sound)
	}
	if got := r.ReadVarInt(); got != protocol.SoundCategoryPlayer {
		t.Errorf("sound category = %d, want %d", got, protocol.SoundCategoryPlayer)
	}
}

func TestRightClickEquipPlaysSoundAndPostsEvent(t *testing.T) {
	t.Parallel()
	srv, w := smallWindowed(t)
	cell := sensorBeside(t, srv, "Testificate")
	srv.GiveSlot("Testificate", player.HotbarSlot, servertest.ItemStack(t, "minecraft:diamond_helmet", 1))

	w.UseItemRightClicks(protocol.HandMain)
	expectEquipSound(t, srv, w, "minecraft:item.armor.equip_diamond")
	servertest.UntilTicks(t, srv, 8, "the sensor to hear the equip", func() bool {
		_, props := servertest.StatePropsOf(t, srv, cell[0], cell[1], cell[2])
		return props["sculk_sensor_phase"] != "inactive"
	})
}
