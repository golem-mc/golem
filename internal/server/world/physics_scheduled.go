package world

import "github.com/golem-mc/golem/registry"

type scheduledVisit struct {
	scheduledTick
	fallBooked bool
}

// dueVisits collects scheduled visits before any of them run. A block can
// book another visit while its collected tick is still waiting to run.
// vanilla: LevelTicks.collectTicks, LevelTicks.runCollectedTicks
func (p *Physics) dueVisits(yield func(scheduledVisit) bool) {
	p.collectScheduledVisits()
	p.dispatchingTicks = true
	for _, visit := range p.collectedTicks {
		if len(p.willTick) != 0 {
			delete(p.willTick, blockBook{visit.pos, visit.block})
		}
		if !yield(visit) {
			clear(p.willTick)
			p.finishScheduledVisits()
			return
		}
	}
	p.finishScheduledVisits()

	// Piston block events can be booked by scheduled visits for this turn.
	// Their moving block entities finish after the events.
	for len(p.queues[pistonTickKind]) != 0 && p.queues[pistonTickKind][0].due <= p.now {
		t, ok := p.popRunnableTick(pistonTickKind)
		if !ok {
			continue
		}
		p.forgetBooking(t)
		if !yield(scheduledVisit{scheduledTick: t}) {
			return
		}
	}
}

func (p *Physics) finishScheduledVisits() {
	p.collectedTicks = p.collectedTicks[:0]
	p.dispatchingTicks = false
}

func (p *Physics) collectScheduledVisits() {
	for blocks, fluids := 0, 0; ; {
		kind, due := p.nextTickKind(blocks, fluids)
		if !due {
			return
		}
		t, ok := p.popRunnableTick(kind)
		if !ok {
			continue
		}
		visit := scheduledVisit{scheduledTick: t}
		if t.event == survivalTickEvent {
			visit.fallBooked = p.fallBooked[t.pos]
		}
		p.forgetBooking(t)
		p.collectedTicks = append(p.collectedTicks, visit)
		if kind == fluidTickKind {
			fluids++
			continue
		}
		blocks++
		switch t.block {
		case registry.BlockRepeater, registry.BlockComparator, registry.BlockRedstoneTorch, registry.BlockRedstoneWallTorch:
			if p.willTick == nil {
				p.willTick = make(map[blockBook]struct{})
			}
			p.willTick[blockBook{t.pos, t.block}] = struct{}{}
		}
	}
}

func (p *Physics) popRunnableTick(kind tickKind) (scheduledTick, bool) {
	t := p.popTick(kind)
	if p.tickCancelled(t) {
		delete(p.cancelled, t.seq)
		return scheduledTick{}, false
	}
	if !p.chunkTicksNow(t.pos.x, t.pos.z) {
		p.park(t)
		return scheduledTick{}, false
	}
	return t, true
}
