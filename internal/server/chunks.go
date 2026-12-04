package server

import (
	"slices"
	"sync"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
)

func (c *client) chunkRadius() int32 {
	radius := c.srv.viewDistance.Load()
	if asked := c.viewDistance.Load(); asked > 0 && asked < radius {
		return asked
	}
	return radius
}

func (c *client) chunkLoadRadius() int32 {
	load := c.srv.simulationDistance.Load()
	if reach := c.chunkRadius() + 1; reach > load {
		return reach
	}
	return load
}

func (c *client) skipsGeneration() bool {
	return c.player.GameMode() == protocol.GameModeSpectator &&
		!c.theWorld().BoolRule(world.RuleSpectatorsGenerateChunks)
}

func (c *client) holdsChunks() bool {
	return !c.holdsDropped.Load()
}

func (c *client) simulates() bool {
	return !c.skipsGeneration() && c.holdsChunks()
}

func (c *client) chunkSender(stop <-chan struct{}, trigger <-chan struct{}) {
	beat := time.NewTicker(tickInterval)
	defer beat.Stop()
	for {
		select {
		case <-stop:
			return
		case <-trigger:
			c.chunkMu.Lock()
			err := c.updateChunks()
			c.noteChunkBacklog()
			c.chunkMu.Unlock()
			if err != nil {
				c.conn.Close()
				return
			}
			c.srv.noteChunkBeat()
		case <-beat.C:
			c.chunkMu.Lock()
			err := c.updateChunks()
			if err == nil {
				err = c.sendChunkBatch()
			}
			c.chunkMu.Unlock()
			if err != nil {
				c.conn.Close()
				return
			}
			// Take holds outside chunkMu so stop can proceed during generation.
			c.takeHolds()
			c.noteChunkBacklog()
			c.srv.noteChunkBeat()
		}
	}
}

// Sender goroutine only.
func (c *client) noteChunkBacklog() {
	c.chunkBacklog.Store(int64(len(c.generating) + len(c.pendingGeneration) + len(c.pendingHolds)))
	c.chunkBooked.Store(c.loaded != nil)
}

func (c *client) startChunkSender() {
	c.chunkMu.Lock()
	defer c.chunkMu.Unlock()
	if c.chunkClosed {
		return
	}
	c.pacingMu.Lock()
	c.pacer.Start()
	c.pacingMu.Unlock()
	trigger := make(chan struct{}, 1)
	c.chunkTrigger.Store(&trigger)
	stop := make(chan struct{})
	done := make(chan struct{})
	c.chunkStop, c.chunkDone = sync.OnceFunc(func() { close(stop) }), done
	c.srv.chunkSenders.Add(1)
	hold := c.srv.chunkSenderHold.Load()
	go func() {
		defer close(done)
		if hold != nil {
			select {
			case <-*hold:
			case <-stop:
				return
			}
		}
		c.chunkSender(stop, trigger)
	}()
}

func (c *client) closeChunkSender() {
	c.chunkMu.Lock()
	c.chunkClosed = true
	c.chunkMu.Unlock()
	c.stopChunkSender()
}

func (c *client) stopChunkSender() {
	// Wait outside the mutex so the sender can finish updateChunks.
	c.chunkMu.Lock()
	closeStop, done := c.chunkStop, c.chunkDone
	c.chunkMu.Unlock()
	if closeStop == nil {
		return
	}
	closeStop()
	if c.srv.chunkStopSeam != nil {
		c.srv.chunkStopSeam()
	}
	<-done
}

func (c *client) sendChunksAsync() {
	// Read the channel without waiting on chunkMu, which spans generation.
	trigger := c.chunkTrigger.Load()
	if trigger == nil {
		return
	}
	select {
	case *trigger <- struct{}{}:
	default:
	}
}

