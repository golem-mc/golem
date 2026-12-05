package blockchanges

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func edgeRig(t *testing.T, setup ...func(*server.Server)) (*server.Server, *servertest.Client, *servertest.Client) {
	t.Helper()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig(), setup...)
	builder := connect().Join("Builder")
	edge := servertest.JoinAtViewEdge(t, srv, connect, "Edge")
	servertest.HoldTicks(t, srv)
	readTold(t, srv, builder)
	readPackets(t, srv, edge)
	return srv, builder, edge
}

func readPackets(t *testing.T, srv *server.Server, c *servertest.Client) []told {
	t.Helper()
	var out []told
	c.ReadTicks(srv, 1, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayUpdateLight:
			out = append(out, told{id: id})
		case protocol.IDPlayBlockUpdate, protocol.IDPlaySectionBlocks:
			out = append(out, told{id: id, cells: servertest.BlockChangesIn(t, id, data)})
		}
		return false
	})
	return out
}

func TestLightArrivesBeforeTheBlockPacketsOfItsFlush(t *testing.T) {
	t.Parallel()
	srv, _, edge := edgeRig(t)
	srv.SetBlockAndTell(1, 70, 2, servertest.BlockState(t, "minecraft:stone"))
	srv.WaitRelights()
	got := readPackets(t, srv, edge)
	if len(got) != 2 || got[0].id != protocol.IDPlayUpdateLight || got[1].id != protocol.IDPlayBlockUpdate {
		t.Fatalf("got %+v, want an Update Light then a Block Update", got)
	}
}

func TestFillSendsLightBeforeBlocksOnFirstFlush(t *testing.T) {
	t.Parallel()
	srv, builder, edge := edgeRig(t, servertest.OpsListing(t, "Builder"))
	stone := servertest.BlockState(t, "minecraft:stone")
	var ids []int32
	collect := func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayUpdateLight:
			if u := servertest.ReadLightUpdate(t, data); u.X == 0 && u.Z == 0 {
				ids = append(ids, id)
			}
		case protocol.IDPlayBlockUpdate, protocol.IDPlaySectionBlocks:
			cells := servertest.BlockChangesIn(t, id, data)
			if slices.ContainsFunc(cells, func(c servertest.BlockChange) bool {
				return c.Y == 170 && c.X >= 4 && c.X <= 15 && c.Z >= 4 && c.Z <= 12 && c.State == stone
			}) {
				ids = append(ids, id)
			}
		}
	}

	builder.ChatCommand("fill 4 170 4 15 170 12 stone")
	builder.Settle()
	srv.WaitRelights()
	edge.SettleAndCollect(collect)
	beforeFlush := len(ids)
	edge.ReadTicks(srv, 1, func(id int32, data []byte) bool {
		collect(id, data)
		return false
	})
	want := []int32{protocol.IDPlayUpdateLight, protocol.IDPlaySectionBlocks}
	if beforeFlush != 0 || !slices.Equal(ids, want) {
		t.Fatalf("got packets %v (%d before the flush), want Update Light then Update Section Blocks on the flush", ids, beforeFlush)
	}
}

func TestSetblockWithATagSendsTheBlockThenItsEntityData(t *testing.T) {
	t.Parallel()
	srv, builder, edge := edgeRig(t, servertest.OpsListing(t, "Builder"))
	builder.ChatCommand("setblock 1 70 2 minecraft:oak_sign{is_waxed:1b}")
	builder.Settle()
	var ids []int32
	edge.ReadTicks(srv, 1, func(id int32, _ []byte) bool {
		switch id {
		case protocol.IDPlayBlockUpdate, protocol.IDPlaySectionBlocks, protocol.IDPlayBlockEntityData:
			ids = append(ids, id)
		}
		return false
	})
	if len(ids) != 2 || ids[0] != protocol.IDPlayBlockUpdate || ids[1] != protocol.IDPlayBlockEntityData {
		t.Fatalf("got packets %v, want a Block Update then Block Entity Data", ids)
	}
}

func TestUpdateLightGoesOnlyToBorderPlayers(t *testing.T) {
	t.Parallel()
	srv, builder, edge := edgeRig(t)
	torch := servertest.BlockState(t, "minecraft:torch")
	srv.SetBlockAndTell(1, 70, 2, torch)
	srv.WaitRelights()

	var edgeLight bool
	edge.ReadTicks(srv, 1, func(id int32, data []byte) bool {
		if id == protocol.IDPlayUpdateLight {
			if u := servertest.ReadLightUpdate(t, data); u.X == 0 && u.Z == 0 {
				edgeLight = true
			}
		}
		return false
	})
	if !edgeLight {
		t.Fatal("edge watcher did not receive Update Light for chunk (0, 0)")
	}

	var gotBlock, gotLight bool
	builder.ReadTicks(srv, servertest.QuietTicks, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayBlockUpdate:
			for _, cell := range servertest.BlockChangesIn(t, id, data) {
				if cell.X == 1 && cell.Y == 70 && cell.Z == 2 && cell.State == torch {
					gotBlock = true
				}
			}
		case protocol.IDPlayUpdateLight:
			gotLight = true
		}
		return false
	})
	if !gotBlock {
		t.Fatal("middle player did not receive Block Update for the torch")
	}
	if gotLight {
		t.Fatal("middle player received Update Light for an interior chunk")
	}
}
