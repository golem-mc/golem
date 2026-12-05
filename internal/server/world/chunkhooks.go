package world

// ChunkHooks run under the world's lock or on a worker, so they must only record the event.
type ChunkHooks struct {
	Load   func(pos ChunkPos, c *Chunk, fresh bool)
	Unload func(pos ChunkPos, c *Chunk)
}

func (w *World) SetChunkHooks(h *ChunkHooks) { w.chunkHooks.Store(h) }

func (w *World) chunkUnloaded(pos ChunkPos, c *Chunk) {
	if h := w.chunkHooks.Load(); h != nil && h.Unload != nil {
		h.Unload(pos, c)
	}
}
