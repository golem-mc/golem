package world

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

func (p *Physics) DiodePlaced(x, y, z int32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.w.BlockAt(x, y, z)
	f := facingOfState(state)
	var should bool
	switch registry.BlockOf(state) {
	case registry.BlockRepeater:
		should = p.repeaterInput(x, y, z, f) > 0
	case registry.BlockComparator:
		_, should = p.comparatorTarget(x, y, z, f, registry.StateValue(state, registry.PropMode) == "subtract")
	}
	if should {
		p.schedulePriority(x, y, z, p.now+1, tickPriorityNormal)
	}
}

func (p *Physics) repeaterTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	f := facingOfState(state)
	if p.repeaterLocked(x, y, z, f) {
		return
	}
	should := p.repeaterInput(x, y, z, f) > 0
	powered := registry.StatePowered(state)
	if powered && should {
		return
	}
	next, _ := registry.WithBool(state, registry.PropPowered, !powered)
	p.writeDiode(x, y, z, next, f, changes)
	if !powered && !should {
		p.schedulePriority(x, y, z, p.now+int64(repeaterDelayOf(state)*2), tickPriorityVeryHigh)
	}
}

func (p *Physics) writeDiode(x, y, z int32, state uint16, f int, changes *[]BlockChange) {
	if _, changed := p.setClient(x, y, z, state, changes); changed {
		p.repeaterWakeFront(x, y, z, f, changes)
		p.shapeUpdateNeighbors(x, y, z, changes)
	}
}

func (p *Physics) repeaterInput(x, y, z int32, f int) int {
	bx, by, bz := x+dirDelta[f][0], y+dirDelta[f][1], z+dirDelta[f][2]
	return p.diodeInput(bx, by, bz, p.w.BlockAt(bx, by, bz), blocklogic.Opposite(f))
}

func (p *Physics) diodeInput(x, y, z int32, state uint16, d int) int {
	in := p.signalThrough(x, y, z, state, d)
	if in < 15 && isWire[registry.BlockOf(state)] {
		return max(in, registry.StatePower(state))
	}
	return in
}

func (p *Physics) repeaterWakeFront(x, y, z int32, f int, changes *[]BlockChange) {
	fx, fy, fz := x+dirDelta[blocklogic.Opposite(f)][0], y+dirDelta[blocklogic.Opposite(f)][1], z+dirDelta[blocklogic.Opposite(f)][2]
	p.redstoneNeighborChanged(fx, fy, fz, p.w.BlockAt(fx, fy, fz), changes, false, true)
	for _, d := range updateNeighborOrder {
		if d == f {
			continue
		}
		nx, ny, nz := fx+dirDelta[d][0], fy+dirDelta[d][1], fz+dirDelta[d][2]
		p.redstoneNeighborChanged(nx, ny, nz, p.w.BlockAt(nx, ny, nz), changes, false, true)
	}
}

func (p *Physics) repeaterCheckTickOnNeighbor(x, y, z int32, powered bool, delay, f int) {
	should := p.repeaterInput(x, y, z, f) > 0
	if powered == should {
		return
	}
	if p.willBlockTick(blockKey{x, y, z}, registry.BlockRepeater) {
		return
	}
	delay *= 2
	priority := tickPriorityHigh
	if p.comparatorShouldPrioritize(x, y, z, f) {
		priority = tickPriorityExtremelyHigh
	} else if powered {
		priority = tickPriorityVeryHigh
	}
	p.schedulePriority(x, y, z, p.now+int64(delay), priority)
}

func repeaterDelayOf(state uint16) int {
	return max(stateIntOr(state, registry.PropDelay, 1), 1)
}

func (p *Physics) repeaterLocked(x, y, z int32, f int) bool {
	for _, d := range []int{dirNorth, dirSouth, dirEast, dirWest} {
		if d == f || d == blocklogic.Opposite(f) {
			continue
		}
		sx, sy, sz := x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2]
		sstate := p.w.BlockAt(sx, sy, sz)
		if !diodeBlocks[registry.BlockOf(sstate)] {
			continue
		}
		if facingOfState(sstate) != d {
			continue
		}
		if p.directThrough(sx, sy, sz, sstate, blocklogic.Opposite(d)) > 0 {
			return true
		}
	}
	return false
}

func (p *Physics) RepeaterLocked(x, y, z int32, facing int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.repeaterLocked(x, y, z, facing)
}

func (p *Physics) repeaterShapeUpdate(x, y, z int32, d [3]int32, state uint16, changes *[]BlockChange) {
	rDir := directionOf(d)
	if rDir == dirUp && !canSurvive(p.w, x, y, z, state) {
		p.popBlock(x, y, z, state, changes)
		return
	}
	f := facingOfState(state)
	if rDir == f || rDir == blocklogic.Opposite(f) {
		return
	}
	locked := boolStr(p.repeaterLocked(x, y, z, f))
	if registry.StateValue(state, registry.PropLocked) == locked {
		return
	}
	next, _ := registry.WithProp(state, registry.PropLocked, locked)
	p.writeDiode(x, y, z, next, f, changes)
}

func (p *Physics) cycleRepeater(x, y, z int32, state uint16, changes *[]BlockChange) {
	d := repeaterDelayOf(state) + 1
	if d > repeaterDelayMax {
		d = 1
	}
	next, _ := registry.WithInt(state, registry.PropDelay, d)
	p.setShaped(x, y, z, next, changes)
	p.repeaterWakeFront(x, y, z, facingOfState(state), changes)
}
