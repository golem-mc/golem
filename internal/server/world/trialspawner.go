package world

import (
	"maps"

	"github.com/golem-mc/golem/nbt"
)

// TrialSpawnerAt is a carried trial spawner and the state its block is in.
type TrialSpawnerAt struct {
	X, Y, Z int32
	// State is the block's trial_spawner_state.
	State string
	// Ominous is the block's ominous property.
	Ominous bool
	// Tag is the carried compound. It is never modified in place: a change
	// replaces it (see ReplaceCarried).
	Tag nbt.Compound
}

// syncTickingChunk records whether the chunk carries a trial spawner or vault.
// The caller holds the write lock.
func (w *World) syncTickingChunk(pos ChunkPos, c *Chunk) {
	if len(c.ticking) == 0 {
		delete(w.tickingChunks, pos)
		return
	}
	if w.tickingChunks == nil {
		w.tickingChunks = make(map[ChunkPos]struct{})
	}
	w.tickingChunks[pos] = struct{}{}
}

// AppendTickingChunks appends the positions of the chunks that carry a trial spawner, vault, beehive or end gateway to dst.
func (w *World) AppendTickingChunks(dst []ChunkPos) []ChunkPos {
	w.mu.RLock()
	defer w.mu.RUnlock()
	for pos := range w.tickingChunks {
		dst = append(dst, pos)
	}
	return dst
}

// AppendTrialSpawners appends the trial spawners the given chunks carry whose block
// is still a trial spawner to dst.
func (w *World) AppendTrialSpawners(dst []TrialSpawnerAt, chunks []ChunkPos) []TrialSpawnerAt {
	w.mu.RLock()
	defer w.mu.RUnlock()
	for _, pos := range chunks {
		loaded, ok := w.chunks[pos]
		if !ok {
			continue
		}
		c := loaded.chunk
		for _, e := range c.ticking {
			if e.kind != tickingTrialSpawner {
				continue
			}
			state, ominous, ok := trialSpawnerBlock(c.BlockAt(e.x&0xF, e.y, e.z&0xF))
			if !ok {
				continue
			}
			compound, _ := nbt.CompoundView(c.carriedBlockEntities.Items[e.i])
			dst = append(dst, TrialSpawnerAt{X: e.x, Y: e.y, Z: e.z, State: state, Ominous: ominous, Tag: compound})
		}
	}
	return dst
}

// ReplaceCarried swaps the carried compound at the position for tag, which
// keeps the id and position, and marks the chunk for saving. It reports false
// when the chunk is not loaded or carries none there.
func (w *World) ReplaceCarried(x, y, z int32, tag nbt.Compound) bool {
	pos := ChunkPos{X: ChunkOf(float64(x)), Z: ChunkOf(float64(z))}
	w.mu.Lock()
	defer w.mu.Unlock()
	loaded, ok := w.chunks[pos]
	if !ok {
		return false
	}
	old, found := loaded.chunk.carriedBlockEntityAt(x, y, z)
	if !found {
		return false
	}
	entry := make(nbt.Compound, len(tag))
	maps.Copy(entry, tag)
	entry["id"], entry["x"], entry["y"], entry["z"] = old["id"], nbt.Int(x), nbt.Int(y), nbt.Int(z)
	loaded.chunk.setCarriedBlockEntity(entry)
	w.syncTickingChunk(pos, loaded.chunk)
	loaded.markDirty()
	return true
}

// SetCarriedField sets one key of the carried compound at the position to
// value, read and written under one world lock so no other key is touched,
// and marks the chunk for saving. It reports false when the chunk is not
// loaded or carries none there.
func (w *World) SetCarriedField(x, y, z int32, key string, value nbt.Tag) bool {
	pos := ChunkPos{X: ChunkOf(float64(x)), Z: ChunkOf(float64(z))}
	w.mu.Lock()
	defer w.mu.Unlock()
	loaded, ok := w.chunks[pos]
	if !ok {
		return false
	}
	old, found := loaded.chunk.carriedBlockEntityAt(x, y, z)
	if !found {
		return false
	}
	entry := maps.Clone(old)
	entry[key] = value
	loaded.chunk.setCarriedBlockEntity(entry)
	w.syncTickingChunk(pos, loaded.chunk)
	loaded.markDirty()
	return true
}
