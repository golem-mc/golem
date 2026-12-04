package world

import (
	"bytes"
	"testing"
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