// Stop the sender before releasing its set on a dimension change.
func (c *client) updateChunks() error {
	w := c.theWorld()
	if c.loaded != nil && c.loadedWorld != w {
		c.releasePendingPackets()
		c.cancelGenerating(nil)
		for pos := range c.loaded.all() {
			c.loadedWorld.Release(pos)
		}
		c.loaded, c.sent, c.pendingHolds, c.pendingSend, c.pendingGeneration = nil, nil, nil, nil, nil
		c.clearSentView()
		c.wakeBeforeBatch = false
	}
	if !c.holdsChunks() {
		c.dropHolds()
		return nil
	}
	pos := c.player.Position()
	center := world.ChunkPos{X: world.ChunkOf(pos.X), Z: world.ChunkOf(pos.Z)}
	radius := c.chunkRadius()
	load := c.chunkLoadRadius()
	skip := c.skipsGeneration()

	if c.loaded != nil && center == c.center && radius == c.radius && load == c.load && skip == c.skipGen {
		return nil
	}
	if c.loaded == nil {
		c.loaded = newChunkSet(center, load)
		c.sent = newChunkSet(center, load)
		c.loadedWorld = w
	}
	c.center, c.radius, c.load, c.skipGen = center, radius, load, skip

	// The centre must arrive before the chunks it is about.
	var cb protocol.Buffer
	cb.PutVarInt(center.X)
	cb.PutVarInt(center.Z)
	out := []outbound{{id: protocol.IDPlayCenterChunk, data: cb.Bytes()}}

	// Send unloads before loading the new area so the client never holds both.
	unloaded := 0
	for pos := range c.loaded.all() {
		if world.InViewOf(pos, center, load) {
			if request := c.generating[pos]; request != nil {
				request.SetPriority(world.DistanceTo(pos, center))
			}
			if c.sent.has(pos) && !world.InSendView(pos, center, radius) {
				c.unmarkSent(pos)
				out = append(out, unloadPacket(pos))
			}
			continue
		}
		if c.unloadChunk(pos) {
			out = append(out, unloadPacket(pos))
		}
		unloaded++
	}
	if err := c.writePackets("view move", out); err != nil {
		return err
	}

	c.loaded = c.loaded.reframe(center, load)
	c.sent = c.sent.reframe(center, load)
	c.sentViewMu.Lock()
	if c.sentView != nil {
		c.sentView = c.sentView.reframe(center, load)
	}
	c.sentViewMu.Unlock()

	queue := make([]world.ChunkPos, 0, 8)
	for pos := range c.loaded.all() {
		if c.sent.has(pos) {
			continue
		}
		if _, ok := c.generating[pos]; ok {
			continue
		}
		if world.InSendView(pos, center, radius) {
			queue = append(queue, pos)
		}
	}

	missing := c.missingChunks()
	if skip {
		missing = slices.DeleteFunc(missing, func(pos world.ChunkPos) bool {
			return !world.InSendView(pos, center, radius) || !w.ChunkLoaded(pos)
		})
	}
	c.pendingGeneration = nil
	for _, pos := range missing {
		if world.InSendView(pos, center, radius) {
			if w.HoldIfLoaded(pos) != nil {
				c.loaded.add(pos)
				queue = append(queue, pos)
			} else {
				c.pendingGeneration = append(c.pendingGeneration, pos)
			}
		} else {
			c.pendingHolds = append(c.pendingHolds, pos)
		}
	}
	c.pruneGenerationWindow()
	c.submitGeneration()
	if c.sent.len() == 0 && (len(queue) > 0 || len(c.generating) > 0 || len(c.pendingGeneration) > 0) {
		c.wakeBeforeBatch = true
	}
	sortClosestFirst(queue, center)
	c.pendingSend = queue
	c.syncPendingPackets()

	c.log.Debug("updated chunks",
		"center", center, "radius", radius, "load", load,
		"unloaded", unloaded, "queued", len(queue))
	return nil
}

func (c *client) dropHolds() {
	if c.loaded == nil {
		return
	}
	c.releasePendingPackets()
	c.cancelGenerating(nil)
	for pos := range c.loaded.all() {
		c.loadedWorld.Release(pos)
	}
	c.loaded, c.sent, c.pendingHolds, c.pendingSend, c.pendingGeneration = nil, nil, nil, nil, nil
	c.clearSentView()
	c.wakeBeforeBatch = false
}

func sortClosestFirst(chunks []world.ChunkPos, center world.ChunkPos) {
	slices.SortFunc(chunks, func(a, b world.ChunkPos) int {
		return world.DistanceTo(a, center) - world.DistanceTo(b, center)
	})
}

const maxGenerating = 64

func (c *client) pruneGenerationWindow() {
	if len(c.pendingGeneration) == 0 || len(c.generating) == 0 {
		return
	}
	candidates := append([]world.ChunkPos(nil), c.pendingGeneration...)
	for pos := range c.generating {
		candidates = append(candidates, pos)
	}
	if len(candidates) <= maxGenerating {
		return
	}
	sortClosestFirst(candidates, c.center)
	for _, pos := range candidates[maxGenerating:] {
		request := c.generating[pos]
		if request == nil || !request.CancelQueued() {
			continue
		}
		delete(c.generating, pos)
		c.loaded.delete(pos)
		if world.InSendView(pos, c.center, c.radius) {
			c.pendingGeneration = append(c.pendingGeneration, pos)
		} else {
			c.pendingHolds = append(c.pendingHolds, pos)
		}
	}
	sortClosestFirst(c.pendingGeneration, c.center)
}

