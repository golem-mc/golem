package world

import (
	"bytes"
	"math/bits"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// TestChunkPacketCarriesHeightmaps joins an empty flat world with a torch and
// a high stone block in one chunk, then reads the chunk packet's three maps:
// WORLD_SURFACE, MOTION_BLOCKING and MOTION_BLOCKING_NO_LEAVES. The torch's
// column counts only for WORLD_SURFACE, being a block that does not block
// motion. The adjacent empty chunk sends three maps of zero longs. The same
// packet's light is checked to send only the sky sections that are neither
// uniformly lit nor uniformly dark.
func TestChunkPacketCarriesHeightmaps(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.ViewDistance = config.MinDistance
	cfg.LevelType = "minecraft:flat"
	cfg.GeneratorSettings = `{"layers":[]}`

	srv, connect := servertest.Start(t, cfg)
	srv.SetLoadedBlock(5, 64, 5, registry.BlockStates["minecraft:torch"])
	srv.SetLoadedBlock(8, 272, 8, registry.BlockStone.DefaultState())

	c := connect()
	c.Login("Testificate")
	c.Configure()

	packets := chunksAt(t, c, [2]int32{0, 0}, [2]int32{1, 0})
	maps, r := parseHeightmaps(t, packets[0])

	for _, typ := range []int32{1, 4, 5} {
		if _, ok := maps[typ]; !ok {
			t.Errorf("chunk packet carries no heightmap of type %d", typ)
		}
	}
	if len(maps) != 3 {
		t.Fatalf("chunk packet carries %d heightmaps, want 3", len(maps))
	}

	for _, i := range []int{0, 16, 255} {
		for _, typ := range []int32{1, 4, 5} {
			if got := maps[typ][i]; got != 0 {
				t.Errorf("heightmap %d column %d = %d, want 0", typ, i, got)
			}
		}
	}
	for _, typ := range []int32{1, 4, 5} {
		if got := maps[typ][8*16+8]; got != 337 {
			t.Errorf("heightmap %d over the high stone = %d, want 337", typ, got)
		}
	}
	torch := 5*16 + 5
	if got := maps[1][torch]; got != 129 {
		t.Errorf("WORLD_SURFACE over the torch = %d, want 129", got)
	}
	for _, typ := range []int32{4, 5} {
		if got := maps[typ][torch]; got != 0 {
			t.Errorf("motion heightmap %d over the torch = %d, want 0", typ, got)
		}
	}

	checkLightMasksConsistent(t, r)

	want := []byte{0, 0, 0, 1, 0, 0, 0, 0, 3}
	for _, typ := range []byte{1, 4, 5} {
		want = append(want, typ, 37)
		want = append(want, make([]byte, 37*8)...)
	}
	if got := packets[1][:len(want)]; !bytes.Equal(got, want) {
		t.Errorf("void chunk packet prefix = %x, want %x", got, want)
	}
}

// chunkAt reads through the join and returns the Chunk Data packet for the
// chunk at (cx, cz).
func chunkAt(t *testing.T, c *servertest.Client, cx, cz int32) []byte {
	t.Helper()
	return chunksAt(t, c, [2]int32{cx, cz})[0]
}

// chunksAt returns the Chunk Data packets for the given chunks from one join.
func chunksAt(t *testing.T, c *servertest.Client, coords ...[2]int32) [][]byte {
	t.Helper()
	found := make([][]byte, len(coords))
	c.ReadJoin(func(id int32, data []byte) {
		if id != protocol.IDPlayChunkData {
			return
		}
		r := protocol.NewReader(data)
		cx, cz := r.ReadI32(), r.ReadI32()
		for i, xz := range coords {
			if found[i] == nil && xz == [2]int32{cx, cz} {
				found[i] = data
			}
		}
	})
	for i, f := range found {
		if f == nil {
			t.Fatalf("no chunk data for (%d, %d) in the join", coords[i][0], coords[i][1])
		}
	}
	return found
}

// parseHeightmaps reads the prefixed heightmap array at the head of a chunk
// packet and returns each type's 256 column values, leaving r after them.
func parseHeightmaps(t *testing.T, packet []byte) (map[int32][]int32, *protocol.Reader) {
	t.Helper()
	r := protocol.NewReader(packet)
	r.ReadI32() // chunk x
	r.ReadI32() // chunk z
	count := r.ReadVarInt()
	if count != 3 {
		t.Fatalf("heightmap count = %d, want 3", count)
	}
	bitsPerEntry := bits.Len(uint(384)) // the overworld's 384 blocks
	perLong := 64 / bitsPerEntry
	maps := make(map[int32][]int32, 3)
	for range count {
		typ := r.ReadVarInt()
		longs := r.ReadVarInt()
		if want := int32((256 + perLong - 1) / perLong); longs != want {
			t.Errorf("heightmap %d long count = %d, want %d", typ, longs, want)
		}
		packed := make([]uint64, longs)
		for i := range packed {
			packed[i] = uint64(r.ReadI64())
		}
		if err := r.Err(); err != nil {
			t.Fatalf("heightmap %d: %v", typ, err)
		}
		mask := uint64(1)<<bitsPerEntry - 1
		values := make([]int32, 256)
		for i := range values {
			values[i] = int32(packed[i/perLong] >> ((i % perLong) * bitsPerEntry) & mask)
		}
		maps[typ] = values
	}
	return maps, r
}

// checkLightMasksConsistent walks the light section at the tail of the chunk
// packet (empty block entities) and checks the masks vanilla's rules ask for:
// no section in both a data mask and its empty mask, an array for every bit
// set, and no uniformly lit sky section among them.
func checkLightMasksConsistent(t *testing.T, r *protocol.Reader) {
	t.Helper()
	r.ReadBytes(1 << 24) // the chunk's sections
	if n := r.ReadVarInt(); n != 0 {
		t.Fatalf("chunk carries %d block entities, none expected", n)
	}
	skyMask := readTestBitSet(t, r)
	blockMask := readTestBitSet(t, r)
	emptySky := readTestBitSet(t, r)
	emptyBlock := readTestBitSet(t, r)

	if skyMask&emptySky != 0 {
		t.Error("a section is in both the sky and the empty sky masks")
	}
	if blockMask&emptyBlock != 0 {
		t.Error("a section is in both the block and the empty block masks")
	}
	// The above-world section is uniformly lit: in neither sky mask.
	if skyMask&(1<<25) != 0 || emptySky&(1<<25) != 0 {
		t.Error("uniformly lit above-world section is in a sky mask")
	}

	nSky := r.ReadVarInt()
	if got := int(bits.OnesCount64(skyMask)); int(nSky) != got {
		t.Errorf("sky array count = %d, want %d for the mask", nSky, got)
	}
	if nSky > 4 {
		t.Errorf("flat chunk sent %d sky arrays, want only the mixed sections", nSky)
	}
	for range nSky {
		if arr := r.ReadBytes(2048); len(arr) != 2048 {
			t.Fatalf("sky array length = %d, want 2048", len(arr))
		}
	}
	nBlock := r.ReadVarInt()
	if got := int(bits.OnesCount64(blockMask)); int(nBlock) != got {
		t.Errorf("block array count = %d, want %d for the mask", nBlock, got)
	}
	for range nBlock {
		if arr := r.ReadBytes(2048); len(arr) != 2048 {
			t.Fatalf("block array length = %d, want 2048", len(arr))
		}
	}
	if err := r.Err(); err != nil {
		t.Fatalf("light section: %v", err)
	}
	if r.Remaining() != 0 {
		t.Errorf("light section has %d bytes left over", r.Remaining())
	}
}

// readTestBitSet reads a BitSet field and returns its low 64 bits.
func readTestBitSet(t *testing.T, r *protocol.Reader) uint64 {
	t.Helper()
	v := r.ReadBitSet()
	if err := r.Err(); err != nil {
		t.Fatalf("BitSet: %v", err)
	}
	return v
}
