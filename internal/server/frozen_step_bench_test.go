package server

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
)

func BenchmarkWholeTickFrozenStep(b *testing.B) {
	for _, fill := range []bool{false, true} {
		b.Run(fmt.Sprintf("fill_%v", fill), func(b *testing.B) {
			s, clients := newIdlePlayersBenchServer(b, trackerBenchWatchers)
			s.backstopMu.Lock()
			s.tickRunning = true
			s.backstopMu.Unlock()
			s.tickRate.SetFrozen(true)
			spawn := clients[0].player.Position()
			x := (int32(spawn.X)>>4+s.viewDistance.Load())<<4 + 1
			z, y := int32(spawn.Z), int32(world.GroundLevel+20)
			lines := [2]string{
				fmt.Sprintf("fill %d %d %d %d %d %d stone", x, y, z, x+2, y, z+2),
				fmt.Sprintf("fill %d %d %d %d %d %d air", x, y, z, x+2, y, z+2),
			}
			for range 20 {
				s.tick()
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := range b.N {
				if !fill {
					s.tickRate.Step(1)
					s.tick()
					continue
				}
				b.StopTimer()
				hold := make(chan struct{})
				s.relightHold.Store(&hold)
				s.RunRconLine(lines[i%2])
				b.StartTimer()
				s.tickRate.Step(1)
				s.tick()
				b.StopTimer()
				s.relightHold.Store(nil)
				close(hold)
				s.relightWG.Wait()
				b.StartTimer()
				s.tick()
			}
		})
	}
}
