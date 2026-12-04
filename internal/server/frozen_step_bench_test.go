package server

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
)

// BenchmarkWholeTickFrozenStep measures a frozen game's stepped tick, idle and
// with a fill's relight pending at the step.
func BenchmarkWholeTickFrozenStep(b *testing.B) {
	for _, fill := range []bool{false, true} {
		b.Run(fmt.Sprintf("fill_%v", fill), func(b *testing.B) {
			s, _ := newIdlePlayersBenchServer(b, trackerBenchWatchers)
			s.backstopMu.Lock()
			s.tickRunning = true
			s.backstopMu.Unlock()
			s.tickRate.SetFrozen(true)
			g := world.GroundLevel
			stone := fmt.Sprintf("fill 1 %d 1 3 %d 3 stone", g+20, g+20)
			air := fmt.Sprintf("fill 1 %d 1 3 %d 3 air", g+20, g+20)
			for range 20 {
				s.tick()
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := range b.N {
				if fill {
					if i%2 == 0 {
						s.RunRconLine(stone)
					} else {
						s.RunRconLine(air)
					}
				}
				s.tickRate.Step(1)
				s.tick()
			}
		})
	}
}
