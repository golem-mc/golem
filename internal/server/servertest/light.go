package servertest

import (
	"math/bits"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

// LightUpdate is a decoded Update Light payload.
type LightUpdate struct {
	X, Z                             int32
	Sky, Block, EmptySky, EmptyBlock uint64
	skies, blocks                    [][]byte
}

// ReadLightUpdate decodes an Update Light payload.
func ReadLightUpdate(t *testing.T, data []byte) LightUpdate {
	t.Helper()
	r := protocol.NewReader(data)
	u := LightUpdate{X: r.ReadVarInt(), Z: r.ReadVarInt()}
	u.Sky, u.Block = ReadTestBitSet(t, r), ReadTestBitSet(t, r)
	u.EmptySky, u.EmptyBlock = ReadTestBitSet(t, r), ReadTestBitSet(t, r)
	for _, arrays := range []*[][]byte{&u.skies, &u.blocks} {
		*arrays = make([][]byte, r.ReadVarInt())
		for i := range *arrays {
			if (*arrays)[i] = r.ReadBytes(2048); len((*arrays)[i]) != 2048 {
				t.Fatalf("light array %d length = %d, want 2048", i, len((*arrays)[i]))
			}
		}
	}
	if err := r.Err(); err != nil {
		t.Fatalf("update light payload: %v", err)
	}
	return u
}

// At returns the sky and block light the payload carries for a block, 0 for a
// section named in no mask.
func (u LightUpdate) At(x, y, z int32) (sky, block uint8) {
	// A light section is 16 tall, one extra below the world (minimum Y -64).
	section := int((y+64)/16) + 1
	return nibbleIn(u.skies, u.Sky, section, x, y, z), nibbleIn(u.blocks, u.Block, section, x, y, z)
}

func nibbleIn(arrays [][]byte, mask uint64, section int, x, y, z int32) uint8 {
	if mask&(1<<section) == 0 {
		return 0
	}
	arr := arrays[bits.OnesCount64(mask&(1<<section-1))]
	i := (y+64)&15<<8 | z&15<<4 | x&15
	return arr[i/2] >> (i & 1 * 4) & 15
}