func (c *client) submitGeneration() {
	if c.generating == nil {
		c.generating = make(map[world.ChunkPos]*world.ChunkRequest)
	}
	for len(c.pendingGeneration) > 0 && len(c.generating) < maxGenerating {
		pos := c.pendingGeneration[0]
		c.pendingGeneration = c.pendingGeneration[1:]
		if c.skipGen {
			if request := c.loadedWorld.RequestLoadedChunk(pos); request != nil {
				c.generating[pos] = request
				c.loaded.add(pos)
			}
			continue
		}
		c.loaded.add(pos)
		c.generating[pos] = c.loadedWorld.RequestChunk(pos, world.DistanceTo(pos, c.center))
	}
}

func (c *client) collectGenerated() {
	if len(c.generating) == 0 {
		return
	}
	added := false
	for pos, request := range c.generating {
		select {
		case <-request.Ready():
		default:
			continue
		}
		delete(c.generating, pos)
		if !world.InViewOf(pos, c.center, c.load) {
			c.loaded.delete(pos)
			c.loadedWorld.Release(pos)
			continue
		}
		if world.InSendView(pos, c.center, c.radius) {
			c.pendingSend = append(c.pendingSend, pos)
			added = true
		}
	}
	if added {
		sortClosestFirst(c.pendingSend, c.center)
	}
}

func (c *client) cancelGenerating(done *sync.WaitGroup) {
	for pos, request := range c.generating {
		request.CancelWait(done)
		delete(c.generating, pos)
		c.loaded.delete(pos)
	}
}

func (c *client) batchSize() int {
	c.pacingMu.Lock()
	defer c.pacingMu.Unlock()
	return c.pacer.Take(len(c.pendingSend))
}

func (c *client) sendChunkBatch() error {
	c.collectGenerated()
	c.submitGeneration()
	size := c.batchSize()
	if size == 0 {
		return nil
	}
	w := c.loadedWorld
	batch := c.pendingSend[:size:size]

	out := make([]outbound, 1, len(batch)+2)
	out[0] = outbound{id: protocol.IDPlayChunkBatchStart}
	if c.srv.chunkBatchSeam != nil {
		if err := c.writePackets("chunk batch start", out); err != nil {
			return err
		}
		out = out[:0]
		c.srv.chunkBatchSeam()
	}
	sent := 0
	for _, pos := range batch {
		c.markSent(pos)
		chunk, _ := w.Acquire(pos)
		out = append(out, outbound{id: protocol.IDPlayChunkData, shared: w.CachedChunkPacket(chunk)})
		c.releasePendingPacket(pos)
		w.Release(pos)
		sent++
	}
	if c.wakeBeforeBatch && len(c.generating) == 0 && len(c.pendingGeneration) == 0 && size == len(c.pendingSend) {
		c.wakeBeforeBatch = false
		if err := c.writePackets("chunk batch", out); err != nil {
			return err
		}
		out = out[:0]
		c.srv.awaitTickEnds(2, joinWakeLimit)
	}
	var fb protocol.Buffer
	fb.PutVarInt(int32(sent))
	out = append(out, outbound{id: protocol.IDPlayChunkBatchFinished, data: fb.Bytes()})
	if err := c.writePackets("chunk batch", out); err != nil {
		return err
	}
	c.chunkFillSent.Store(true)
	c.pendingSend = c.pendingSend[size:]
	return nil
}

const joinWakeLimit = time.Second

func (c *client) handleChunkBatchReceived(r *protocol.Reader) error {
	rate := r.ReadF32()
	if err := r.Err(); err != nil {
		return c.decodeFailure("chunk_batch_received", err)
	}
	c.pacingMu.Lock()
	c.pacer.Acknowledge(rate)
	c.pacingMu.Unlock()
	return nil
}

const holdTake = 4

