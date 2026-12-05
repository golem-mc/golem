package blocks

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	endFrameY = 64

	endFrameNorthZ = 8 // the row the centre lies south of
	endFrameSouthZ = 12
	endFrameWestX  = 8 // the column the centre lies east of
	endFrameEastX  = 12
)

func frameState(t *testing.T, eye bool, facing string) uint16 {
	t.Helper()
	eyeValue := "false"
	if eye {
		eyeValue = "true"
	}
	state, ok := registry.FindState("minecraft:end_portal_frame", map[string]string{
		"eye": eyeValue, "facing": facing,
	})
	if !ok {
		t.Fatalf("the block registry has no end portal frame facing %s", facing)
	}
	return state
}

type endPortalFrameCell struct {
	x, z   int32
	facing string
}

func endPortalFrames() []endPortalFrameCell {
	var cells []endPortalFrameCell
	for i := int32(9); i <= 11; i++ {
		cells = append(cells,
			endPortalFrameCell{i, endFrameNorthZ, "south"},
			endPortalFrameCell{i, endFrameSouthZ, "north"},
			endPortalFrameCell{endFrameWestX, i, "east"},
			endPortalFrameCell{endFrameEastX, i, "west"},
		)
	}
	return cells
}

func buildEndPortalFrames(t *testing.T, srv *server.Server) {
	t.Helper()
	for _, cell := range endPortalFrames() {
		if !srv.SetBlock(cell.x, endFrameY, cell.z, frameState(t, false, cell.facing)) {
			t.Fatalf("placing the frame at (%d, %d, %d) failed", cell.x, endFrameY, cell.z)
		}
	}
}

func endPortalInterior() [][3]int32 {
	var cells [][3]int32
	for x := int32(9); x <= 11; x++ {
		for z := int32(9); z <= 11; z++ {
			cells = append(cells, [3]int32{x, endFrameY, z})
		}
	}
	return cells
}

func eyeInHand(t *testing.T, c *servertest.Client, count int32) {
	t.Helper()
	id, ok := registry.ItemID("minecraft:ender_eye")
	if !ok {
		t.Fatal("the item registry has no eye of ender")
	}
	c.SetCreativeSlot(36, protocol.ItemStack{ItemID: id, Count: count})
}

func useEyeOn(c *servertest.Client, x, y, z int32) {
	c.PlaceBlock(x, y, z, protocol.FaceTop)
}

func standAt(t *testing.T, srv *server.Server, c *servertest.Client, name string, x, y, z float64) {
	t.Helper()
	c.Settle()
	servertest.WaitFor(t, srv, 200, func() bool {
		pos := srv.PlayerPosition(name)
		if pos.X != x || pos.Y != y || pos.Z != z {
			c.MoveToGrounded(x, y, z, 0, 0, true)
			return false
		}
		return true
	})
}

func expectWorldEvent(t *testing.T, c *servertest.Client) (event int32, x, y, z int32, global bool) {
	t.Helper()
	data, ok := servertest.ReadUntil(t, c, servertest.ExpectTimeout, protocol.IDPlayWorldEvent)
	if !ok {
		t.Fatal("no world event arrived for the eye's use")
	}
	r := protocol.NewReader(data)
	event = r.ReadI32()
	x, y, z = r.ReadPosition()
	r.ReadI32()
	global = r.ReadBool()
	return event, x, y, z, global
}

