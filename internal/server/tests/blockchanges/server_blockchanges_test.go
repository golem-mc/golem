package blockchanges

import (
	"fmt"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

type told struct {
	id    int32
	cells []servertest.BlockChange
}

func (p told) section() bool { return p.id == protocol.IDPlaySectionBlocks }

func readTold(t *testing.T, srv *server.Server, c *servertest.Client) []told {
	t.Helper()
	return readToldWithinTicks(t, srv, c, 1)
}

func readToldWithinTicks(t *testing.T, srv *server.Server, c *servertest.Client, ticks int) []told {
	t.Helper()
	var out []told
	c.ReadTicks(srv, ticks, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayBlockUpdate, protocol.IDPlaySectionBlocks:
			out = append(out, told{id: id, cells: servertest.BlockChangesIn(t, id, data)})
		case protocol.IDPlayBlockEntityData, protocol.IDPlayAckBlockChange:
			out = append(out, told{id: id})
		}
		return false
	})
	return out
}

func tellRig(t *testing.T) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Warden")
	servertest.HoldTicks(t, srv)
	readTold(t, srv, c)
	return srv, c
}

func TestTwoCellsOfASectionArriveAsOneSectionBlocksUpdate(t *testing.T) {
	t.Parallel()
	srv, c := tellRig(t)
	stone := servertest.BlockState(t, "minecraft:stone")
	srv.SetBlock(1, 70, 2, stone)
	srv.SetBlock(3, 71, 4, stone)
	srv.TellBlockChanges([3]int32{1, 70, 2}, [3]int32{3, 71, 4})
	got := readTold(t, srv, c)
	if len(got) != 1 || !got[0].section() || len(got[0].cells) != 2 {
		t.Fatalf("got %+v, want one Section Blocks Update of two cells", got)
	}
	for _, cell := range got[0].cells {
		if cell.State != stone {
			t.Errorf("cell %+v carries state %d, want stone %d", cell, cell.State, stone)
		}
	}
}

func TestACellChangedTwiceArrivesOnceWithItsFinalState(t *testing.T) {
	t.Parallel()
	srv, c := tellRig(t)
	stone := servertest.BlockState(t, "minecraft:stone")
	dirt := servertest.BlockState(t, "minecraft:dirt")
	srv.SetBlock(1, 70, 2, stone)
	srv.TellBlockChanges([3]int32{1, 70, 2}, [3]int32{1, 70, 2})
	srv.SetBlock(1, 70, 2, dirt)
	got := readTold(t, srv, c)
	want := []servertest.BlockChange{{X: 1, Y: 70, Z: 2, State: dirt}}
	if len(got) != 1 || got[0].section() || !slices.Equal(got[0].cells, want) {
		t.Fatalf("got %+v, want one Block Update %+v", got, want)
	}
}

func TestALoneChangedCellArrivesAsABlockUpdate(t *testing.T) {
	t.Parallel()
	srv, c := tellRig(t)
	stone := servertest.BlockState(t, "minecraft:stone")
	srv.SetBlock(5, 70, 6, stone)
	srv.TellBlockChanges([3]int32{5, 70, 6})
	got := readTold(t, srv, c)
	want := []servertest.BlockChange{{X: 5, Y: 70, Z: 6, State: stone}}
	if len(got) != 1 || got[0].section() || !slices.Equal(got[0].cells, want) {
		t.Fatalf("got %+v, want one Block Update %+v", got, want)
	}
}

func TestChangesInTwoSectionsArriveBottomUp(t *testing.T) {
	t.Parallel()
	srv, c := tellRig(t)
	stone := servertest.BlockState(t, "minecraft:stone")
	srv.SetBlock(1, 90, 2, stone)
	srv.SetBlock(1, 70, 2, stone)
	srv.TellBlockChanges([3]int32{1, 90, 2}, [3]int32{1, 70, 2})
	got := readTold(t, srv, c)
	if len(got) != 2 || got[0].section() || got[1].section() {
		t.Fatalf("got %+v, want two Block Updates", got)
	}
	if got[0].cells[0].Y != 70 || got[1].cells[0].Y != 90 {
		t.Errorf("got y %d then %d, want 70 then 90", got[0].cells[0].Y, got[1].cells[0].Y)
	}
}

