package world

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/registry"
)

func TestVoidHeightmapsMatchGeneralPacker(t *testing.T) {
	for _, name := range []string{EndName, NetherName} {
		w := &World{dim: dimensionShapes[name]}
		got := w.encodeHeightmaps(newChunk(0, 0))
		want := packHeightmaps(new([3][sectionSize * sectionSize]uint64), heightmapBits(w.dim.height))
		if !bytes.Equal(got, want) {
			t.Fatalf("%s: void payload differs from the general packer", name)
		}
	}
}

func TestEncodeHeightmapsMatchesFullScan(t *testing.T) {
	stone := registry.BlockStates["minecraft:stone"]
	cases := []struct {
		name string
		dim  string
		y    int32
		set  bool
	}{
		{"empty overworld", DimensionName, 0, false},
		{"empty end", EndName, 0, false},
		{"end below floor", EndName, -10, true},
		{"end y0", EndName, 0, true},
		{"overworld y0", DimensionName, 0, true},
	}
	for _, tc := range cases {
		w := &World{dim: dimensionShapes[tc.dim]}
		c := newChunk(0, 0)
		if tc.set {
			c.SetBlock(3, tc.y, 5, stone)
		}
		var values [3][sectionSize * sectionSize]uint64
		ceiling := w.dim.minY + w.dim.height - 1
		for lx := range int32(sectionSize) {
			for lz := range int32(sectionSize) {
				s, m, n := w.heightmapColumnBelow(c, lx, lz, ceiling)
				i := int(lz*sectionSize + lx)
				values[0][i], values[1][i], values[2][i] = uint64(s), uint64(m), uint64(n)
			}
		}
		want := packHeightmaps(&values, heightmapBits(w.dim.height))
		if got := w.encodeHeightmaps(c); !bytes.Equal(got, want) {
			t.Errorf("%s: payload differs from a full-height scan", tc.name)
		}
	}
}
