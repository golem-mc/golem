package world

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"github.com/golem-mc/golem/internal/server/servertest"
	"os"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func seedChunkFile(t *testing.T, path string, pos world.ChunkPos, inhabited int64) {
	t.Helper()
	sections := make([]nbt.Tag, 0, 8)
	for y := int32(-4); y < 4; y++ {
		sections = append(sections, nbt.Compound{
			"Y": nbt.Byte(y),
			"block_states": nbt.Compound{
				"palette": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
					nbt.Compound{"Name": nbt.String("minecraft:stone")},
				}},
			},
			"biomes": nbt.Compound{
				"palette": nbt.List{Elem: nbt.TypeString, Items: []nbt.Tag{
					nbt.String("minecraft:plains"),
				}},
			},
		})
	}
	root := nbt.Compound{
		"DataVersion":   nbt.Int(4903), // the 26.2 world version, an older save than this server stamps
		"xPos":          nbt.Int(pos.X),
		"yPos":          nbt.Int(-4),
		"zPos":          nbt.Int(pos.Z),
		"Status":        nbt.String("minecraft:full"),
		"LastUpdate":    nbt.Long(0),
		"InhabitedTime": nbt.Long(inhabited),
		"sections":      nbt.List{Elem: nbt.TypeCompound, Items: sections},
		"block_ticks":   nbt.List{Elem: nbt.TypeCompound},
		"fluid_ticks":   nbt.List{Elem: nbt.TypeCompound},
		"Heightmaps":    nbt.Compound{},
		"blending_data": nbt.Compound{"min_section": nbt.Int(-4), "max_section": nbt.Int(20)},
	}

	data, err := nbt.Encode("", root)
	if err != nil {
		t.Fatalf("encode chunk (%d,%d): %v", pos.X, pos.Z, err)
	}
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	if _, err := zw.Write(data); err != nil {
		t.Fatalf("compress chunk (%d,%d): %v", pos.X, pos.Z, err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("compress chunk (%d,%d): %v", pos.X, pos.Z, err)
	}

	record := make([]byte, 0, compressed.Len()+5)
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(compressed.Len()+1))
	record = append(record, length[:]...)
	record = append(record, 2) // zlib
	record = append(record, compressed.Bytes()...)
	sectors := (len(record) + 4095) / 4096

	file := make([]byte, 8192+sectors*4096)
	entry := (int(pos.X&31) + int(pos.Z&31)*32) * 4
	binary.BigEndian.PutUint32(file[entry:], uint32(2<<8|sectors))
	copy(file[8192:], record)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create region dir: %v", err)
	}
	if err := os.WriteFile(path, file, 0o644); err != nil {
		t.Fatalf("write region file: %v", err)
	}
}

func savedInhabitedTime(t *testing.T, path string, pos world.ChunkPos) int64 {
	t.Helper()
	root := servertest.ReadBlockChunkNBT(t, path, pos)
	got, ok := nbt.Get[nbt.Long](root, "InhabitedTime")
	if !ok {
		t.Fatalf("chunk (%d,%d) in %s carries no InhabitedTime", pos.X, pos.Z, path)
	}
	return int64(got)
}

func TestInhabitedTimeAdvancesAChunkAPlayerStandsIn(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()

	srv, connect := servertest.Start(t, cfg, servertest.VanillaSaves)
	srv.StopTick()
	connect().Join("Prey")

	for range 25 {
		srv.RunTick()
	}
	srv.Shutdown()

	near := world.ChunkPos{X: 1}
	if got := savedInhabitedTime(t, servertest.ChunkRegionPath(cfg.LevelName, near), near); got != 25 {
		t.Errorf("InhabitedTime after the first run = %d, want 25: one tick of the loop a tick of age", got)
	}

	restarted := *cfg
	again, reconnect := servertest.Start(t, &restarted)
	again.StopTick()
	reconnect().Join("Prey")

	for range 15 {
		again.RunTick()
	}
	again.SetBlockInDimension(world.DimensionName, 24, 100, 8, registry.BlockStates["minecraft:stone"])
	again.Shutdown()

	if got := savedInhabitedTime(t, servertest.ChunkRegionPath(restarted.LevelName, near), near); got != 40 {
		t.Errorf("InhabitedTime after the second run = %d, want 40: the 25 the reload read and the 15 the run added", got)
	}
}

