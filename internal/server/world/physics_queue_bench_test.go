package world

import (
	"strconv"
	"testing"

	"github.com/golem-mc/golem/registry"
)

// BenchmarkRedstoneDueChecks probes the same clock cells while the collected
// batch grows with unrelated visits.
func BenchmarkRedstoneDueChecks(b *testing.B) {
	blocks := [...]registry.Block{registry.BlockComparator, registry.BlockRepeater, registry.BlockRedstoneTorch}
	var clocks [192]blockBook
	for i := range clocks {
		clocks[i] = blockBook{blockKey{int32(i), 64, 0}, blocks[i%len(blocks)]}
	}
	for _, pending := range []int{100, maxBlockTicksPerTick - len(clocks)} {
		b.Run(strconv.Itoa(pending), func(b *testing.B) {
			p := &Physics{collected: make([]scheduledTick, 0, len(clocks)+pending)}
			for _, clock := range clocks {
				p.collected = append(p.collected, scheduledTick{pos: clock.pos, block: clock.block})
			}
			for i := range pending {
				p.collected = append(p.collected, scheduledTick{pos: blockKey{int32(i), 64, 1}, block: blocks[i%len(blocks)]})
			}
			if first := clocks[0]; !p.willBlockTick(first.pos, first.block) {
				b.Fatal("missing visit")
			}
			b.ReportAllocs()
			for b.Loop() {
				for _, c := range clocks {
					if !p.willBlockTick(c.pos, c.block) || p.willBlockTick(c.pos, registry.BlockObserver) {
						b.Fatal("wrong scheduled tick lookup")
					}
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*2*len(clocks)), "ns/check")
		})
	}
}

func BenchmarkComparatorDistantFluidTicks(b *testing.B) {
	for _, n := range []int32{0, 4096, 65536} {
		b.Run(strconv.Itoa(int(n)), func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { w.Close() })
			p := NewPhysics(w)
			p.mu.Lock()
			defer p.mu.Unlock()
			water := fluidTypeOf(fluidHolding(waterByLevel[0]))
			for i := range n {
				p.insertTick(scheduledTick{pos: blockKey{16 + i%256, 64, i / 256}, fluid: water, due: 200, priority: tickPriorityNormal})
			}
			state := registry.BlockComparator.DefaultState()
			b.ReportAllocs()
			for b.Loop() {
				p.comparatorCheckTickOnNeighbor(0, 64, 0, state, 100)
			}
		})
	}
}

// BenchmarkScheduledTickQueue books 4096 stone visits and pops them next tick;
// stone visits do nothing, leaving the scheduling cost.
func BenchmarkScheduledTickQueue(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { w.Close() })
	for cx := range int32(4) {
		for cz := range int32(4) {
			w.Acquire(ChunkPos{X: cx, Z: cz})
		}
	}
	w.FlushLighting()
	p := NewPhysics(w)
	var now int64
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		now++
		p.mu.Lock()
		for x := range int32(64) {
			for z := range int32(64) {
				p.schedule(x, GroundLevel-2, z, now)
			}
		}
		p.mu.Unlock()
		p.Tick(now)
	}
	b.StopTimer()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/4096, "ns/visit")
}

func BenchmarkFluidBudgetBacklog(b *testing.B) {
	for _, visits := range []int{65536, 131072} {
		b.Run(strconv.Itoa(visits), func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { w.Close() })
			w.Acquire(ChunkPos{})
			w.Acquire(ChunkPos{X: 1})
			w.FlushLighting()

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				b.StopTimer()
				p := NewPhysics(w)
				bookStaleLavaVisits(p, visits)
				b.StartTimer()
				p.Tick(1)
				b.StopTimer()
				if got, want := len(p.queues[fluidTickKind]), visits-65536; got != want {
					b.Fatalf("fluid visits left = %d, want %d", got, want)
				}
			}
		})
	}
}

func bookStaleLavaVisits(p *Physics, visits int) {
	for i := range int32(visits) {
		pos := blockKey{i & 31, (i >> 9) - 64, (i >> 5) & 15}
		p.insertTick(scheduledTick{pos: pos, fluid: lavaFluidType, due: 1, priority: tickPriorityNormal})
	}
}

// BenchmarkScheduledTickQueueHeld ticks with 4096 due visits in chunks the
// tick filter refuses; they must cost nothing per tick while held.
func BenchmarkScheduledTickQueueHeld(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { w.Close() })
	for cx := range int32(4) {
		for cz := range int32(4) {
			w.Acquire(ChunkPos{X: cx, Z: cz})
		}
	}
	w.FlushLighting()
	p := NewPhysics(w)
	p.SetTickFilter(func(ChunkPos) bool { return false }, true)
	p.mu.Lock()
	for x := range int32(64) {
		for z := range int32(64) {
			p.schedule(x, GroundLevel-2, z, 1)
		}
	}
	p.mu.Unlock()
	var now int64 = 1
	p.Tick(now)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		now++
		p.Tick(now)
	}
}

// BenchmarkScheduledDirtPathTick books 4096 dirt path ticks and pops them next
// tick, so the path's own dispatch branch runs.
func BenchmarkScheduledDirtPathTick(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { w.Close() })
	for cx := range int32(4) {
		for cz := range int32(4) {
			w.Acquire(ChunkPos{X: cx, Z: cz})
		}
	}
	w.FlushLighting()
	p := NewPhysics(w)
	var now int64
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		now++
		b.StopTimer()
		for x := range int32(64) {
			for z := range int32(64) {
				w.SetBlock(x, GroundLevel-2, z, registry.BlockDirtPath.DefaultState())
			}
		}
		b.StartTimer()
		p.mu.Lock()
		for x := range int32(64) {
			for z := range int32(64) {
				p.scheduleSoil(scheduledTick{pos: blockKey{x, GroundLevel - 2, z}, block: registry.BlockDirtPath, due: now})
			}
		}
		p.mu.Unlock()
		p.Tick(now)
	}
	b.StopTimer()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/4096, "ns/visit")
}

// BenchmarkDistantComparatorTouches touches 1,024 hoppers per tick, with no
// comparator and with one outside every hopper's reach.
func BenchmarkDistantComparatorTouches(b *testing.B) {
	for _, name := range []string{"empty", "distant"} {
		b.Run(name, func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { w.Close() })
			for cx := range int32(2) {
				for cz := range int32(2) {
					w.Acquire(ChunkPos{X: cx, Z: cz})
				}
			}
			w.Acquire(ChunkPos{X: 12, Z: 0})
			hopper := registry.BlockHopper.DefaultState()
			for x := range int32(32) {
				for z := range int32(32) {
					w.SetBlock(x, 64, z, hopper)
				}
			}
			if name == "distant" {
				w.SetBlock(192, 64, 0, registry.BlockComparator.DefaultState())
			}
			w.FlushLighting()
			p := NewPhysics(w)
			var now int64
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				w.TickTime()
				now++
				for x := range int32(32) {
					for z := range int32(32) {
						w.Touch(x, 64, z)
					}
				}
				p.Tick(now)
			}
		})
	}
}