func TestAnEyeInEveryFrameOpensTheEndPortal(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	builder := connect().Join("Follower")

	distant := connect().Join("Distant")
	standAt(t, srv, distant, "Distant", 100.5, endFrameY, 100.5)

	buildEndPortalFrames(t, srv)
	endPortal := srv.EndPortalState()
	standAt(t, srv, builder, "Follower", 10.5, endFrameY+1, 10.5)
	eyeInHand(t, builder, 12)

	frames := endPortalFrames()
	for i, cell := range frames {
		useEyeOn(builder, cell.x, endFrameY, cell.z)
		event, x, y, z, _ := expectWorldEvent(t, builder)
		if event != protocol.WorldEventEndPortalFrameFill {
			t.Fatalf("using the eye on frame %d sent world event %d, want the frame-fill %d",
				i, event, protocol.WorldEventEndPortalFrameFill)
		}
		if x != cell.x || y != endFrameY || z != cell.z {
			t.Errorf("the fill of frame %d played at (%d, %d, %d), want the frame at (%d, %d, %d)",
				i, x, y, z, cell.x, endFrameY, cell.z)
		}
		if got := srv.BlockAt(cell.x, endFrameY, cell.z); got != frameState(t, true, cell.facing) {
			t.Fatalf("frame %d holds %d after its eye, want the eyed frame", i, got)
		}
		if i == len(frames)-1 {
			event, x, y, z, global := expectWorldEvent(t, builder)
			if event != protocol.WorldEventEndPortalSpawn {
				t.Fatalf("the completed ring sent world event %d, want the portal-open %d",
					event, protocol.WorldEventEndPortalSpawn)
			}
			if x != 10 || y != endFrameY || z != 10 {
				t.Errorf("the portal opened at (%d, %d, %d), want the ring's centre (10, %d, 10)",
					x, y, z, endFrameY)
			}
			if !global {
				t.Error("the portal's opening played with relative volume, want it open the world over")
			}
		}
	}

	event, x, y, z, global := expectWorldEvent(t, distant)
	if event != protocol.WorldEventEndPortalSpawn {
		t.Fatalf("the distant player's first world event = %d, want the portal-open %d",
			event, protocol.WorldEventEndPortalSpawn)
	}
	if x != 77 || y != endFrameY || z != 77 {
		t.Errorf("the distant player's opening played at (%d, %d, %d), want thirty-two along their line at (77, %d, 77)",
			x, y, z, endFrameY)
	}
	if !global {
		t.Error("the distant opening played with relative volume, want it open the world over")
	}

	for _, cell := range endPortalInterior() {
		if got := srv.BlockAt(cell[0], cell[1], cell[2]); got != endPortal {
			t.Errorf("the ring's middle at (%d, %d, %d) = %d, want the end portal %d",
				cell[0], cell[1], cell[2], got, endPortal)
		}
	}
	for _, put := range frames {
		if got := srv.BlockAt(put.x, endFrameY, put.z); got != frameState(t, true, put.facing) {
			t.Errorf("frame at (%d, %d) = %d, want its eye kept in", put.x, put.z, got)
		}
	}
}

func TestFillingAFrameSpendsTheSurvivalEye(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Spender")

	buildEndPortalFrames(t, srv)
	standAt(t, srv, c, "Spender", 10.5, endFrameY, 10.5)
	id, _ := registry.ItemID("minecraft:ender_eye")
	srv.GiveSlot("Spender", player.HotbarSlot, protocol.ItemStack{ItemID: id, Count: 1})

	useEyeOn(c, 10, endFrameY, endFrameNorthZ)
	_, ok := servertest.ReadUntil(t, c, servertest.ExpectTimeout, protocol.IDPlayWorldEvent)
	if !ok {
		t.Fatal("no fill sound arrived for the eye's use")
	}
	servertest.WaitFor(t, srv, 100, func() bool {
		return srv.BlockAt(10, endFrameY, endFrameNorthZ) == frameState(t, true, "south")
	})

	useEyeOn(c, 10, endFrameY, endFrameSouthZ)
	c.Settle()
	if got := srv.BlockAt(10, endFrameY, endFrameSouthZ); got != frameState(t, false, "north") {
		t.Errorf("the south frame = %d after an empty hand's use, want the eyeless frame", got)
	}
}

