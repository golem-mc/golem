package explosions

import (
	"strconv"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

const burnWindow = 240

var burnSitePillars = [][2]int32{
	{4, 4}, {12, 4}, {20, 4}, {28, 4},
	{4, 12}, {12, 12}, {20, 12}, {28, 12},
	{4, 20}, {12, 20}, {20, 20}, {28, 20},
	{4, 28}, {12, 28}, {20, 28}, {28, 28},
}

const fillFeedbackWait = time.Minute

func fillCmd(t *testing.T, c *servertest.Client, x0, y0, z0, x1, y1, z1 int32, block, mode string, count int64) {
	t.Helper()
	command := "fill " +
		strconv.FormatInt(int64(x0), 10) + " " + strconv.FormatInt(int64(y0), 10) + " " +
		strconv.FormatInt(int64(z0), 10) + " " +
		strconv.FormatInt(int64(x1), 10) + " " + strconv.FormatInt(int64(y1), 10) + " " +
		strconv.FormatInt(int64(z1), 10) + " " + block
	if mode != "" {
		command += " " + mode
	}
	c.ChatCommand(command)
	servertest.AwaitCommandFeedbackTextWithin(t, c, fillFeedbackWait, "commands.fill.success",
		protocol.Text{Number: &count})
}

func buildLagSite(t *testing.T, c *servertest.Client) {
	t.Helper()
	fillCmd(t, c, 0, 64, 0, 31, 64, 31, "minecraft:oak_planks", "", 1024)
	for _, p := range burnSitePillars {
		fillCmd(t, c, p[0]-2, 67, p[1]-2, p[0]+2, 70, p[1]+2,
			"minecraft:oak_leaves[persistent=true]", "", 100)
		fillCmd(t, c, p[0], 66, p[1], p[0], 70, p[1], "minecraft:oak_log", "", 5)
	}
}

func countPackets(t *testing.T, srv *server.Server, c *servertest.Client, n int) (blockUpdates, sectionBlocks, lightUpdates int, saw bool) {
	t.Helper()
	c.ReadTicks(srv, n, func(id int32, _ []byte) bool {
		saw = true
		switch id {
		case protocol.IDPlayBlockUpdate:
			blockUpdates++
		case protocol.IDPlaySectionBlocks:
			sectionBlocks++
		case protocol.IDPlayUpdateLight:
			lightUpdates++
		}
		return false
	})
	return
}

func drainUntilQuiet(t *testing.T, srv *server.Server, c *servertest.Client) (blockUpdates, sectionBlocks, lightUpdates int) {
	t.Helper()
	servertest.HoldTicks(t, srv)
	srv.SetTickFrozen(true)
	defer func() {
		srv.StopTick()
		srv.SetTickFrozen(false)
	}()
	for range 200 {
		bu, sb, lu, saw := countPackets(t, srv, c, 8)
		blockUpdates, sectionBlocks, lightUpdates = blockUpdates+bu, sectionBlocks+sb, lightUpdates+lu
		if !saw {
			return blockUpdates, sectionBlocks, lightUpdates
		}
	}
	t.Fatal("packets kept arriving for the whole drain")
	return
}

const (
	burnChanges      = 364
	burnRelightRatio = 2
)

const burnSeed = 4