func (c *client) takeHolds() {
	if len(c.pendingHolds) == 0 || c.skipGen || len(c.pendingGeneration) > 0 {
		return
	}
	kept := c.pendingHolds[:0]
	for _, pos := range c.pendingHolds {
		if world.InViewOf(pos, c.center, c.load) {
			kept = append(kept, pos)
		}
	}
	c.pendingHolds = kept
	take := min(len(c.pendingHolds), holdTake, maxGenerating-len(c.generating))
	if take == 0 {
		return
	}
	batch := c.pendingHolds[:take:take]
	c.pendingHolds = c.pendingHolds[take:]
	for _, pos := range batch {
		c.loaded.add(pos)
	}
	if seam := c.srv.chunkTakeSeam.Load(); seam != nil {
		(*seam)()
	}
	for _, pos := range batch {
		c.generating[pos] = c.loadedWorld.RequestChunk(pos, world.DistanceTo(pos, c.center))
	}
}

func (c *client) missingChunks() []world.ChunkPos {
	center, load := c.center, c.load
	var queued *chunkSet
	if len(c.pendingHolds) > 0 {
		queued = newChunkSet(center, load)
		c.pendingHolds = slices.DeleteFunc(c.pendingHolds, func(pos world.ChunkPos) bool {
			if world.InSendView(pos, center, c.radius) {
				return true
			}
			// Keep departing holds out of the lookup until takeHolds drops them.
			if world.InViewOf(pos, center, load) {
				queued.add(pos)
			}
			return false
		})
	}
	missing := make([]world.ChunkPos, 0, max(int((2*load+1)*(2*load+1))-c.loaded.len()-queued.len(), 0))
	for x := center.X - load; x <= center.X+load; x++ {
		for z := center.Z - load; z <= center.Z+load; z++ {
			pos := world.ChunkPos{X: x, Z: z}
			if c.loaded.has(pos) || queued.has(pos) {
				continue
			}
			missing = append(missing, pos)
		}
	}
	slices.SortFunc(missing, func(a, b world.ChunkPos) int {
		return world.DistanceTo(a, center) - world.DistanceTo(b, center)
	})
	return missing
}

func unloadPacket(pos world.ChunkPos) outbound {
	var b protocol.Buffer
	b.PutI32(pos.Z)
	b.PutI32(pos.X)
	return outbound{id: protocol.IDPlayUnloadChunk, data: b.Bytes()}
}

func (c *client) unloadChunk(pos world.ChunkPos) bool {
	if request, ok := c.generating[pos]; ok {
		request.Cancel()
		delete(c.generating, pos)
		c.loaded.delete(pos)
		return false
	}
	wasSent := c.sent.has(pos)
	c.unmarkSent(pos)
	c.loaded.delete(pos)
	c.loadedWorld.Release(pos)
	return wasSent
}

func (c *client) forgetChunks(done *sync.WaitGroup) {
	c.chunkMu.Lock()
	defer c.chunkMu.Unlock()
	if c.loaded == nil {
		return
	}
	c.releasePendingPackets()
	c.cancelGenerating(done)
	for pos := range c.loaded.all() {
		c.loadedWorld.ReleaseWait(pos, done)
	}
	c.loaded, c.sent, c.pendingHolds, c.pendingSend, c.pendingGeneration = nil, nil, nil, nil, nil
	c.clearSentView()
	c.loadedWorld = nil
}

func (c *client) markSent(pos world.ChunkPos) {
	c.sent.add(pos)
	c.sentViewMu.Lock()
	defer c.sentViewMu.Unlock()
	if c.sentView == nil || c.sentViewWorld != c.loadedWorld {
		c.sentView, c.sentViewWorld = newChunkSet(c.center, c.load), c.loadedWorld
	}
	c.sentView.add(pos)
}

func (c *client) unmarkSent(pos world.ChunkPos) {
	c.sent.delete(pos)
	c.sentViewMu.Lock()
	defer c.sentViewMu.Unlock()
	c.sentView.delete(pos)
}

func (c *client) clearSentView() {
	c.sentViewMu.Lock()
	defer c.sentViewMu.Unlock()
	c.sentView, c.sentViewWorld = nil, nil
}

func (c *client) tracks(w *world.World, pos world.ChunkPos) bool {
	c.sentViewMu.RLock()
	defer c.sentViewMu.RUnlock()
	return c.sentViewWorld == w && c.sentView.has(pos)
}

func (c *client) tracksOnBorder(w *world.World, pos world.ChunkPos) bool {
	c.sentViewMu.RLock()
	defer c.sentViewMu.RUnlock()
	if c.sentViewWorld != w || !c.sentView.has(pos) {
		return false
	}
	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			if (dx != 0 || dz != 0) && !c.sentView.has(world.ChunkPos{X: pos.X + dx, Z: pos.Z + dz}) {
				return true
			}
		}
	}
	return false
}
