package world

import (
	"container/heap"
	"log/slog"
	"runtime"
	"runtime/debug"
	"sync"
)

type executors struct {
	chunkSem   chan struct{}
	ioSem      chan struct{}
	chunkWg    sync.WaitGroup
	chunkMu    sync.Mutex
	chunkQueue chunkTasks
	chunkSeq   uint64
	ioWg       sync.WaitGroup

	// still asks for chunks. mu guards stopped.
	mu      sync.RWMutex
	stopped bool
}

func newExecutors() *executors {
	cores := runtime.GOMAXPROCS(0)
	chunk := chunkRunnerLimit(cores)
	io := max(1, min(cores/4, 2))
	return &executors{
		chunkSem: make(chan struct{}, chunk),
		ioSem:    make(chan struct{}, io),
	}
}

// is bumped under the same lock, and an inline run never touches it.
func (e *executors) submit(sem chan struct{}, wg, done *sync.WaitGroup, task func()) {
	e.mu.RLock()
	if e.stopped {
		e.mu.RUnlock()
		task()
		return
	}
	wg.Add(1)
	if done != nil {
		done.Add(1)
	}
	e.mu.RUnlock()
	go func() {
		defer wg.Done()
		if done != nil {
			defer done.Done()
		}
		sem <- struct{}{}
		defer func() { <-sem }()
		runPoolTask(task)
	}()
}

func runPoolTask(task func()) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("world task panicked", "panic", p, "stack", string(debug.Stack()))
		}
	}()
	task()
}

func (e *executors) submitChunk(task func()) {
	e.queueChunk(task, 0)
}

func (e *executors) queueChunk(task func(), priority int) *chunkTask {
	queued := &chunkTask{run: task, priority: priority, index: -1}
	e.mu.RLock()
	if e.stopped {
		e.mu.RUnlock()
		task()
		return queued
	}
	e.chunkWg.Add(1)
	e.chunkMu.Lock()
	queued.seq = e.chunkSeq
	e.chunkSeq++
	heap.Push(&e.chunkQueue, queued)
	start := false
	select {
	case e.chunkSem <- struct{}{}:
		start = true
	default:
	}
	e.chunkMu.Unlock()
	e.mu.RUnlock()
	if start {
		go e.runChunks()
	}
	return queued
}

var chunkRunners = sync.OnceValue(func() chan struct{} {
	return make(chan struct{}, chunkRunnerLimit(runtime.GOMAXPROCS(0)))
})

func chunkRunnerLimit(cores int) int { return max(1, min(cores-3, 8)) }

func (e *executors) runChunks() {
	runners := chunkRunners()
	runners <- struct{}{}
	defer func() { <-runners }()
	for {
		e.chunkMu.Lock()
		if len(e.chunkQueue) == 0 {
			e.chunkQueue = nil
			<-e.chunkSem
			e.chunkMu.Unlock()
			return
		}
		task := heap.Pop(&e.chunkQueue).(*chunkTask)
		e.chunkMu.Unlock()
		runPoolTask(task.run)
		e.chunkWg.Done()
	}
}

func (e *executors) submitIOTracked(done *sync.WaitGroup, task func()) {
	e.submit(e.ioSem, &e.ioWg, done, task)
}

func (e *executors) waitChunk() { e.chunkWg.Wait() }

func (e *executors) waitIO() { e.ioWg.Wait() }

// with the write lock so no release Adds beside the Wait; held-out tasks run
func (e *executors) drainIO() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ioWg.Wait()
}

func (w *World) FlushLighting() { w.exec.waitChunk() }

func (e *executors) stop() {
	e.mu.Lock()
	e.stopped = true
	e.mu.Unlock()
	e.chunkWg.Wait()
	e.ioWg.Wait()
}

// chunkTask's index and priority are guarded by chunkMu; -1 means dequeued.
type chunkTask struct {
	run      func()
	priority int
	seq      uint64
	index    int
}

type chunkTasks []*chunkTask

func (q chunkTasks) Len() int { return len(q) }
func (q chunkTasks) Less(i, j int) bool {
	if q[i].priority != q[j].priority {
		return q[i].priority < q[j].priority
	}
	return q[i].seq < q[j].seq
}
func (q chunkTasks) Swap(i, j int) {
	q[i], q[j] = q[j], q[i]
	q[i].index, q[j].index = i, j
}
func (q *chunkTasks) Push(v any) {
	t := v.(*chunkTask)
	t.index = len(*q)
	*q = append(*q, t)
}
func (q *chunkTasks) Pop() any {
	n := len(*q) - 1
	t := (*q)[n]
	(*q)[n] = nil
	*q = (*q)[:n]
	t.index = -1
	return t
}

func (e *executors) cancelChunk(t *chunkTask) bool {
	removed := false
	e.chunkMu.Lock()
	if t != nil && t.index >= 0 {
		heap.Remove(&e.chunkQueue, t.index)
		e.chunkWg.Done()
		removed = true
	}
	e.chunkMu.Unlock()
	return removed
}

func (e *executors) prioritizeChunk(t *chunkTask, priority int) {
	e.chunkMu.Lock()
	if t != nil && t.index >= 0 && t.priority != priority {
		t.priority = priority
		heap.Fix(&e.chunkQueue, t.index)
	}
	e.chunkMu.Unlock()
}