func TestInhabitedTimeRefreshesLoadedChunksWithSpawningDisabled(t *testing.T) {
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = 2
	srv, _ := servertest.Join(t, cfg, "Alice", func(srv *server.Server) {
		servertest.FreezeUntilHeld(t, srv)
		srv.OverworldWorld().SetBoolRule(world.RuleSpawnMobs, false)
	})
	servertest.HoldTicks(t, srv)
	w := srv.OverworldWorld()
	servertest.RunTicks(t, srv, 1)

	for _, pos := range []world.ChunkPos{{X: 6}, {Z: 6}} {
		if w.ChunkLoaded(pos) {
			t.Fatalf("chunk %v is already loaded", pos)
		}
		w.Acquire(pos)
		x, z := pos.X*16, pos.Z*16
		before := w.InhabitedTime(x, z)
		servertest.RunTicks(t, srv, 1)
		if got := w.InhabitedTime(x, z); got != before+1 {
			t.Errorf("inhabited time in %v after one tick = %d, want %d", pos, got, before+1)
		}
		w.Release(pos)
		w.FlushSaves()
		if w.ChunkLoaded(pos) {
			t.Fatalf("released chunk %v stayed loaded", pos)
		}
	}
}

func TestAnUnchangedChunksAgeAloneIsNotSaved(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()
	spawn := world.ChunkPos{}
	seedChunkFile(t, servertest.ChunkRegionPath(cfg.LevelName, spawn), spawn, 500)

	srv, connect := servertest.Start(t, cfg, servertest.VanillaSaves)
	srv.StopTick()
	connect().Join("Prey")

	for range 25 {
		srv.RunTick()
	}
	srv.Shutdown()

	if got := savedInhabitedTime(t, servertest.ChunkRegionPath(cfg.LevelName, spawn), spawn); got != 500 {
		t.Errorf("InhabitedTime on disk = %d, want the 500 the file held", got)
	}
}

func TestALocalDifficultyRisesWithAChunkLongInhabited(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig()
	cfg.LevelName = t.TempDir()

	longLived := world.ChunkPos{X: 4, Z: 4}
	seedChunkFile(t, servertest.ChunkRegionPath(cfg.LevelName, longLived), longLived, 7_200_000)

	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Prey"))
	srv.SetDifficulty(3) // hard
	c := connect()
	playerID := c.JoinAs("Prey")
	c.MoveTo(66.5, 64, 66.5, 0, 0)
	c.Settle()

	husk := srv.SpawnMobSeeded("minecraft:husk", 70.5, 64, 70.5, 1)
	if hand := srv.MobMainHand(husk); hand.ItemID != 0 {
		t.Fatalf("the husk spawned holding item %d, want an empty hand", hand.ItemID)
	}

	hunger := false
	c.ReadTicksSkipping(srv, servertest.HostileTicks, servertest.HostileSkip, func(id int32, data []byte) bool {
		if id != protocol.IDPlayUpdateMobEffect {
			return false
		}
		got := servertest.MobEffectFor(data)
		if got.Entity != playerID {
			return false
		}
		hunger = true
		if got.Effect != registry.MustMobEffect("minecraft:hunger") || got.Amplifier != 0 || got.Duration != 700 {
			t.Errorf("the husk's blow gave %+v, want hunger I for 700 ticks of the chunk's local difficulty", got)
		}
		return true
	})
	if !hunger {
		t.Error("the husk's blow never gave its hunger")
	}
	c.Disconnect()
}
