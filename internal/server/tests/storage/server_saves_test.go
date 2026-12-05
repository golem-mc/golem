package storage

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/server/world"
)

var saveTestChunks = []world.ChunkPos{
	{X: 5, Z: 5}, {X: -5, Z: 5}, {X: 5, Z: -5}, {X: -5, Z: -5},
}

func netherRegionPath(level string, pos world.ChunkPos) string {
	rx, rz := strconv.Itoa(int(pos.X>>5)), strconv.Itoa(int(pos.Z>>5))
	return filepath.Join(level, "dimensions", "minecraft", "the_nether", "region", "r."+rx+"."+rz+".mca")
}

func queueSaveBacklog(t *testing.T, hold func(x, z int32) func(), mark func(x, y, z int32), n int) {
	t.Helper()
	var releases []func()
	for i := range int32(n) {
		x, z := (40+i)*16+8, int32(200*16+8)
		releases = append(releases, hold(x, z))
		mark(x, 64, z)
	}
	for _, release := range releases {
		release()
	}
}

func TestALeavingPlayersChunksAreSavedBeforeTheConnectionEnds(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	srv, c := servertest.Join(t, cfg, "Saver", servertest.VanillaSaves)

	queueSaveBacklog(t, srv.HoldChunk, func(x, y, z int32) { srv.TouchChunk(x, z) }, 200)
	c.Disconnect()

	for _, pos := range saveTestChunks {
		if _, err := os.Stat(servertest.ChunkRegionPath(cfg.LevelName, pos)); err != nil {
			t.Errorf("the connection has ended but chunk (%d,%d)'s region file is not on disk: %v", pos.X, pos.Z, err)
		}
	}
}