func TestARingInTheEndOpensItsPortal(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	c := connect().Join("Homesteader")

	homebody := connect().Join("Homebody")

	if !srv.SetBlock(10, endFrameY-1, 10, srv.EndPortalState()) {
		t.Fatal("placing the end portal block failed")
	}
	c.MoveTo(10.5, endFrameY-1, 10.5, 0, 0)
	if _, ok := servertest.ReadUntil(t, c, servertest.ExpectTimeout, protocol.IDPlayRespawn); !ok {
		t.Fatal("no respawn arrived for standing in the end portal")
	}
	if _, ok := servertest.ReadUntilViewSent(t, c); !ok {
		t.Fatal("the end never arrived around the crossing")
	}
	servertest.WaitFor(t, srv, 200, func() bool {
		return srv.PlayerDimension("Homesteader") == world.EndName
	})

	arrival := world.EndArrival()
	ring := []endPortalFrameCell{
		{arrival.X - 1, arrival.Z + 0, "south"},
		{arrival.X, arrival.Z + 0, "south"},
		{arrival.X + 1, arrival.Z + 0, "south"},
		{arrival.X - 1, arrival.Z + 4, "north"},
		{arrival.X, arrival.Z + 4, "north"},
		{arrival.X + 1, arrival.Z + 4, "north"},
		{arrival.X - 2, arrival.Z + 1, "east"},
		{arrival.X - 2, arrival.Z + 2, "east"},
		{arrival.X - 2, arrival.Z + 3, "east"},
		{arrival.X + 2, arrival.Z + 1, "west"},
		{arrival.X + 2, arrival.Z + 2, "west"},
		{arrival.X + 2, arrival.Z + 3, "west"},
	}
	for _, cell := range ring {
		servertest.WaitFor(t, srv, 200, func() bool {
			return srv.SetBlockInDimension(world.EndName, cell.x, arrival.Y, cell.z,
				frameState(t, false, cell.facing))
		})
	}
	standAt(t, srv, c, "Homesteader",
		float64(arrival.X)-1.5, float64(arrival.Y)+1, float64(arrival.Z)+1.5)
	eyeInHand(t, c, 12)
	for _, cell := range ring {
		useEyeOn(c, cell.x, arrival.Y, cell.z)
		if _, ok := servertest.ReadUntil(t, c, servertest.ExpectTimeout, protocol.IDPlayWorldEvent); !ok {
			t.Fatalf("no fill sound arrived for the eye on the end's frame at (%d, %d, %d)",
				cell.x, arrival.Y, cell.z)
		}
	}

	endPortal := srv.EndPortalState()
	saw := make(map[[3]int32]bool)
	for x := arrival.X - 1; x <= arrival.X+1; x++ {
		for z := arrival.Z + 1; z <= arrival.Z+3; z++ {
			saw[[3]int32{x, arrival.Y, z}] = false
		}
	}
	if !c.Pump(servertest.ExpectTimeout, nil, func(id int32, data []byte) bool {
		if id != protocol.IDPlayBlockUpdate {
			return false
		}
		r := protocol.NewReader(data)
		x, y, z := r.ReadPosition()
		state := uint16(r.ReadVarInt())
		cell := [3]int32{x, y, z}
		if watched, is := saw[cell]; is && !watched {
			saw[cell] = state == endPortal
		}
		for _, got := range saw {
			if !got {
				return false
			}
		}
		return true
	}) {
		t.Fatal("the end's ring middle never arrived as the end portal on the wire")
	}
	if got := srv.PlayerDimension("Homesteader"); got != world.EndName {
		t.Errorf("the builder ended up in %s, the opening having kept them in the end", got)
	}
	event, x, y, z, global := expectWorldEvent(t, homebody)
	if event != protocol.WorldEventEndPortalSpawn {
		t.Fatalf("the overworld's first world event = %d, want the portal-open %d",
			event, protocol.WorldEventEndPortalSpawn)
	}
	if x != 0 || y != 64 || z != 0 {
		t.Errorf("the opening reached the overworld at (%d, %d, %d), want the hearer's own place (0, 64, 0)",
			x, y, z)
	}
	if !global {
		t.Error("the overworld's opening played with relative volume, want it open the world over")
	}
}

