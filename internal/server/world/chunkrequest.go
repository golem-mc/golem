package world

import "sync"

func (w *World) AcquireSaved(pos ChunkPos) *Chunk {
	if c := w.holdLoaded(pos); c != nil {
		return c
	}
	c, err := w.loadChunk(pos)
	if err != nil || c == nil {
		return nil
	}
	if !c.lightCorrect {
		w.lightAlone(c)
	}
	c, _ = w.insertChunk(pos, c, w.primeMotion(c), false)
	return c
}

type ChunkRequest struct {
	world       *World
	pos         ChunkPos
	done        chan *Chunk
	task        *chunkTask
	mu          sync.Mutex
	cancelled   bool
	failed      bool
	releaseDone *sync.WaitGroup
}

func (w *World) RequestChunk(pos ChunkPos, priority int) *ChunkRequest {
	if r := w.RequestLoadedChunk(pos); r != nil {
		return r
	}
	r := w.newChunkRequest(pos)
	r.task = w.exec.queueChunk(func() {
		r.mu.Lock()
		cancelled := r.cancelled
		doneSaving := r.releaseDone
		r.mu.Unlock()
		if cancelled {
			if doneSaving != nil {
				doneSaving.Done()
			}
			return
		}
		defer func() {
			if p := recover(); p != nil {
				r.mu.Lock()
				r.failed = true
				doneSaving := r.releaseDone
				r.releaseDone = nil
				r.mu.Unlock()
				if doneSaving != nil {
					doneSaving.Done()
				}
				panic(p)
			}
		}()
		done := make(chan *Chunk, 1)
		w.prepareChunk(pos, done)
		c := <-done
		r.mu.Lock()
		cancelled = r.cancelled
		if !cancelled {
			r.done <- c
		}
		doneSaving = r.releaseDone
		r.mu.Unlock()
		if cancelled {
			w.ReleaseWait(pos, doneSaving)
			if doneSaving != nil {
				doneSaving.Done()
			}
		}
	}, priority)
	return r
}

func (w *World) newChunkRequest(pos ChunkPos) *ChunkRequest {
	return &ChunkRequest{world: w, pos: pos, done: make(chan *Chunk, 1)}
}

func (w *World) RequestLoadedChunk(pos ChunkPos) *ChunkRequest {
	c := w.HoldIfLoaded(pos)
	if c == nil {
		return nil
	}
	r := w.newChunkRequest(pos)
	r.done <- c
	return r
}

func (r *ChunkRequest) Ready() <-chan *Chunk { return r.done }

func (r *ChunkRequest) SetPriority(priority int) {
	r.world.exec.prioritizeChunk(r.task, priority)
}

func (r *ChunkRequest) Cancel() { r.CancelWait(nil) }

func (r *ChunkRequest) CancelWait(done *sync.WaitGroup) {
	r.mu.Lock()
	if r.cancelled {
		r.mu.Unlock()
		return
	}
	r.cancelled = true
	ready := false
	select {
	case <-r.done:
		ready = true
	default:
	}
	if !ready && !r.failed && !r.world.exec.cancelChunk(r.task) && done != nil {
		// A dequeued worker sees this under mu before releasing its result.
		done.Add(1)
		r.releaseDone = done
	}
	r.mu.Unlock()
	if ready {
		r.world.ReleaseWait(r.pos, done)
	}
}

func (r *ChunkRequest) CancelQueued() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancelled || !r.world.exec.cancelChunk(r.task) {
		return false
	}
	r.cancelled = true
	return true
}
