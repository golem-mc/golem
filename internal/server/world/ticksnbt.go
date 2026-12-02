package world

import (
	"cmp"
	"slices"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// savedTick is a scheduled tick as a chunk file stores it: block or fluid,
// position, delay after the save, priority.
// vanilla: SavedTick (the i, x, y, z, t and p tags)
type savedTick struct {
	id       string
	x, y, z  int32
	delay    int32
	priority int32
	// seq is the booking order of a snapshot entry, for sorting; not saved. A
	// decoded entry carries its negative sub-tick order within the list.
	seq int64
}

// decodeSavedTicks reads block_ticks or fluid_ticks for pos; entries missing
// their id or position or lying outside pos are dropped before numbering, and a
// negative delay is due at once.
// vanilla: SerializableChunkData.parse, SavedTick.codec, LevelChunkTicks.unpack
func decodeSavedTicks(root nbt.Compound, key string, pos ChunkPos) []savedTick {
	list, ok := nbt.Get[nbt.List](root, key)
	if !ok {
		return nil
	}
	var out []savedTick
	for _, item := range list.Items {
		e, ok := nbt.CompoundView(item)
		if !ok {
			continue
		}
		id, okID := nbt.Get[nbt.String](e, "i")
		x, okX := nbt.IntValue(e["x"])
		y, okY := nbt.IntValue(e["y"])
		z, okZ := nbt.IntValue(e["z"])
		if !okID || !okX || !okY || !okZ || x>>4 != pos.X || z>>4 != pos.Z {
			continue
		}
		t, _ := nbt.IntValue(e["t"])
		pr, _ := nbt.IntValue(e["p"])
		out = append(out, savedTick{
			id: string(id), x: x, y: y, z: z,
			delay: max(t, 0), priority: pr,
		})
	}
	// vanilla: LevelChunkTicks.unpack hands out subTickOrder index - size, so a
	// loaded tick drains before any tick booked after the load.
	for i := range out {
		out[i].seq = int64(i - len(out))
	}
	return out
}

func encodeSavedTicks(ticks []savedTick) nbt.List {
	items := make([]nbt.Tag, len(ticks))
	for i, t := range ticks {
		items[i] = nbt.Compound{
			"i": nbt.String(t.id),
			"x": nbt.Int(t.x), "y": nbt.Int(t.y), "z": nbt.Int(t.z),
			"t": nbt.Int(t.delay), "p": nbt.Int(t.priority),
		}
	}
	return nbt.List{Elem: nbt.TypeCompound, Items: items}
}

// chunkTicks is a chunk's pending ticks in the two lists a file keeps.
type chunkTicks struct {
	block, fluid []savedTick
}

// loadedTick is a tick read from a chunk file, waiting for the physics engine
// to take it.
type loadedTick struct {
	savedTick
	fluid bool
}

// ticksOfChunk snapshots the chunk's saved ticks, using the source set by
// NewPhysics when present.
// Called with no world lock held: the engine's lock is taken before the
// world's.
func (w *World) ticksOfChunk(pos ChunkPos) chunkTicks {
	w.mu.RLock()
	if source := w.tickSource; source != nil {
		w.mu.RUnlock()
		return source(pos)
	}
	out := w.loadedTicksOfChunk(pos)
	w.mu.RUnlock()
	return out
}

// loadedTicksOfChunk copies the ticks still waiting for physics to adopt
// them. The caller holds w.mu.
func (w *World) loadedTicksOfChunk(pos ChunkPos) chunkTicks {
	var out chunkTicks
	for _, t := range w.pendingLoaded {
		if t.x>>4 != pos.X || t.z>>4 != pos.Z {
			continue
		}
		if t.fluid {
			out.fluid = append(out.fluid, t.savedTick)
		} else {
			out.block = append(out.block, t.savedTick)
		}
	}
	return out
}

// takeLoadedTicks returns and clears the ticks loaded from files and the chunks
// unloaded since the last call.
func (w *World) takeLoadedTicks() (loaded []loadedTick, unloaded []ChunkPos) {
	w.mu.Lock()
	defer w.mu.Unlock()
	loaded, unloaded = w.pendingLoaded, w.unloadedChunks
	w.pendingLoaded, w.unloadedChunks = nil, nil
	w.unloadsPending.Store(false)
	w.loadedTicksPending.Store(false)
	return loaded, unloaded
}

// queueLoadedTicks moves a chunk's loaded ticks to the world's hand-over list.
// The caller holds w.mu.
func (w *World) queueLoadedTicks(c *Chunk) {
	w.pendingLoaded = append(w.pendingLoaded, c.loadedTicks...)
	c.loadedTicks = nil
	w.loadedTicksPending.Store(len(w.pendingLoaded) > 0)
}

// dropChunkTicks notes the chunk left memory: its queued ticks go too, unsaved
// ones included. The caller holds w.mu.
func (w *World) dropChunkTicks(pos ChunkPos) {
	kept := w.pendingLoaded[:0]
	for _, t := range w.pendingLoaded {
		if t.x>>4 != pos.X || t.z>>4 != pos.Z {
			kept = append(kept, t)
		}
	}
	w.pendingLoaded = kept
	w.loadedTicksPending.Store(len(kept) > 0)
	w.unloadedChunks = append(w.unloadedChunks, pos)
	w.unloadsPending.Store(true)
}

// takeUnloads returns and clears the chunks unloaded since the last take,
// without locking when there are none.
func (w *World) takeUnloads() []ChunkPos {
	if !w.unloadsPending.Load() {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	unloaded := w.unloadedChunks
	w.unloadedChunks = nil
	w.unloadsPending.Store(false)
	return unloaded
}

// prepareTick takes the unloads that must precede a new booking, with
// takeLoaded the loaded ticks too, and, for a scheduled tick, flags its chunk
// for a save. Vanilla does not mark a chunk unsaved for a new tick, losing
// ticks booked after the last save on shutdown.
func (w *World) prepareTick(x, z int32, dirty, takeLoaded bool) (loaded []loadedTick, unloaded []ChunkPos) {
	pos := ChunkPos{X: x >> 4, Z: z >> 4}
	if !w.unloadsPending.Load() && (!takeLoaded || !w.loadedTicksPending.Load()) {
		if dirty {
			w.touchContainerChunk(pos)
		}
		return nil, nil
	}
	w.mu.Lock()
	unloaded, w.unloadedChunks = w.unloadedChunks, nil
	w.unloadsPending.Store(false)
	if takeLoaded {
		loaded, w.pendingLoaded = w.pendingLoaded, nil
		w.loadedTicksPending.Store(false)
	}
	if c, ok := w.chunks[pos]; ok && dirty {
		c.markDirty()
	}
	w.mu.Unlock()
	return loaded, unloaded
}

// chunkTicks is physics' pending ticks inside the chunk, as the file lists
// them; piston-event entries are block events, not ticks, and are not saved.
func (p *Physics) chunkTicks(pos ChunkPos) chunkTicks {
	p.mu.Lock()
	// Snapshot both lists under p.mu so adoption cannot move an entry
	// between the two reads. The loaded entries retain their file order
	// and precede any new bookings.
	p.w.mu.RLock()
	out := p.w.loadedTicksOfChunk(pos)
	p.w.mu.RUnlock()
	pendingBlocks, pendingFluids := len(out.block), len(out.fluid)
	add := func(t scheduledTick) { p.collectTick(&out, pos, t) }
	for kind, queue := range p.queues {
		p.chunkIdx[kind].queuedIn(queue, pos, add)
	}
	for _, t := range p.parked[pos] {
		add(t)
	}
	p.mu.Unlock()
	// The heap's backing slice is in heap order, not booking order; the
	// reload hands out sub-tick order from the saved list, and due and
	// priority are restored from each entry. Sorted after the unlock so
	// Physics.Tick is not held up.
	// vanilla: LevelChunkTicks.pack
	bySeq := func(a, b savedTick) int { return cmp.Compare(a.seq, b.seq) }
	slices.SortFunc(out.block[pendingBlocks:], bySeq)
	slices.SortFunc(out.fluid[pendingFluids:], bySeq)
	return out
}

// collectTick adds t to out when it is a saved tick of chunk pos.
func (p *Physics) collectTick(out *chunkTicks, pos ChunkPos, t scheduledTick) {
	if t.pos.x>>4 != pos.X || t.pos.z>>4 != pos.Z || p.tickCancelled(t) {
		return
	}
	if !isTickEvent(t.event) {
		return
	}
	st := savedTick{
		x: t.pos.x, y: t.pos.y, z: t.pos.z,
		delay: int32(max(t.due-p.now, 0)), priority: int32(t.priority), seq: t.seq,
	}
	if t.fluid != 0 {
		st.id = t.fluid.name()
		out.fluid = append(out.fluid, st)
		return
	}
	st.id = t.block.Name()
	out.block = append(out.block, st)
}

// isTickEvent reports whether a queue entry tagged event is a scheduled tick
// (block or fluid); the rest are piston events, block events in vanilla.
func isTickEvent(event uint8) bool {
	switch event {
	case 0, leafTickEvent, coralTickEvent, redstoneTickEvent, sculkTickEvent, lightningRodTickEvent,
		driedGhastHydrationEvent, frogspawnHatchEvent, snifferEggHatchEvent, cauldronDripEvent, survivalTickEvent,
		scaffoldingTickEvent, dirtPathTickEvent, farmlandTickEvent:
		return true
	}
	return false
}

// fluidType is a fluid as vanilla's registry tells them apart: water and
// flowing water are two, as are lava and flowing lava. Zero is none.
type fluidType uint8

// fluidBook is a fluid visit's booking: one per position and type.
type fluidBook struct {
	pos blockKey
	typ fluidType
}

func fluidTypeOf(fs fluidState) fluidType {
	t := fluidType(fs.kind) << 1
	if fs.isSource() {
		t |= 1
	}
	return t
}

func (t fluidType) name() string {
	name := "minecraft:water"
	if fluidKind(t>>1) == fluidLava {
		name = "minecraft:lava"
	}
	if t&1 != 0 {
		return name
	}
	return "minecraft:flowing_" + name[len("minecraft:"):]
}

// fluidTypeNamed is the type a saved fluid tick names, zero for an unknown one.
func fluidTypeNamed(name string) fluidType {
	for _, kind := range []fluidKind{fluidWater, fluidLava} {
		for _, src := range []fluidType{0, 1} {
			if t := fluidType(kind)<<1 | src; t.name() == name {
				return t
			}
		}
	}
	return 0
}

// adoptLoadedTicks drops the ticks of unloaded chunks and queues loaded ones.
// Runs under p.mu.
func (p *Physics) adoptLoadedTicks() {
	loaded, unloaded := p.w.takeLoadedTicks()
	p.adoptTicksAt(p.now-1, loaded, unloaded)
}

// adoptTicks discards the unloaded chunks' ticks and then queues loaded,
// for a load between game ticks, when p.now is still the previous tick's time.
// Runs under p.mu.
func (p *Physics) adoptTicks(loaded []loadedTick, unloaded []ChunkPos) {
	p.adoptTicksAt(p.now, loaded, unloaded)
}

// adoptTicksAt queues loaded ticks relative to the game time base. A chunk
// loaded between game ticks is based on the previous tick's time, which is
// one before p.now once Tick has advanced it.
// vanilla: LevelChunkTicks.unpack
func (p *Physics) adoptTicksAt(base int64, loaded []loadedTick, unloaded []ChunkPos) {
	p.discardUnloadedTicks(unloaded)
	for _, t := range loaded {
		due := base + int64(t.delay)
		if t.fluid {
			// The booking keeps its saved type whatever the cell holds now;
			// dispatch checks the cell.
			// vanilla: LevelChunkTicks.<init>, ServerLevel.tickFluid
			if typ := fluidTypeNamed(t.id); typ != 0 {
				p.insertTick(scheduledTick{pos: blockKey{t.x, t.y, t.z}, fluid: typ, due: due, priority: int(t.priority), seq: t.seq})
			}
			continue
		}
		if block, ok := registry.BlockByName(t.id); ok {
			p.adoptBlockTick(scheduledTick{pos: blockKey{t.x, t.y, t.z}, block: block, due: due, priority: int(t.priority), seq: t.seq})
		}
	}
}

// discardUnloadedTicks removes old bookings before any new booking can reuse
// their positions, including between game ticks while the world is frozen.
// Runs under p.mu.
// vanilla: LevelTicks.removeContainer
func (p *Physics) discardUnloadedTicks(unloaded []ChunkPos) {
	if len(unloaded) > 0 {
		gone := make(map[ChunkPos]bool, len(unloaded))
		for _, pos := range unloaded {
			gone[pos] = true
		}
		for _, pos := range unloaded {
			for _, t := range p.parked[pos] {
				if p.tickCancelled(t) {
					delete(p.cancelled, t.seq)
				} else {
					p.forgetBooking(t)
				}
			}
			delete(p.parked, pos)
		}
		p.filterQueuedTicks(func(t scheduledTick) bool {
			if p.tickCancelled(t) {
				delete(p.cancelled, t.seq)
				return true
			}
			if gone[ChunkPos{X: t.pos.x >> 4, Z: t.pos.z >> 4}] {
				p.forgetBooking(t)
				return true
			}
			return false
		})
	}
}

// adoptBlockTick restores the booking of a saved tick, including its type
// when the cell holds a replacement. Runs under p.mu.
func (p *Physics) adoptBlockTick(t scheduledTick) {
	// vanilla: TickPriority.byValue clamps an out-of-range saved priority.
	t.priority = max(tickPriorityExtremelyHigh, min(t.priority, 3))
	x, y, z := t.pos.x, t.pos.y, t.pos.z
	block := t.block
	if block == registry.BlockDirtPath {
		t.event = dirtPathTickEvent
		p.scheduleBookedTick(p.dirtPathBooked, t)
		return
	}
	if block == registry.BlockFarmland {
		t.event = farmlandTickEvent
		p.scheduleBookedTick(p.farmlandBooked, t)
		return
	}
	state := p.w.BlockAt(x, y, z)
	matches := registry.BlockOf(state) == block
	if !matches {
		state = block.DefaultState()
	}
	var booked map[blockKey]bool
	var event uint8
	s := survivalOf[state]
	switch {
	case block == registry.BlockMovingPiston:
		// A ride's landing whatever priority it was saved at.
		// vanilla: PistonMovingBlockEntity.tick
		if matches {
			p.schedulePistonFinalize(x, y, z, t.due)
		}
		return
	case block == registry.BlockFrogspawn:
		booked, event = p.frogspawnBooked, frogspawnHatchEvent
	case block == registry.BlockSnifferEgg:
		booked, event = p.snifferEggBooked, snifferEggHatchEvent
	case block == registry.BlockDriedGhast:
		booked, event = p.ghastBooked, driedGhastHydrationEvent
	case block == registry.BlockCauldron, block == registry.BlockWaterCauldron:
		booked, event = p.cauldronBooked, cauldronDripEvent
	case block.IsLeaves():
		booked, event = p.leafBooked, leafTickEvent
	case block == registry.BlockScaffolding:
		booked, event = p.scaffoldingBooked, scaffoldingTickEvent
	case isLivingCoral(block):
		booked, event = p.coralBooked, coralTickEvent
	case isSculkSensor(block), block == registry.BlockSculkShrieker:
		booked, event = p.sculkBooked, sculkTickEvent
	case block == registry.BlockBigDripleaf, block == registry.BlockDetectorRail:
		booked, event = p.redstoneBooked, redstoneTickEvent
	case isLightningRod(state):
		booked, event = p.rodBooked, lightningRodTickEvent
	case s.tick != 0:
		booked, event = p.survivalBooked, survivalTickEvent
	default:
		t.event = 0
		p.insertTick(t)
		return
	}
	if !matches {
		return
	}
	t.priority = tickPriorityNormal
	t.event = event
	p.scheduleBookedTick(booked, t)
	if event == survivalTickEvent && s.kind == surviveSpeleothem && s.dir == dirUp {
		// vanilla: SpeleothemBlock.tick drops a hanging stalactite on any block tick.
		p.fallBooked[t.pos] = true
	}
}

// forgetBooking clears the bookkeeping a dropped queue entry held.
func (p *Physics) forgetBooking(t scheduledTick) {
	switch t.event {
	case frogspawnHatchEvent:
		delete(p.frogspawnBooked, t.pos)
	case snifferEggHatchEvent:
		delete(p.snifferEggBooked, t.pos)
	case driedGhastHydrationEvent:
		delete(p.ghastBooked, t.pos)
	case cauldronDripEvent:
		delete(p.cauldronBooked, t.pos)
	case leafTickEvent:
		delete(p.leafBooked, t.pos)
	case scaffoldingTickEvent:
		delete(p.scaffoldingBooked, t.pos)
	case dirtPathTickEvent:
		delete(p.dirtPathBooked, t.pos)
	case farmlandTickEvent:
		delete(p.farmlandBooked, t.pos)
	case coralTickEvent:
		delete(p.coralBooked, t.pos)
	case redstoneTickEvent:
		delete(p.redstoneBooked, t.pos)
	case sculkTickEvent:
		delete(p.sculkBooked, t.pos)
	case lightningRodTickEvent:
		delete(p.rodBooked, t.pos)
	case survivalTickEvent:
		delete(p.survivalBooked, t.pos)
		delete(p.fallBooked, t.pos)
	case 0:
		if t.fluid != 0 {
			delete(p.fluidBooked, fluidBook{t.pos, t.fluid})
			return
		}
		if t.priority == tickPriorityFinalize {
			delete(p.finalizeSeq, t.pos)
			return
		}
		delete(p.blockBooked, blockBook{t.pos, t.block})
	default:
		delete(p.pendingEvent, t.pos)
	}
}

// tickIndex maps chunks to offsets in one heap so a save can skip other chunks.
// Mutating the heap invalidates the offsets. Only under Physics.mu.
type tickIndex struct {
	byChunk map[ChunkPos][]int32
	// scanned is set once a snapshot scanned the heap: the index is built on
	// the next snapshot that finds the heap unchanged.
	scanned bool
}

// queuedIn calls f on the heap entries of chunk pos, in heap slice order.
func (idx *tickIndex) queuedIn(queue tickQueue, pos ChunkPos, f func(scheduledTick)) {
	if idx.byChunk == nil {
		if !idx.scanned {
			idx.scanned = true
			for _, t := range queue {
				f(t)
			}
			return
		}
		idx.byChunk = make(map[ChunkPos][]int32)
		for i, t := range queue {
			cp := ChunkPos{X: t.pos.x >> 4, Z: t.pos.z >> 4}
			idx.byChunk[cp] = append(idx.byChunk[cp], int32(i))
		}
	}
	for _, i := range idx.byChunk[pos] {
		f(queue[i])
	}
}