func TestTheEyeLiftsWhoeverStandsOnTheFrame(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Perched")

	if !srv.SetBlock(10, endFrameY, 10, frameState(t, false, "north")) {
		t.Fatal("placing the frame failed")
	}
	standAt(t, srv, c, "Perched", 10.5, float64(endFrameY)+13.0/16.0, 10.5)
	eyeInHand(t, c, 1)
	useEyeOn(c, 10, endFrameY, 10)

	servertest.WaitFor(t, srv, 100, func() bool {
		return srv.PlayerPosition("Perched").Y == float64(endFrameY)+1
	})
	if got := srv.PlayerPosition("Perched").Y; got != float64(endFrameY)+1 {
		t.Errorf("the body on the eyed frame stands at y %v, want the lifted %v",
			got, float64(endFrameY)+1)
	}
}

func TestAnEyeInAnEyedFrameIsRefused(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Doubler")

	if !srv.SetBlock(10, endFrameY, 10, frameState(t, true, "north")) {
		t.Fatal("placing the eyed frame failed")
	}
	standAt(t, srv, c, "Doubler", 10.5, endFrameY, 12.5)
	id, _ := registry.ItemID("minecraft:ender_eye")
	srv.GiveSlot("Doubler", player.HotbarSlot, protocol.ItemStack{ItemID: id, Count: 1})

	useEyeOn(c, 10, endFrameY, 10)
	c.Settle()
	if got := srv.BlockAt(10, endFrameY, 10); got != frameState(t, true, "north") {
		t.Errorf("the eyed frame = %d after a second eye's use, want the same frame", got)
	}
	if got := srv.InventorySlot("Doubler", player.HotbarSlot).Count; got != 1 {
		t.Errorf("the hand holds %d eyes after the refused use, want its one", got)
	}
}

func TestACreativeEyeStaysInTheHand(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Builder")

	if !srv.SetBlock(10, endFrameY, 10, frameState(t, false, "north")) {
		t.Fatal("placing the frame failed")
	}
	standAt(t, srv, c, "Builder", 10.5, endFrameY, 12.5)
	eyeInHand(t, c, 5)
	useEyeOn(c, 10, endFrameY, 10)
	servertest.WaitFor(t, srv, 100, func() bool {
		return srv.BlockAt(10, endFrameY, 10) == frameState(t, true, "north")
	})
	c.Settle()

	if got := srv.InventorySlot("Builder", player.HotbarSlot).Count; got != 5 {
		t.Errorf("the creative hand holds %d eyes after the fill, want the whole five", got)
	}
}

func TestARingWithOneFrameTheWrongWayStaysShut(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Stander")

	frames := endPortalFrames()
	for _, cell := range frames {
		facing := cell.facing
		if cell.x == 10 && cell.z == endFrameNorthZ {
			facing = "east"
		}
		if !srv.SetBlock(cell.x, endFrameY, cell.z, frameState(t, false, facing)) {
			t.Fatalf("placing the frame at (%d, %d, %d) failed", cell.x, endFrameY, cell.z)
		}
	}
	standAt(t, srv, c, "Stander", 10.5, endFrameY, 10.5)
	eyeInHand(t, c, 12)
	for _, cell := range frames {
		useEyeOn(c, cell.x, endFrameY, cell.z)
	}
	servertest.WaitFor(t, srv, 100, func() bool {
		got := srv.BlockAt(frames[len(frames)-1].x, endFrameY, frames[len(frames)-1].z)
		return got == frameState(t, true, frames[len(frames)-1].facing)
	})

	endPortal := srv.EndPortalState()
	for _, cell := range endPortalInterior() {
		if got := srv.BlockAt(cell[0], cell[1], cell[2]); got == endPortal {
			t.Errorf("the middle at (%d, %d, %d) became the end portal with a frame faced away",
				cell[0], cell[1], cell[2])
		}
	}
}