func TestSectionBlockPacketsKeepTheirOwnPayloads(t *testing.T) {
	t.Parallel()
	srv, c := tellRig(t)
	stone := servertest.BlockState(t, "minecraft:stone")
	dirt := servertest.BlockState(t, "minecraft:dirt")
	lower := []servertest.BlockChange{{X: 1, Y: 70, Z: 2, State: dirt}, {X: 2, Y: 68, Z: 3, State: stone}}
	upper := []servertest.BlockChange{{X: 9, Y: 90, Z: 7, State: stone}, {X: 4, Y: 95, Z: 2, State: dirt}}

	var cells [][3]int32
	for _, cell := range slices.Concat(upper, lower) {
		srv.SetBlock(cell.X, cell.Y, cell.Z, cell.State)
		cells = append(cells, [3]int32{cell.X, cell.Y, cell.Z})
	}
	srv.TellBlockChanges(cells...)
	got := readTold(t, srv, c)
	if len(got) != 2 || !got[0].section() || !got[1].section() {
		t.Fatalf("got %+v, want two Section Blocks Updates", got)
	}
	if !slices.Equal(got[0].cells, lower) || !slices.Equal(got[1].cells, upper) {
		t.Fatalf("got %+v, want lower %v followed by upper %v", got, lower, upper)
	}
}

func TestMarkedSectionPacketBytes(t *testing.T) {
	t.Parallel()
	srv, c := tellRig(t)
	sign := servertest.BlockState(t, "minecraft:oak_sign")
	srv.SetBlock(1, 70, 2, sign)
	srv.EnsureBlockEntityInDimension("minecraft:overworld", 1, 70, 2, world.KindSign)
	srv.SetBlock(3, 92, 4, servertest.BlockState(t, "minecraft:stone"))
	srv.SetBlock(5, 90, 6, servertest.BlockState(t, "minecraft:dirt"))
	srv.TellBlockChanges([3]int32{3, 92, 4}, [3]int32{1, 70, 2}, [3]int32{5, 90, 6})

	var wire []byte
	c.ReadTicks(srv, 1, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayBlockUpdate, protocol.IDPlayBlockEntityData, protocol.IDPlaySectionBlocks:
			wire = fmt.Appendf(wire, "%02x %x\n", id, data)
		}
		return false
	})
	const want = "08 0000004000002046fc35\n" +
		"06 0000004000002046070a0a00096261636b5f746578740100106861735f676c6f77696e675f7465787400080005636f6c6f720005626c61636b0900086d6573736167657308000000040000000000000000000a000a66726f6e745f746578740100106861735f676c6f77696e675f7465787400080005636f6c6f720005626c61636b0900086d65737361676573080000000400000000000000000001000869735f77617865640000\n" +
		"56 000000000000000502cc26eaca02\n"
	if string(wire) != want {
		t.Fatalf("got packet bytes\n%s", wire)
	}
}

func TestABlockEntityFollowsItsBlockUpdate(t *testing.T) {
	t.Parallel()
	srv, c := tellRig(t)
	sign := servertest.BlockState(t, "minecraft:oak_sign")
	stone := servertest.BlockState(t, "minecraft:stone")

	srv.SetBlock(1, 70, 2, sign)
	srv.EnsureBlockEntityInDimension("minecraft:overworld", 1, 70, 2, world.KindSign)
	srv.TellBlockChanges([3]int32{1, 70, 2})
	got := readTold(t, srv, c)
	if len(got) != 2 || got[0].id != protocol.IDPlayBlockUpdate || got[1].id != protocol.IDPlayBlockEntityData {
		t.Fatalf("single: got %+v, want a Block Update then Block Entity Data", got)
	}

	srv.SetBlock(1, 70, 2, sign)
	srv.SetBlock(3, 70, 2, stone)
	srv.TellBlockChanges([3]int32{1, 70, 2}, [3]int32{3, 70, 2})
	got = readTold(t, srv, c)
	if len(got) != 2 || got[0].id != protocol.IDPlaySectionBlocks || got[1].id != protocol.IDPlayBlockEntityData {
		t.Fatalf("section: got %+v, want a Section Blocks Update then Block Entity Data", got)
	}
}

