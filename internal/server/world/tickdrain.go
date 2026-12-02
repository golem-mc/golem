package world

import (
	"container/heap"
	"slices"
)

func (t scheduledTick) chunkPos() ChunkPos {
	return ChunkPos{X: t.pos.x >> 4, Z: t.pos.z >> 4}
}

// dueTickQueue merges the heads of chunks eligible in the current pass.
// Each chunk still orders its visits by due time, but the merge compares
// only priority and sub-tick order. vanilla: LevelTicks.drainContainers
type dueTickQueue struct {
	active  bool
	byChunk map[ChunkPos]*dueTickChunk
	heads   dueChunkHeap
	unused  []dueTickChunk
}

type dueTickChunk struct {
	pos   ChunkPos
	index int
	ticks tickQueue
	first [1]scheduledTick
}

type dueChunkHeap []*dueTickChunk

func (h dueChunkHeap) Len() int { return len(h) }
func (h dueChunkHeap) Less(i, j int) bool {
	return h[i].ticks[0].beforeDue(&h[j].ticks[0])
}
func (h dueChunkHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index, h[j].index = i, j
}
func (h *dueChunkHeap) Push(x any) {
	chunk := x.(*dueTickChunk)
	chunk.index = len(*h)
	*h = append(*h, chunk)
}
func (h *dueChunkHeap) Pop() any {
	last := len(*h) - 1
	chunk := (*h)[last]
	(*h)[last] = nil
	*h = (*h)[:last]
	return chunk
}

// start takes only due entries from the time-ordered queue.
func (q *dueTickQueue) start(pending *tickQueue, now int64) {
	q.active = true
	if q.byChunk == nil {
		q.byChunk = make(map[ChunkPos]*dueTickChunk)
	}
	for len(*pending) != 0 && (*pending)[0].due <= now {
		q.push(pending.pop())
	}
}

func (q *dueTickQueue) push(t scheduledTick) {
	pos := t.chunkPos()
	chunk := q.byChunk[pos]
	if chunk == nil {
		// Singleton queues are common on reload. Stable slabs keep both
		// the chunk records and their first ticks out of individual allocations.
		if len(q.unused) == 0 {
			q.unused = make([]dueTickChunk, min(max(len(q.heads), 1), 256))
		}
		chunk = &q.unused[0]
		q.unused = q.unused[1:]
		chunk.pos = pos
		chunk.first[0] = t
		chunk.ticks = chunk.first[:]
		q.byChunk[pos] = chunk
		heap.Push(&q.heads, chunk)
		return
	}
	becomesHead := t.before(&chunk.ticks[0])
	chunk.ticks.push(t)
	if becomesHead {
		heap.Fix(&q.heads, chunk.index)
	}
}

func (q *dueTickQueue) pop(cur ChunkPos, hasCur bool) scheduledTick {
	chunk := q.heads[0]
	if hasCur {
		// Once selected, the chunk can keep draining while its next visit
		// matches or beats the best other chunk. Look up just that head.
		if current := q.byChunk[cur]; current != nil && !chunk.ticks[0].beforeDue(&current.ticks[0]) {
			chunk = current
		}
	}
	t := chunk.ticks.pop()
	if len(chunk.ticks) == 0 {
		heap.Remove(&q.heads, chunk.index)
		delete(q.byChunk, chunk.pos)
	} else {
		heap.Fix(&q.heads, chunk.index)
	}
	return t
}

func (q *dueTickQueue) filter(drop func(scheduledTick) bool) {
	for _, chunk := range q.heads {
		n := len(chunk.ticks)
		chunk.ticks = slices.DeleteFunc(chunk.ticks, drop)
		if len(chunk.ticks) != n {
			chunk.ticks.init()
		}
	}
	q.heads = slices.DeleteFunc(q.heads, func(chunk *dueTickChunk) bool {
		if len(chunk.ticks) != 0 {
			return false
		}
		delete(q.byChunk, chunk.pos)
		return true
	})
	for i, chunk := range q.heads {
		chunk.index = i
	}
	heap.Init(&q.heads)
}

// finish returns any visits left by the pass's budget to the pending queue.
func (q *dueTickQueue) finish(pending *tickQueue) {
	if !q.active {
		return
	}
	if len(q.heads) != 0 {
		for _, chunk := range q.heads {
			*pending = append(*pending, chunk.ticks...)
		}
		pending.init()
		clear(q.byChunk)
		clear(q.heads)
		q.heads = q.heads[:0]
	}
	q.active = false
	q.unused = nil
}
