package pluginruntime

import (
	"sync"
	"sync/atomic"
)

type connectionTasks struct {
	pending atomic.Bool
	mu      sync.Mutex
	queue   []func()
}

func (r *Runtime) Enqueue(fn func()) {
	q := &r.connections
	q.mu.Lock()
	q.queue = append(q.queue, fn)
	q.pending.Store(true)
	q.mu.Unlock()
}

func (r *Runtime) runConnections() {
	q := &r.connections
	if !q.pending.Load() {
		return
	}
	q.mu.Lock()
	queue := q.queue
	q.queue = nil
	q.pending.Store(false)
	q.mu.Unlock()
	for _, fn := range queue {
		fn()
	}
}
