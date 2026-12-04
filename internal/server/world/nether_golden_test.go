package world

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

func TestNetherGolden(t *testing.T) {
	for _, r := range []struct {
		seed           int64
		x0, z0, x1, z1 int32
		sum            string
	}{
		{0, -42, -16, -37, -11, "be1341f205d59784d13349f4467e48e2381f191963dad6b170c38fa632a24f06"},
		{5, 0, 0, 7, 7, "198d9227a58d9f64fc18c21f9fffbac120f4ccc3fdd4184d5757b557323c8071"},
		{1, -30, 20, -24, 26, "e23091fb0c56e4e4c5c04200724ec6d8ea745405bb78cde4b14cb4cec6c05ca0"},
		{7, 100, -60, 106, -54, "81d6b25d75b8cd40aa57a584c428c06ae532dc4b93f25a3b23e96b91a99bc156"},
	} {
		w := newTestWorld(t, NewNetherGenerator(r.seed))
		h := sha256.New()
		for cx := r.x0; cx <= r.x1; cx++ {
			for cz := r.z0; cz <= r.z1; cz++ {
				c, _ := w.Acquire(ChunkPos{cx, cz})
				h.Write(w.ChunkPacket(c))
				b, err := fixtureChunkBytes(c)
				if err != nil {
					t.Fatal(err)
				}
				h.Write(b)
			}
		}
		if got := fmt.Sprintf("%x", h.Sum(nil)); got != r.sum {
			t.Errorf("seed %d: digest %s, want %s", r.seed, got, r.sum)
		}
	}
}
