package registry

import "testing"

func TestBlockTables(t *testing.T) {
	if NoteBlockInstrument(BlockZombieHead, BlockStone) != "zombie" || NoteBlockInstrument(BlockAir, BlockStone) != "basedrum" ||
		NoteBlockInstrument(BlockAir, BlockZombieHead) != "harp" {
		t.Error("a head above names the instrument, a head below counts as the harp")
	}
	if got, ok := BlockAnvil.FallingLandEvent(); !ok || got != 1031 || FallingLandEvent["minecraft:anvil"] != 1031 {
		t.Errorf("anvil land event %d %v, want 1031", got, ok)
	}
	if _, ok := BlockStone.FallingBrokenEvent(); ok {
		t.Error("stone plays no falling event")
	}
	if e, ok := Block(BlockCount).FallingLandEvent(); ok || e != 0 || NoteBlockInstrumentOf(Block(BlockCount)) != "harp" {
		t.Error("a Block past the last must read as no event and the harp")
	}
}
