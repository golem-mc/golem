package world

import (
	"sync"
	"sync/atomic"
)

const MaxTicketRadius = 32

type ticketKey struct {
	pos    ChunkPos
	radius int
}

type chunkTickets struct {
	mu sync.Mutex
	// generation is bumped under mu after changing ticket counts.
	generation     atomic.Uint64
	held           map[ticketKey]int
	ticking        map[ChunkPos]int
	loaded, entity map[ChunkPos]int
	entityHeld     map[ChunkPos]int
	timed          map[ticketKey]int64
}

func (w *World) TicketGeneration() uint64 { return w.tickets.generation.Load() }

func ticketSquare(pos ChunkPos, reach int) []ChunkPos {
	if reach < 0 {
		return nil
	}
	out := make([]ChunkPos, 0, (2*reach+1)*(2*reach+1))
	for dz := -reach; dz <= reach; dz++ {
		for dx := -reach; dx <= reach; dx++ {
			out = append(out, ChunkPos{X: pos.X + int32(dx), Z: pos.Z + int32(dz)})
		}
	}
	return out
}

func (w *World) AddTicket(pos ChunkPos, radius int) []ChunkPos {
	if radius < 0 || radius > MaxTicketRadius {
		return nil
	}
	t := &w.tickets
	t.mu.Lock()
	if t.held == nil {
		t.held = map[ticketKey]int{}
		t.ticking = map[ChunkPos]int{}
		t.loaded = map[ChunkPos]int{}
		t.entity = map[ChunkPos]int{}
	}
	t.held[ticketKey{pos, radius}]++
	for _, c := range ticketSquare(pos, radius-1) {
		t.ticking[c]++
	}
	for _, c := range ticketSquare(pos, radius) {
		t.loaded[c]++
	}
	for _, c := range ticketSquare(pos, radius-2) {
		t.entity[c]++
	}
	t.generation.Add(1)
	t.mu.Unlock()
	loaded := ticketSquare(pos, radius)
	for range w.AcquireMany(loaded) {
	}
	return loaded
}

func (w *World) RemoveTicket(pos ChunkPos, radius int) {
	t := &w.tickets
	key := ticketKey{pos, radius}
	t.mu.Lock()
	if t.held[key] == 0 {
		t.mu.Unlock()
		return
	}
	if t.held[key]--; t.held[key] == 0 {
		delete(t.held, key)
	}
	for _, c := range ticketSquare(pos, radius-1) {
		if t.ticking[c]--; t.ticking[c] == 0 {
			delete(t.ticking, c)
		}
	}
	for _, c := range ticketSquare(pos, radius) {
		if t.loaded[c]--; t.loaded[c] == 0 {
			delete(t.loaded, c)
		}
	}
	for _, c := range ticketSquare(pos, radius-2) {
		if t.entity[c]--; t.entity[c] == 0 {
			delete(t.entity, c)
		}
	}
	t.generation.Add(1)
	t.mu.Unlock()
	for _, c := range ticketSquare(pos, radius) {
		w.Release(c)
	}
}

func (w *World) AddTimedTicket(pos ChunkPos, radius int, until int64) {
	key := ticketKey{pos, radius}
	t := &w.tickets
	t.mu.Lock()
	if _, ok := t.timed[key]; ok {
		t.timed[key] = until
		t.mu.Unlock()
		return
	}
	if t.timed == nil {
		t.timed = map[ticketKey]int64{}
	}
	t.timed[key] = until
	t.mu.Unlock()
	w.AddTicket(pos, radius)
}

func (w *World) ExpireTickets(now int64) {
	t := &w.tickets
	t.mu.Lock()
	var due []ticketKey
	for key, until := range t.timed {
		if until <= now {
			due = append(due, key)
			delete(t.timed, key)
		}
	}
	t.mu.Unlock()
	for _, key := range due {
		w.RemoveTicket(key.pos, key.radius)
	}
}

func (w *World) ChunkTicketed(pos ChunkPos) bool {
	t := &w.tickets
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ticking[pos] > 0
}

func (w *World) ChunkTicketEntityTicking(pos ChunkPos) bool {
	t := &w.tickets
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.entity[pos] > 0 || t.entityHeld[pos] > 0
}

func (w *World) BlockTickTicketCoverage(pos ChunkPos) bool {
	t := &w.tickets
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.entityHeld[pos] > 0 || t.entity[pos] > 0 {
		return true
	}
	if len(t.held) == 0 {
		return false
	}
	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			if t.ticking[ChunkPos{X: pos.X + dx, Z: pos.Z + dz}] > 0 {
				return true
			}
		}
	}
	return false
}

func (w *World) AnyChunkTicketed() bool {
	t := &w.tickets
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.held) > 0
}

func (w *World) HoldEntityTicking(pos ChunkPos) (release func()) {
	t := &w.tickets
	t.mu.Lock()
	if t.entityHeld == nil {
		t.entityHeld = map[ChunkPos]int{}
	}
	t.entityHeld[pos]++
	t.generation.Add(1)
	t.mu.Unlock()
	_, _ = w.Acquire(pos)
	return func() {
		t.mu.Lock()
		if t.entityHeld[pos]--; t.entityHeld[pos] == 0 {
			delete(t.entityHeld, pos)
		}
		t.generation.Add(1)
		t.mu.Unlock()
		w.Release(pos)
	}
}

func (w *World) AnyEntityTicketed() bool {
	t := &w.tickets
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.held) > 0 || len(t.entityHeld) > 0
}
