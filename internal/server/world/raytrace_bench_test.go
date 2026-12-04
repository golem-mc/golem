package world

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

// BenchmarkSeaPickleOutline measures geometry construction on an outline cache miss.
func BenchmarkSeaPickleOutline(b *testing.B) {
	block := registry.BlockSeaPickle
	var states [4]uint16
	for i := range states {
		state, ok := registry.WithInt(block.DefaultState(), registry.PropPickles, i+1)
		if !ok {
			b.Fatalf("no sea pickle state with %d pickles", i+1)
		}
		states[i] = state
	}
	i := 0
	for b.Loop() {
		state := states[i]
		_, props, _ := registry.BlockStateName(state)
		outlineOf(state, block, props)
		i = (i + 1) % len(states)
	}
}
