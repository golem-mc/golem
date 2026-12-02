package world

import "github.com/golem-mc/golem/registry"

func (p *Physics) runScheduledTicks(changes *[]BlockChange, falls *[]FallingSpawn, primes *[]TNTPrime) {
	for next := range p.dueVisits {
		x, y, z := next.pos.x, next.pos.y, next.pos.z
		state := p.w.BlockAt(x, y, z)
		if int(state) >= registry.StateCount {
			continue
		}
		switch next.kind() {
		case fluidTickKind:
			// A stale visit spends the budget too.
			// vanilla: ServerLevel.tickFluid, LevelTicks.collectTicks
			if fs := fluidHolding(state); fs.kind != fluidNone && fluidTypeOf(fs) == next.fluid {
				p.fluidTick(x, y, z, state, fs, changes)
			}
		case pistonEventKind:
			p.pistonEventTick(x, y, z, state, next.event, changes)
		default:
			p.runBlockTick(next, state, changes, falls, primes)
		}
	}
}

// dueVisits collects each scheduled pass before dispatching it. A block can
// book another visit while its collected tick is still waiting to run.
// vanilla: ServerLevel.tick, LevelTicks.collectTicks, LevelTicks.runCollectedTicks
func (p *Physics) dueVisits(yield func(scheduledTick) bool) {
	for kind, budget := range [...]int{blockTickKind: maxBlockTicksPerTick, fluidTickKind: maxFluidTicksPerTick} {
		p.collectDueTicks(tickKind(kind), budget)
		for p.nextCollected < len(p.collected) {
			next := p.collected[p.nextCollected]
			p.nextCollected++
			if len(p.willTick) != 0 {
				delete(p.willTick, blockBook{next.pos, next.block})
			}
			if !yield(next) {
				clear(p.willTick)
				p.collected, p.nextCollected = p.collected[:0], 0
				return
			}
		}
		p.collected, p.nextCollected = p.collected[:0], 0
	}

	// Piston block events can enqueue more events for this drain.
	// Their moving block entities finish after the events.
	for kind := pistonEventKind; kind < tickKinds; kind++ {
		for p.hasDueTick(kind) {
			next := p.popTick(kind)
			if !p.tickRunnable(next) {
				continue
			}
			p.forgetBooking(next)
			if !yield(next) {
				return
			}
		}
	}
}

// collectDueTicks releases each selected booking before any visit runs.
// vanilla: LevelTicks.collectTicks, LevelChunkTicks.poll
func (p *Physics) collectDueTicks(kind tickKind, limit int) {
	var cur ChunkPos
	var hasCur bool
	for len(p.collected) < limit && p.hasDueTick(kind) {
		next := p.popDueTick(kind, cur, hasCur)
		if !p.tickRunnable(next) {
			continue
		}
		cur, hasCur = next.chunkPos(), true
		if next.event == survivalTickEvent {
			next.fall = p.fallBooked[next.pos]
		}
		p.forgetBooking(next)
		p.collected = append(p.collected, next)
	}
	p.ready[kind].finish(&p.queues[kind])
}

func (p *Physics) tickRunnable(t scheduledTick) bool {
	if p.tickCancelled(t) {
		delete(p.cancelled, t.seq)
		return false
	}
	if !p.chunkTicksNow(t.pos.x, t.pos.z) {
		p.park(t)
		return false
	}
	return true
}

func (p *Physics) runBlockTick(next scheduledTick, state uint16, changes *[]BlockChange, falls *[]FallingSpawn, primes *[]TNTPrime) {
	x, y, z := next.pos.x, next.pos.y, next.pos.z
	// vanilla: ServerLevel.tickBlock
	if registry.BlockOf(state) != next.block {
		return
	}
	switch next.event {
	case frogspawnHatchEvent:
		p.frogspawnTick(x, y, z, state, changes)
	case snifferEggHatchEvent:
		p.snifferEggTick(x, y, z, state, changes)
	case driedGhastHydrationEvent:
		p.driedGhastTick(x, y, z, state, changes)
	case cauldronDripEvent:
		p.cauldronDripTick(x, y, z, state, changes)
	case leafTickEvent:
		p.leafTick(x, y, z, state, changes)
	case dirtPathTickEvent:
		// vanilla: PathBlock.tick
		p.turnSoilToDirt(x, y, z, changes, &p.effects)
	case farmlandTickEvent:
		p.farmlandSurvivalScheduled(x, y, z, changes)
	case scaffoldingTickEvent:
		p.scaffoldingTick(x, y, z, state, changes, falls)
	case redstoneTickEvent:
		p.redstoneTick(x, y, z, state, changes)
	case coralTickEvent:
		p.coralTick(x, y, z, state, changes)
	case sculkTickEvent:
		p.sculkTick(x, y, z, changes)
	case lightningRodTickEvent:
		p.lightningRodTick(x, y, z, state, changes)
	case survivalTickEvent:
		p.survivalTick(x, y, z, state, next.fall, changes, falls)
	case 0:
		switch block := next.block; {
		case block == registry.BlockWater || block == registry.BlockBubbleColumn:
			p.updateBubbleColumn(x, y, z, state, changes)
		case gravityBlock[block]:
			p.fallTick(x, y, z, state, changes, falls)
		case p.survivalTick(x, y, z, state, false, changes, falls):
		case block == registry.BlockFire:
			p.fireTick(x, y, z, state, changes, primes)
		case block == registry.BlockSugarCane:
			p.caneSurvivalScheduled(x, y, z, changes)
		case block == registry.BlockCactus:
			p.cactusSurvivalScheduled(x, y, z, changes)
		case block == registry.BlockFrostedIce:
			p.frostedIceTick(x, y, z, state, changes)
		case block == registry.BlockCreakingHeart:
			p.creakingHeartTick(x, y, z, state, changes)
		case isEyeblossom(state):
			p.eyeblossomScheduledTick(x, y, z, state, changes)
		default:
			p.redstoneTick(x, y, z, state, changes)
		}
	}
}

// willBlockTick reports whether a collected block tick is still to run.
// vanilla: LevelTicks.willTickThisTick
func (p *Physics) willBlockTick(pos blockKey, block registry.Block) bool {
	remaining := p.collected[p.nextCollected:]
	if len(remaining) == 0 || remaining[0].fluid != 0 {
		return false
	}
	if len(p.willTick) == 0 {
		if p.willTick == nil {
			p.willTick = make(map[blockBook]struct{}, len(remaining))
		}
		for _, tick := range remaining {
			p.willTick[blockBook{tick.pos, tick.block}] = struct{}{}
		}
	}
	_, ok := p.willTick[blockBook{pos, block}]
	return ok
}
