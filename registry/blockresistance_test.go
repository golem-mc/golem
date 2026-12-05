package registry

import "testing"

func TestBlockExplosionResistance(t *testing.T) {
	for b, want := range map[Block]float64{BlockAir: 0, BlockStone: 6, BlockObsidian: 1200, BlockCount: 0, ^Block(0): 0} {
		if got := b.ExplosionResistance(); got != want {
			t.Errorf("block %d resistance = %g, want %g", b, got, want)
		}
	}
}
