package world

import (
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

// TestBorderJoinLightGolden records the Chunk Data and Update Light packets a
// join sends while the chunks around the spawn join to chunks that hold border
// glowstone. Scaffolding for one review: GOLDEN_RECORD=1 writes the file.
func TestBorderJoinLightGolden(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.ViewDistance = 3
	cfg.LevelName = t.TempDir()
	glow := registry.BlockStates["minecraft:glowstone"]
	stone := registry.BlockStates["minecraft:stone"]
	srv, connect := servertest.Start(t, cfg, func(s *server.Server) {
		w := s.OverworldWorld()
		// An emitter in the chunk west of column -4, saved and unloaded so
		// that it rejoins later carrying its light.
		w.Acquire(world.ChunkPos{X: -5, Z: 0})
		w.SetBlock(-65, 71, 8, glow)
		w.Relight(-65, 8)
		w.Release(world.ChunkPos{X: -5, Z: 0})
		w.FlushSaves()
		for _, p := range []world.ChunkPos{{X: 1, Z: 0}, {X: -1, Z: 0}, {X: 0, Z: 2}, {X: -4, Z: 0}} {
			w.Acquire(p)
		}
		w.SetBlock(16, 70, 8, glow)
		w.SetBlock(-1, 70, 8, glow)
		w.SetBlock(8, 70, 32, glow)
		// Light the emitters before their neighbours join, so block light
		// crosses the borders.
		w.Relight(16, 8)
		w.Relight(-1, 8)
		w.Relight(8, 32)
		// A roof over the west edge of column -4, dark under it until the
		// chunk to its west joins and sky light crosses the border.
		for x := int32(-64); x < -48; x++ {
			for z := range int32(16) {
				w.SetBlock(x, 70, z, stone)
			}
		}
		w.Relight(-64, 0)
		// A wall that stops light entering the chunk south of the spawn.
		for y := int32(60); y < 90; y++ {
			for x := range int32(16) {
				w.SetBlock(x, y, 31, stone)
			}
		}
	})
	c := connect()
	c.Login("Testificate")
	c.Configure()
	// Chunks of equal distance are sent in no fixed order, so Chunk Data is
	// sorted by position; Update Light keeps its arrival order.
	var chunks, lights []string
	blockLit := false
	see := func(id int32, data []byte) {
		if id != protocol.IDPlayChunkData && id != protocol.IDPlayUpdateLight {
			return
		}
		r := protocol.NewReader(data)
		var x, z int32
		if id == protocol.IDPlayChunkData {
			z, x = r.ReadI32(), r.ReadI32()
		} else {
			x, z = r.ReadVarInt(), r.ReadVarInt()
		}
		line := fmt.Sprintf("%#x (%d,%d) %d %x", id, x, z, len(data), sha256.Sum256(data))
		if id == protocol.IDPlayUpdateLight {
			sky, block := r.ReadBitSet(), r.ReadBitSet()
			line += fmt.Sprintf(" sky=%#x block=%#x", sky, block)
			if block != 0 {
				blockLit = true
			}
		}
		if id == protocol.IDPlayChunkData {
			chunks = append(chunks, line)
		} else {
			lights = append(lights, line)
		}
	}
	c.ReadJoin(see)
	c.MarkLoaded()
	c.SettleAndCollect(see)
	// Column -4 is on the border of the view, so loading the chunk west of it
	// sends Update Light for the sky light that crosses into its dark roof.
	servertest.HoldTicks(t, srv)
	srv.OverworldWorld().Acquire(world.ChunkPos{X: -5, Z: 0})
	c.ReadTicks(srv, 1, func(id int32, data []byte) bool { see(id, data); return false })
	if !blockLit {
		t.Error("no Update Light carried block light")
	}
	slices.Sort(chunks)
	got := strings.Join(append(chunks, lights...), "\n") + "\n"
	const path = "testdata/lightjoin_golden.txt"
	if os.Getenv("GOLDEN_RECORD") != "" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("packets differ from the golden:\n got:\n%s\nwant:\n%s", got, want)
	}
}
