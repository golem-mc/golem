package blockchanges

import (
	"bytes"
	"os"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestCompressedBorderLightMatchesGolden(t *testing.T) {
	cfg := servertest.BlockTestConfig()
	cfg.NetworkCompressionThreshold = 256
	srv, connect := servertest.Start(t, cfg)
	watchers := []*servertest.Client{
		servertest.JoinAtViewEdge(t, srv, connect, "EastOne"),
		servertest.JoinAtViewEdge(t, srv, connect, "EastTwo"),
	}
	servertest.HoldTicks(t, srv)
	srv.WaitRelights()
	servertest.RunTicks(t, srv, 1)
	for _, watcher := range watchers {
		watcher.Settle()
	}

	// This torch's light stays in chunk (0, 0), on both players' view border.
	srv.SetBlockAndTell(8, 64, 8, registry.BlockRedstoneTorch.DefaultState())
	srv.WaitRelights()
	servertest.RunTicks(t, srv, 1)

	var capture protocol.Buffer
	for i, watcher := range watchers {
		count := 0
		watcher.ReadTicks(srv, 0, func(id int32, data []byte) bool {
			if id != protocol.IDPlayUpdateLight {
				return false
			}
			x, z, _, _, _, _ := lightMasks(t, data)
			if x != 0 || z != 0 || len(data) < cfg.NetworkCompressionThreshold {
				t.Fatalf("watcher %d received %d bytes of light for chunk (%d, %d), want a compressed update for (0, 0)", i+1, len(data), x, z)
			}
			count++
			capture.PutVarInt(id)
			capture.PutBytes(data)
			return false
		})
		if count != 1 {
			t.Fatalf("watcher %d received %d Update Light packets, want 1", i+1, count)
		}
	}

	const golden = "testdata/border-light.bin"
	if os.Getenv("GOLEM_RECORD_LIGHT_GOLDEN") == "1" {
		if err := os.WriteFile(golden, capture.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(capture.Bytes(), want) {
		t.Fatalf("Update Light capture differs from golden (got %d bytes, want %d)", len(capture.Bytes()), len(want))
	}
}
