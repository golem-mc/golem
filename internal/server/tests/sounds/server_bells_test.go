package sounds

import (
	"github.com/golem-mc/golem/internal/server/servertest"

	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

type bellRings struct {
	actions, sounds int
}

func (r *bellRings) recordBellRings(t *testing.T, x, y, z int32, id int32, data []byte) {
	t.Helper()
	switch id {
	case protocol.IDPlayBlockAction:
		p := protocol.NewReader(data)
		ax, ay, az := p.ReadPosition()
		if ax != x || ay != y || az != z {
			return
		}
		action, param, block := int32(p.ReadU8()), int32(p.ReadU8()), p.ReadVarInt()
		if action != 1 || param != int32(protocol.FaceNorth) || block != protocol.BlockBell {
			t.Errorf("the bell's block action: action=%d param=%d block=%d, want swing 1 toward north %d",
				action, param, block, protocol.BlockBell)
			return
		}
		r.actions++
	case protocol.IDPlaySoundEffect:
		want, ok := registry.SoundEventID("minecraft:block.bell.use")
		if !ok {
			t.Fatal("no block.bell.use sound event")
		}
		if protocol.NewReader(data).ReadVarInt()-1 == want {
			r.sounds++
		}
	}
}

func (r *bellRings) checkRings(t *testing.T, want int) {
	t.Helper()
	if r.actions != want || r.sounds != want {
		t.Fatalf("bell rings: %d block actions and %d sounds, want %d of each", r.actions, r.sounds, want)
	}
}

func TestAProperClickRingsTheBell(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor")
	srv.StopTick()

	if !srv.SetBlock(5, 64, 0, servertest.BellState(t, "floor", "north", false)) {
		t.Fatal("could not stand the bell")
	}

	var rings bellRings
	c.PlaceBlockAtCursor(5, 64, 0, protocol.FaceNorth, 0.5, 0.5, 0.5)
	c.SettleAndCollect(func(id int32, data []byte) { rings.recordBellRings(t, 5, 64, 0, id, data) })
	rings.checkRings(t, 1)

	if name, props := servertest.StateProps(srv.BlockAt(5, 64, 0)); name != "minecraft:bell" || props["powered"] != "false" {
		t.Errorf("the bell stands as %s %v after the ring, want an unpowered bell", name, props)
	}
}

func TestARedstoneRiseRingsTheBellOnce(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor")
	srv.StopTick()

	if !srv.SetBlock(5, 64, 0, servertest.BellState(t, "floor", "north", false)) {
		t.Fatal("could not stand the bell")
	}
	if name, _ := servertest.StateProps(srv.BlockAt(5, 63, 1)); name == "minecraft:air" {
		t.Fatal("the cell beside the bell has no ground to place a redstone block on")
	}

	c.SetCreativeSlot(player.HotbarSlot, servertest.ItemStack(t, "minecraft:redstone_block", 1))
	c.FacePlayer(0.5, 64, 0.5, 0, 0)
	c.PlaceBlock(5, 63, 1, protocol.FaceTop)
	srv.TickPhysics(3)

	var rings bellRings
	c.SettleAndCollect(func(id int32, data []byte) { rings.recordBellRings(t, 5, 64, 0, id, data) })
	rings.checkRings(t, 1)
	if _, props := servertest.StateProps(srv.BlockAt(5, 64, 0)); props["powered"] != "true" {
		t.Fatalf("the bell stands powered=%q after the rise, want true", props["powered"])
	}

	c.BreakBlock(5, 64, 1)
	c.SettleAndCollect(func(id int32, data []byte) { rings.recordBellRings(t, 5, 64, 0, id, data) })
	rings.checkRings(t, 1)
	if _, props := servertest.StateProps(srv.BlockAt(5, 64, 0)); props["powered"] != "false" {
		t.Fatalf("the bell stands powered=%q after the fall, want false", props["powered"])
	}
}

func bellShapeScenario(t *testing.T, stones [][3]int32) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor")
	srv.StopTick()
	stone := servertest.BlockState(t, "minecraft:stone")
	for _, p := range stones {
		srv.SetBlock(p[0], p[1], p[2], stone)
	}
	return srv, c
}
