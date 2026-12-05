package metrics

import (
	"math"
	"runtime/metrics"
)

type Memory struct {
	HeapInUse, HeapGoal, Total uint64
	GCCycles                   uint64
	GCPauseP50, GCPauseMax     float64
	GCCPU                      float64
	Goroutines                 uint64
}

var memoryNames = []string{
	"/memory/classes/heap/objects:bytes",
	"/gc/heap/goal:bytes",
	"/memory/classes/total:bytes",
	"/gc/cycles/total:gc-cycles",
	"/sched/pauses/total/gc:seconds",
	"/cpu/classes/gc/total:cpu-seconds",
	"/cpu/classes/total:cpu-seconds",
	"/sched/goroutines:goroutines",
}

func ReadMemory() Memory {
	samples := make([]metrics.Sample, len(memoryNames))
	for i, name := range memoryNames {
		samples[i].Name = name
	}
	metrics.Read(samples)

	u := func(i int) uint64 {
		if samples[i].Value.Kind() != metrics.KindUint64 {
			return 0
		}
		return samples[i].Value.Uint64()
	}
	f := func(i int) float64 {
		if samples[i].Value.Kind() != metrics.KindFloat64 {
			return 0
		}
		return samples[i].Value.Float64()
	}
	m := Memory{
		HeapInUse:  u(0),
		HeapGoal:   u(1),
		Total:      u(2),
		GCCycles:   u(3),
		Goroutines: u(7),
	}
	if samples[4].Value.Kind() == metrics.KindFloat64Histogram {
		h := samples[4].Value.Float64Histogram()
		m.GCPauseP50 = histogramQuantile(h, 0.5)
		m.GCPauseMax = histogramQuantile(h, 1)
	}
	if total := f(6); total > 0 {
		m.GCCPU = f(5) / total
	}
	return m
}

func histogramQuantile(h *metrics.Float64Histogram, q float64) float64 {
	var total uint64
	for _, c := range h.Counts {
		total += c
	}
	if total == 0 {
		return 0
	}
	rank := uint64(math.Ceil(q * float64(total)))
	var seen uint64
	for i, c := range h.Counts {
		seen += c
		if c > 0 && seen >= rank {
			if hi := h.Buckets[i+1]; !math.IsInf(hi, 1) {
				return hi
			}
			return h.Buckets[i]
		}
	}
	return 0
}
