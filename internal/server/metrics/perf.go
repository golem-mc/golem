package metrics

import (
	"bytes"
	"runtime/pprof"
	"time"
)

const PerfTicks = 200

type perfRun struct {
	cpu        bytes.Buffer
	startTicks int64
	start      time.Time
	onLimit    func()
}

type PerfReport struct {
	Elapsed    time.Duration
	Ticks      int64
	CPUProfile []byte
	Samples    []int64
}

func (r *Recorder) StartPerf(now time.Time, onLimit func()) (started, busy bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.perf != nil {
		return false, false
	}
	run := &perfRun{startTicks: r.count, start: now, onLimit: onLimit}
	if err := pprof.StartCPUProfile(&run.cpu); err != nil {
		return false, true
	}
	r.perf = run
	return true, false
}

func (r *Recorder) StopPerf(now time.Time) (PerfReport, bool) {
	r.mu.Lock()
	run := r.perf
	if run == nil {
		r.mu.Unlock()
		return PerfReport{}, false
	}
	r.perf = nil
	rep := PerfReport{Elapsed: now.Sub(run.start), Ticks: r.count - run.startTicks}
	for i := min(rep.Ticks, r.held()) - 1; i >= 0; i-- {
		t := r.last(i)
		rep.Samples = append(rep.Samples, t.end-t.start)
	}
	r.mu.Unlock()
	pprof.StopCPUProfile()
	rep.CPUProfile = run.cpu.Bytes()
	return rep, true
}

func (r *Recorder) perfLimit() {
	if run := r.perf; run != nil && run.onLimit != nil && r.count-run.startTicks >= PerfTicks {
		go run.onLimit()
		run.onLimit = nil
	}
}
