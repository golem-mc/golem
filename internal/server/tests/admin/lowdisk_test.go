package admin

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
)

func lowDiskScene(t *testing.T, free uint64, level int) (srv *server.Server, op, guest *servertest.Client, logs *servertest.SyncBuffer) {
	t.Helper()
	logs = &servertest.SyncBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	cfg.SyncChunkWrites = false
	if err := os.WriteFile(filepath.Join(cfg.LevelName, "region"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	opSetup := servertest.WriteOpsFile(t, servertest.OpRecord{
		UUID:  protocol.OfflineUUID("Admin").String(),
		Name:  "Admin",
		Level: level,
	})
	srv, connect := servertest.Start(t, cfg, opSetup, func(s *server.Server) {
		s.SetFreeSpace(func(string) (uint64, error) { return free, nil })
	})
	op, guest = connect(), connect()
	for _, c := range []*servertest.Client{op, guest} {
		name := "Guest"
		if c == op {
			name = "Admin"
		}
		c.Join(name)
	}
	op.BreakBlock(0, 63, 0)
	op.Settle()
	servertest.HoldTicks(t, srv)
	srv.SetAutoSave(time.Second / 20)
	return srv, op, guest, logs
}

const lowDiskSaveTicks = 5

func isLowDiskWarning(id int32, _ []byte) bool { return id == protocol.IDPlayLowDiskSpaceWarning }

func TestFailedChunkSaveWarnsOperatorsOnLowDisk(t *testing.T) {
	srv, op, guest, logs := lowDiskScene(t, 64<<20-1, 3)
	if data := op.ExpectWithinTicks(srv, lowDiskSaveTicks, protocol.IDPlayLowDiskSpaceWarning); len(data) != 0 {
		t.Errorf("Low Disk Space Warning carried %d bytes, want none", len(data))
	}
	guest.ExpectNoneWithinTicks(srv, 0, isLowDiskWarning)
	if got := logs.String(); !strings.Contains(got, "Low disk space! Might not be able to save the world.") {
		t.Errorf("the log has no low disk space warning:\n%s", got)
	}
}