func TestALateChangeArrivesBeforeTheAck(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Warden")
	stone := servertest.BlockState(t, "minecraft:stone")
	srv.StopTick()
	srv.SetBlock(2, 64, 0, stone)
	srv.SetBeforeAckHook(func() {
		srv.SetBlock(5, 70, 6, stone)
		srv.TellBlockChanges([3]int32{5, 70, 6})
	})
	servertest.HoldTicks(t, srv)
	readTold(t, srv, c)

	c.BreakBlock(2, 64, 0)
	c.Settle()
	got := readTold(t, srv, c)
	late := slices.IndexFunc(got, func(p told) bool {
		return p.id == protocol.IDPlayBlockUpdate && len(p.cells) == 1 && p.cells[0].X == 5
	})
	ack := slices.IndexFunc(got, func(p told) bool { return p.id == protocol.IDPlayAckBlockChange })
	if late < 0 || ack < 0 || late > ack {
		t.Fatalf("got %+v, want the late update (at %d) before the ack (at %d)", got, late, ack)
	}
}

func TestPlayersWithDisjointViewsSeeOnlyTheirOwnChanges(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = 2, 2
	cfg.LevelName = t.TempDir()
	servertest.WritePlayerFile(t, servertest.PlayerFile(cfg.LevelName, "Far"), nbt.Compound{
		"Pos": nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{nbt.Double(200.5), nbt.Double(64), nbt.Double(200.5)}},
	})
	srv, connect := servertest.Start(t, cfg)
	far := connect().Join("Far")
	near := connect().Join("Near")
	servertest.HoldTicks(t, srv)

	stone := servertest.BlockState(t, "minecraft:stone")
	dirt := servertest.BlockState(t, "minecraft:dirt")
	wantNear := []servertest.BlockChange{{X: 1, Y: 70, Z: 2, State: stone}, {X: 3, Y: 71, Z: 4, State: dirt}}
	wantFar := []servertest.BlockChange{{X: 201, Y: 70, Z: 202, State: stone}}
	untracked := []servertest.BlockChange{{X: 385, Y: 70, Z: 386, State: dirt}, {X: 387, Y: 71, Z: 388, State: stone}}
	t.Cleanup(srv.HoldChunk(untracked[0].X, untracked[0].Z))
	var cells [][3]int32
	for _, cell := range slices.Concat(wantNear, wantFar, untracked) {
		if !srv.SetBlock(cell.X, cell.Y, cell.Z, cell.State) {
			t.Fatalf("could not set cell %+v", cell)
		}
		cells = append(cells, [3]int32{cell.X, cell.Y, cell.Z})
	}
	srv.TellBlockChanges(cells...)

	gotNear := readTold(t, srv, near)
	gotFar := readToldWithinTicks(t, srv, far, 0)
	if len(gotNear) != 1 || !gotNear[0].section() || !slices.Equal(gotNear[0].cells, wantNear) {
		t.Errorf("near player got %+v, want one Section Blocks Update %+v", gotNear, wantNear)
	}
	if len(gotFar) != 1 || gotFar[0].id != protocol.IDPlayBlockUpdate || !slices.Equal(gotFar[0].cells, wantFar) {
		t.Errorf("far player got %+v, want one Block Update %+v", gotFar, wantFar)
	}
}
