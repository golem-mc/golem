package pluginruntime

import "time"

const (
	callFollowUp    = time.Millisecond
	callDrainBudget = 10 * time.Millisecond
)

type tickCall struct {
	fn   func()
	done chan struct{}
}

func (r *Runtime) Call(fn func()) bool {
	if r.OnTick() {
		fn()
		return true
	}
	call := tickCall{fn: fn, done: make(chan struct{})}
	if !r.enqueue(call) {
		return false
	}
	select {
	case <-call.done:
		return true
	case <-r.stopped:
		return false
	}
}

func (r *Runtime) Post(fn func()) { r.enqueue(tickCall{fn: fn}) }

func (r *Runtime) enqueue(call tickCall) bool {
	r.callsMu.Lock()
	defer r.callsMu.Unlock()
	select {
	case <-r.stopped:
		return false
	default:
	}
	r.calls = append(r.calls, call)
	r.callsPending.Store(true)
	select {
	case r.callsQueued <- struct{}{}:
	default:
	}
	return true
}

func (r *Runtime) CallsQueued() <-chan struct{} { return r.callsQueued }

func (r *Runtime) RunCallsBetweenTicks() {
	r.tickGoroutine.Store(getg())
	r.runCalls()
}

func (r *Runtime) drainCalls() {
	if !r.runCalls() {
		return
	}
	deadline := time.Now().Add(callDrainBudget)
	for time.Now().Before(deadline) {
		select {
		case <-r.callsQueued:
		default:
		}
		if !r.callsPending.Load() {
			wait := min(callFollowUp, time.Until(deadline))
			if wait <= 0 {
				return
			}
			timer := time.NewTimer(wait)
			select {
			case <-r.callsQueued:
				timer.Stop()
			case <-timer.C:
				return
			case <-r.stopped:
				timer.Stop()
				return
			}
		}
		if !r.runCalls() {
			return
		}
	}
}

func (r *Runtime) runCalls() (released bool) {
	if !r.callsPending.Load() {
		return false
	}
	r.callsMu.Lock()
	calls := r.calls
	r.calls = nil
	r.callsPending.Store(false)
	r.callsMu.Unlock()
	for _, call := range calls {
		released = released || call.done != nil
		func() {
			if call.done != nil {
				defer close(call.done)
			}
			call.fn()
		}()
	}
	return released
}

func (r *Runtime) stopCalls() {
	r.callsMu.Lock()
	defer r.callsMu.Unlock()
	close(r.stopped)
	r.calls = nil
	r.callsPending.Store(false)
}
