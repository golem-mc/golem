package blockchanges

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// edgeRig joins a builder and a watcher whose view has chunk (0, 0) on its
// border, and holds the tick.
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

// readPackets runs one held tick and returns the ids of the light and block
// packets that reached c, in wire order, with the cells a block packet carries.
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

// The light a change's relight computes goes out at the flush, before the
// block packets of that flush.
// vanilla: ChunkHolder.broadcastChanges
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

// A /setblock with a block entity tag arrives as the Block Update, then the
// block entity's data, as the flush sends them.
// vanilla: ChunkHolder.broadcastChanges
func TestSetblockWithATagSendsTheBlockThenItsEntityData(t *testing.T) {
	t.Parallel()
	srv, builder, edge := edgeRig(t, servertest.OpsListing(t, "Builder"))
	builder.ChatCommand("setblock 1 70 2 minecraft:oak_sign{is_waxed:1b}")
	// The watcher's barrier cannot acknowledge the builder's command.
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

// Update Light reaches a player whose view the relit chunk borders, not one
// tracking all eight neighbours of that chunk.
// vanilla: ChunkHolder.broadcastChanges, ChunkMap.isChunkOnTrackedBorder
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

// A platform filled over open sky and then a stepped frozen tick tell the
// client daylight above the platform.
// vanilla: LevelChunk.setBlockState
func TestFillOnFrozenStepSendsDaylightAbovePlatform(t *testing.T) {
	t.Parallel()
	srv, builder, edge := edgeRig(t, servertest.OpsListing(t, "Builder"))
	for _, line := range []string{
		"fill 4 170 4 15 170 12 stone",
		"setblock 8 171 8 hopper",
		"fill 11 171 8 13 171 8 rail",
		"tick freeze",
		"tick step 1",
	} {
		builder.ChatCommand(line)
	}
	builder.Settle()
	srv.WaitRelights()
	var sky, below uint8
	edge.ReadTicks(srv, 1, func(id int32, data []byte) bool {
		if id == protocol.IDPlayUpdateLight {
			if u := servertest.ReadLightUpdate(t, data); u.X == 0 && u.Z == 0 {
				sky, _ = u.At(8, 172, 8)
				below, _ = u.At(8, 169, 8)
			}
		}
		return false
	})
	if sky != 15 || below >= 15 {
		t.Fatalf("sky light sent above, below the platform = %d, %d, want 15 and under 15", sky, below)
	}
}
