package rules

import (
	"testing"
)

func TestGoatHornInstrumentMatchesJavaRandom(t *testing.T) {
	var id [16]byte
	if got := GoatHornInstrument(id, false); got != "minecraft:seek_goat_horn" {
		t.Errorf("regular horn of the nil uuid = %s, want the third of the tag", got)
	}
	if got := GoatHornInstrument(id, true); got != "minecraft:yearn_goat_horn" {
		t.Errorf("screaming horn of the nil uuid = %s, want the third of the tag", got)
	}
}
