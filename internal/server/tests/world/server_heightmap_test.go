package world

import (
	"math/bits"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// TestChunkPacketCarriesHeightmaps joins a flat world with a torch on the
// ground and a high stone block, then reads the chunk packet's three maps:
// WORLD_SURFACE, MOTION_BLOCKING and MOTION_BLOCKING_NO_LEAVES. The torch's
// column counts only for WORLD_SURFACE, being a block that does not block
// motion, so the two motion maps still read the stone below it. The same
// packet's light is checked to send only the sky sections that are neither
// uniformly lit nor uniformly dark.
func TestChunkPacketCarriesHeightmaps(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg)
	srv.SetLoadedBlock(5, 64, 5, registry.BlockStates["minecraft:torch"])
	srv.SetLoadedBlock(8, 272, 8, registry.BlockStone.DefaultState())

	c := connect()
	c.Login("Testificate")
	c.Configure()

	packet := servertest.ChunkAt(t, c, 0, 0)
	maps, r := servertest.ParseHeightmaps(t, packet)

	// The three types vanilla sends, no more and no fewer.
	for _, typ := range []int32{1, 4, 5} {
		if _, ok := maps[typ]; !ok {
			t.Errorf("chunk packet carries no heightmap of type %d", typ)
		}
	}
	if len(maps) != 3 {
		t.Fatalf("chunk packet carries %d heightmaps, want 3", len(maps))
	}

	// The flat ground tops out at y=63, so a plain column reads 63 - (-64) + 1
	// = 128 in every map.
	for _, i := range []int{0, 16, 8*16 + 9, 255} {
		for _, typ := range []int32{1, 4, 5} {
			if got := maps[typ][i]; got != 128 {
				t.Errorf("heightmap %d column %d = %d, want the ground at 128", typ, i, got)
			}
		}
	}
	for _, typ := range []int32{1, 4, 5} {
		if got := maps[typ][8*16+8]; got != 337 {
			t.Errorf("heightmap %d over the high stone = %d, want 337", typ, got)
		}
	}
	// The torch's column (5, 5), index z*16+x=85: the torch is the highest
	// block, but does not block motion, so only WORLD_SURFACE sees it.
	torch := 5*16 + 5
	if got := maps[1][torch]; got != 129 {
		t.Errorf("WORLD_SURFACE over the torch = %d, want 129", got)
	}
	for _, typ := range []int32{4, 5} {
		if got := maps[typ][torch]; got != 128 {
			t.Errorf("motion heightmap %d over the torch = %d, want the stone at 128", typ, got)
		}
	}

	checkLightMasksConsistent(t, r)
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
	skyMask := servertest.ReadTestBitSet(t, r)
	blockMask := servertest.ReadTestBitSet(t, r)
	emptySky := servertest.ReadTestBitSet(t, r)
	emptyBlock := servertest.ReadTestBitSet(t, r)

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
