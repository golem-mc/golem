package metrics

import (
	"slices"
	"sync"
	"time"
)

const TickStatsSpan = 100

const historyLen = 15*60*20 + 200

const (
	cpuEvery = time.Second
	cpuLen   = 15*60 + 2
)

const noTick = -1

type tickTime struct {
	prevStart, start, end int64
}

type cpuSample struct {
	wall, cpu int64
}

type Recorder struct {
	mu     sync.Mutex
	epoch  time.Time
	target time.Duration

	ticks     [historyLen]tickTime
	count     int64
	lastStart int64

	profiling    bool
	profileTicks int64
	profileStart time.Time

	perf *perfRun

	cpu      [cpuLen]cpuSample
	cpuCount int64
	nextCPU  int64
}

func NewRecorder(target time.Duration) *Recorder {
	return &Recorder{epoch: time.Now(), target: target, lastStart: noTick}
}

func (r *Recorder) Target() time.Duration { return r.target }

func (r *Recorder) Tick(start, end time.Time) {
	s, e := start.Sub(r.epoch).Nanoseconds(), end.Sub(r.epoch).Nanoseconds()
	r.mu.Lock()
	r.ticks[r.count%historyLen] = tickTime{prevStart: r.lastStart, start: s, end: e}
	r.count++
	r.lastStart = s
	r.perfLimit()
	if e >= r.nextCPU {
		if cpu, ok := processCPU(); ok {
			r.cpu[r.cpuCount%cpuLen] = cpuSample{wall: e, cpu: cpu}
			r.cpuCount++
		}
		r.nextCPU = e + cpuEvery.Nanoseconds()
	}
	r.mu.Unlock()
}

func (r *Recorder) StartProfile(now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.profiling {
		return false
	}
	r.profiling, r.profileTicks, r.profileStart = true, r.count, now
	return true
}

func (r *Recorder) StopProfile(now time.Time) (elapsed time.Duration, ticks int64, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.profiling {
		return 0, 0, false
	}
	r.profiling = false
	return now.Sub(r.profileStart), r.count - r.profileTicks, true
}

func (r *Recorder) last(i int64) tickTime {
	return r.ticks[(r.count-1-i)%historyLen]
}

func (r *Recorder) held() int64 {
	return min(r.count, historyLen)
}

func (r *Recorder) TickTimes() (samples [TickStatsSpan]int64, average int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var sum int64
	for i := range min(r.count, TickStatsSpan) {
		t := r.last(i)
		samples[i] = t.end - t.start
		sum += samples[i]
	}
	return samples, sum / min(TickStatsSpan, max(r.count, 1))
}

func (r *Recorder) DebugSample(now time.Time) (sample [4]int64, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.count == 0 {
		return sample, false
	}
	t := r.last(0)
	full := now.Sub(r.epoch).Nanoseconds() - t.start
	tick := t.end - t.start
	return [4]int64{full, tick, 0, max(full-tick, 0)}, true
}

func (r *Recorder) window(window time.Duration, f func(tickTime)) {
	if r.count == 0 {
		return
	}
	ref := r.last(0).start
	for i := range r.held() {
		t := r.last(i)
		if ref-t.end > window.Nanoseconds() {
			return
		}
		f(t)
	}
}

func (r *Recorder) TPS(window time.Duration) float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	var n, total int64
	r.window(window, func(t tickTime) {
		n++
		if t.prevStart == noTick {
			total += max(r.target.Nanoseconds(), t.end-t.start)
		} else {
			total += t.start - t.prevStart
		}
	})
	if n == 0 || total <= 0 {
		return float64(time.Second) / float64(r.target)
	}
	return float64(n) / (float64(total) / float64(time.Second))
}

func (r *Recorder) Durations(window time.Duration) []int64 {
	r.mu.Lock()
	d := make([]int64, 0, r.held())
	r.window(window, func(t tickTime) { d = append(d, t.end-t.start) })
	r.mu.Unlock()
	slices.Sort(d)
	return d
}

func (r *Recorder) ProcessCPU(window time.Duration, now time.Time) (float64, bool) {
	cpuNow, ok := processCPU()
	if !ok {
		return 0, false
	}
	wallNow := now.Sub(r.epoch).Nanoseconds()
	r.mu.Lock()
	var from cpuSample
	found := false
	for i := range min(r.cpuCount, cpuLen) {
		s := r.cpu[(r.cpuCount-1-i)%cpuLen]
		if wallNow-s.wall > window.Nanoseconds() {
			break
		}
		from, found = s, true
	}
	r.mu.Unlock()
	if !found || wallNow <= from.wall {
		return 0, false
	}
	return float64(cpuNow-from.cpu) / float64(wallNow-from.wall) / float64(numCPU()), true
}
