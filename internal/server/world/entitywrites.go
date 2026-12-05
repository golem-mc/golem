package world

import (
	"errors"
	"log/slog"
	"maps"
	"sync"

	"github.com/golem-mc/golem/nbt"
)

type entityWrites struct {
	mu      sync.Mutex // guards the fields; never held across a file write
	seq     uint64
	latest  map[ChunkPos]uint64
	writing map[ChunkPos]*chunkWrite
	pending map[ChunkPos]entitySnapshot
}

type entitySnapshot struct {
	stamp    uint64
	entities []nbt.Tag
}

type chunkWrite struct {
	mu    sync.Mutex
	users int
}

func (w *World) StampChunkEntities(pos ChunkPos) uint64 {
	e := &w.entityWrites
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.latest == nil {
		e.latest = make(map[ChunkPos]uint64)
	}
	e.seq++
	e.latest[pos] = e.seq
	return e.seq
}

func (w *World) ChunkEntitiesStampCurrent(pos ChunkPos, stamp uint64) bool {
	e := &w.entityWrites
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.latest[pos] == stamp
}

// another, so a caller holding a lock the tick takes waits for at most that one
func (w *World) SaveChunkEntitiesStamped(pos ChunkPos, stamp uint64, entities []nbt.Tag) error {
	e := &w.entityWrites
	e.mu.Lock()
	if e.writing == nil {
		e.writing = make(map[ChunkPos]*chunkWrite)
	}
	cw := e.writing[pos]
	if cw == nil {
		cw = &chunkWrite{}
		e.writing[pos] = cw
	}
	cw.users++
	e.mu.Unlock()

	cw.mu.Lock()
	defer func() {
		cw.mu.Unlock()
		e.mu.Lock()
		if cw.users--; cw.users == 0 {
			delete(e.writing, pos)
		}
		e.mu.Unlock()
	}()
	e.mu.Lock()
	if e.latest[pos] != stamp {
		e.mu.Unlock()
		return nil
	}
	if pending, ok := e.pending[pos]; !ok || pending.stamp != stamp {
		w.pendingEntitySnapshot(pos, stamp, entities)
	}
	e.mu.Unlock()
	if gate := w.entityWriteGate.Load(); gate != nil {
		(*gate)()
	}
	var err error
	if fault := w.entityWriteFault.Load(); fault != nil {
		err = *fault
	} else {
		err = w.SaveChunkEntities(pos, entities)
	}
	e.mu.Lock()
	if err == nil && e.latest[pos] == stamp {
		delete(e.latest, pos)
		delete(e.pending, pos)
	}
	e.mu.Unlock()
	return err
}

func (w *World) SetEntityWriteFault(err error) {
	if err == nil {
		w.entityWriteFault.Store(nil)
		return
	}
	w.entityWriteFault.Store(&err)
}

func (w *World) SetEntityWriteGate(gate func()) {
	if gate == nil {
		w.entityWriteGate.Store(nil)
	} else {
		w.entityWriteGate.Store(&gate)
	}
}

func (w *World) QueueChunkEntitiesStamped(pos ChunkPos, stamp uint64, entities []nbt.Tag) {
	e := &w.entityWrites
	e.mu.Lock()
	if e.latest[pos] != stamp {
		e.mu.Unlock()
		return
	}
	snapshot := w.pendingEntitySnapshot(pos, stamp, entities)
	e.mu.Unlock()
	w.exec.submitIOTracked(nil, func() {
		if err := w.SaveChunkEntitiesStamped(pos, stamp, snapshot.entities); err != nil {
			slog.Error("could not save the entities of a chunk", "x", pos.X, "z", pos.Z, "error", err)
		}
	})
}

// pendingEntitySnapshot is called with entityWrites.mu held.
func (w *World) pendingEntitySnapshot(pos ChunkPos, stamp uint64, entities []nbt.Tag) entitySnapshot {
	snapshot := entitySnapshot{stamp, copyEntities(entities)}
	if w.entityWrites.pending == nil {
		w.entityWrites.pending = make(map[ChunkPos]entitySnapshot)
	}
	w.entityWrites.pending[pos] = snapshot
	return snapshot
}

func copyEntities(entities []nbt.Tag) []nbt.Tag {
	return nbt.Copy(nbt.List{Elem: nbt.TypeCompound, Items: entities}).(nbt.List).Items
}

func (w *World) pendingChunkEntities(pos ChunkPos) ([]nbt.Tag, bool) {
	e := &w.entityWrites
	e.mu.Lock()
	defer e.mu.Unlock()
	snapshot, ok := e.pending[pos]
	if !ok {
		return nil, false
	}
	return copyEntities(snapshot.entities), true
}

func (w *World) retryEntityWrites() error {
	e := &w.entityWrites
	e.mu.Lock()
	pending := make(map[ChunkPos]entitySnapshot, len(e.pending))
	maps.Copy(pending, e.pending)
	e.mu.Unlock()
	var errs []error
	for pos, snapshot := range pending {
		if err := w.SaveChunkEntitiesStamped(pos, snapshot.stamp, snapshot.entities); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (w *World) logEntityWriteRetries() {
	if err := w.retryEntityWrites(); err != nil {
		slog.Error("could not save pending chunk entities", "error", err)
	}
}
