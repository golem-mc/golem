package world

import "github.com/golem-mc/golem/registry"

type scheduledVisit struct {
	scheduledTick
	fallBooked bool
}

// dueVisits collects each scheduled pass before dispatching it. A block can
// book another visit while its collected tick is still waiting to run.
// vanilla: ServerLevel.tick, LevelTicks.collectTicks, LevelTicks.runCollectedTicks
func (p *Physics) dueVisits(yield func(scheduledVisit) bool) {
	p.dispatchingTicks = true
	for kind, budget := range [...]int{blockTickKind: maxBlockTicksPerTick, fluidTickKind: maxFluidTicksPerTick} {
		p.collectScheduledVisits(tickKind(kind), budget)
		for _, visit := range p.collectedTicks {
			if len(p.willTick) != 0 {
				delete(p.willTick, blockBook{visit.pos, visit.block})
			}
			if !yield(visit) {
				clear(p.willTick)
				p.collectedTicks = p.collectedTicks[:0]
				p.dispatchingTicks = false
				return
			}
		}
		p.collectedTicks = p.collectedTicks[:0]
	}
	p.dispatchingTicks = false

	// Piston block events can be booked by scheduled visits for this turn.
	// Their moving block entities finish after the events.
	for kind := pistonEventKind; kind < tickKinds; kind++ {
		for p.hasDueTick(kind) {
			t := p.popTick(kind)
			if !p.tickRunnable(t) {
				continue
			}
			p.forgetBooking(t)
			if !yield(scheduledVisit{scheduledTick: t}) {
				return
			}
		}
	}
}

func (p *Physics) collectScheduledVisits(kind tickKind, budget int) {
	var cur ChunkPos
	var hasCur bool
	for len(p.collectedTicks) < budget && p.hasDueTick(kind) {
		t := p.popDueTick(kind, cur, hasCur)
		if !p.tickRunnable(t) {
			continue
		}
		cur, hasCur = t.chunkPos(), true
		visit := scheduledVisit{scheduledTick: t}
		if t.event == survivalTickEvent {
			visit.fallBooked = p.fallBooked[t.pos]
		}
		p.forgetBooking(t)
		p.collectedTicks = append(p.collectedTicks, visit)
		if kind == fluidTickKind {
			continue
		}
		switch t.block {
		case registry.BlockRepeater, registry.BlockComparator, registry.BlockRedstoneTorch, registry.BlockRedstoneWallTorch:
			if p.willTick == nil {
				p.willTick = make(map[blockBook]struct{})
			}
			p.willTick[blockBook{t.pos, t.block}] = struct{}{}
		}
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
