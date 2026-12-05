package world

import (
	"cmp"
	"slices"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type savedTick struct {
	id       string
	x, y, z  int32
	delay    int32
	priority int32
	seq      int64
}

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

type chunkTicks struct {
	block, fluid []savedTick
}

type loadedTick struct {
	savedTick
	fluid bool
}

// Called with no world lock held: the engine's lock is taken before the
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

func (w *World) takeLoadedTicks() (loaded []loadedTick, unloaded []ChunkPos) {
	w.mu.Lock()
	defer w.mu.Unlock()
	loaded, unloaded = w.pendingLoaded, w.unloadedChunks
	w.pendingLoaded, w.unloadedChunks = nil, nil
	w.unloadsPending.Store(false)
	w.loadedTicksPending.Store(false)
	return loaded, unloaded
}

// The caller holds w.mu.
func (w *World) queueLoadedTicks(c *Chunk) {
	w.pendingLoaded = append(w.pendingLoaded, c.loadedTicks...)
	c.loadedTicks = nil
	w.loadedTicksPending.Store(len(w.pendingLoaded) > 0)
}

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

func (p *Physics) chunkTicks(pos ChunkPos) chunkTicks {
	p.mu.Lock()
	// Snapshot both lists under p.mu so adoption cannot move an entry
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
	bySeq := func(a, b savedTick) int { return cmp.Compare(a.seq, b.seq) }
	slices.SortFunc(out.block[pendingBlocks:], bySeq)
	slices.SortFunc(out.fluid[pendingFluids:], bySeq)
	return out
}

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

func isTickEvent(event uint8) bool {
	switch event {
	case 0, leafTickEvent, coralTickEvent, redstoneTickEvent, sculkTickEvent, lightningRodTickEvent,
		driedGhastHydrationEvent, frogspawnHatchEvent, snifferEggHatchEvent, cauldronDripEvent, survivalTickEvent,
		scaffoldingTickEvent, dirtPathTickEvent, farmlandTickEvent:
		return true
	}
	return false
}

type fluidType uint8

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

// Runs under p.mu.
func (p *Physics) adoptLoadedTicks() {
	loaded, unloaded := p.w.takeLoadedTicks()
	p.adoptTicksAt(p.now-1, loaded, unloaded)
}

// Runs under p.mu.
func (p *Physics) adoptTicks(loaded []loadedTick, unloaded []ChunkPos) {
	p.adoptTicksAt(p.now, loaded, unloaded)
}

func (p *Physics) adoptTicksAt(base int64, loaded []loadedTick, unloaded []ChunkPos) {
	p.discardUnloadedTicks(unloaded)
	for _, t := range loaded {
		due := base + int64(t.delay)
		if t.fluid {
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

// Runs under p.mu.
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

// when the cell holds a replacement. Runs under p.mu.
func (p *Physics) adoptBlockTick(t scheduledTick) {
	t.priority = max(tickPriorityExtremelyHigh, min(t.priority, 3))
	x, y, z := t.pos.x, t.pos.y, t.pos.z
	block := t.block
	if block == registry.BlockDirtPath || block == registry.BlockFarmland {
		p.scheduleSoil(t)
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
		p.fallBooked[t.pos] = true
	}
}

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

// Mutating the heap invalidates the offsets. Only under Physics.mu.
type tickIndex struct {
	byChunk map[ChunkPos][]int32
	scanned bool
}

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
