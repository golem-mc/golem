package world

import "testing"

// TestGenerateJigsawOnFlatGround checks that a jigsaw assembly on a superflat
// world is projected onto the flat ground (y -61), not onto sea level: seed 3
// reaches y -55 with the flat ground and stops at y -58 with sea level.
// vanilla: JigsawPlacement.generateJigsaw, FlatLevelSource.getBaseHeight
func TestGenerateJigsawOnFlatGround(t *testing.T) {
	t.Parallel()
	w := newTestWorld(t, newFlatGenerator("minecraft:plains", []flatLayer{{state: stoneState, height: 3}}))
	for cx := int32(-6); cx <= 6; cx++ {
		for cz := int32(-6); cz <= 6; cz++ {
			w.Acquire(ChunkPos{cx, cz})
		}
	}
	changes, _, placed := w.GenerateJigsaw("minecraft:village/plains/town_centers", "minecraft:bottom", 4, 3, 8, -60, 8, false)
	if placed != StructurePlaced {
		t.Fatalf("placement = %v, want StructurePlaced", placed)
	}
	lo, hi := int32(1<<30), int32(-1<<30)
	for _, c := range changes {
		lo, hi = min(lo, c.Y), max(hi, c.Y)
	}
	if lo < -62 || hi < -55 {
		t.Errorf("blocks span y %d..%d, want within -62..-55 and reaching -55", lo, hi)
	}
}
