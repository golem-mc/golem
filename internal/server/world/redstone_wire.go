package world

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

const wireNone = 0

func (p *Physics) wireCanSurvive(x, y, z int32) bool {
	return blocklogic.WireCanSupport(supportingState(p.w, x, y-1, z, p.w.BlockAt(x, y-1, z)))
}

func (p *Physics) wireUpdateShape(x, y, z int32, state uint16, d int, changes *[]BlockChange) {
	if !isWire[registry.BlockOf(state)] {
		return
	}
	if d == dirDown {
		if !p.wireCanSurvive(x, y, z) {
			p.popBlock(x, y, z, state, changes)
		}
		return
	}
	sides := blocklogic.WireShapeUpdate(p.w, x, y, z, blocklogic.WireSides(state), d)
	ns := blocklogic.WireState(registry.StatePower(state), sides[2], sides[0], sides[1], sides[3])
	if ns != state {
		n := len(*changes)
		p.setClient(x, y, z, ns, changes)
		if p.silentShapes && len(*changes) > n {
			(*changes)[n].Silent = true
		}
		p.wireReshaped(x, y, z, state, ns, changes)
	}
}

func (p *Physics) wireReshaped(x, y, z int32, oldState, newState uint16, changes *[]BlockChange) {
	p.wireSlopeChanges(x, y, z, oldState, changes)
	p.shapeUpdateNeighbors(x, y, z, changes)
	if wireConnsDiffer(oldState, newState) {
		p.wireSlopeChanges(x, y, z, newState, changes)
	}
}

func wireConnsDiffer(a, b uint16) bool {
	if int(a) >= registry.StateCount || int(b) >= registry.StateCount {
		return true
	}
	for _, d := range []int{dirNorth, dirSouth, dirEast, dirWest} {
		if wireSideValue(a, d) != wireSideValue(b, d) {
			return true
		}
	}
	return false
}

func (p *Physics) wireSlopeChanges(x, y, z int32, state uint16, changes *[]BlockChange) {
	if p.skipWireShape {
		return
	}
	if !isWire[registry.BlockOf(state)] {
		return
	}
	for _, d := range []int{dirNorth, dirEast, dirSouth, dirWest} {
		if wireSideValue(state, d) == wireNone {
			continue
		}
		nx, ny, nz := x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2]
		if isWire[registry.BlockOf(p.w.BlockAt(nx, ny, nz))] {
			continue
		}
		for _, dy := range [2]int32{-1, 1} {
			p.wireUpdateShape(nx, ny+dy, nz, p.w.BlockAt(nx, ny+dy, nz), blocklogic.Opposite(d), changes)
		}
	}
}

func wireSideValue(state uint16, d int) int {
	return int(registry.StateWireSide(state, blocklogic.WireSideIndex(d)))
}

func wireIsDot(state uint16) bool {
	for i := range 4 {
		if registry.StateWireSide(state, i) != registry.WireSideNone {
			return false
		}
	}
	return true
}

func wireIsCross(state uint16) bool {
	for i := range 4 {
		if registry.StateWireSide(state, i) == registry.WireSideNone {
			return false
		}
	}
	return true
}

func (p *Physics) wireUpdatePower(x, y, z int32, state uint16, changes *[]BlockChange) {
	if !isWire[registry.BlockOf(state)] {
		return
	}
	power := registry.StatePower(state)
	target := p.wireTargetStrength(x, y, z)
	if power == target {
		return
	}
	if target = p.redstonePower(x, y, z, power, target); target == power {
		return
	}
	c := blocklogic.WireSides(state)
	ns := blocklogic.WireState(target, c[2], c[0], c[1], c[3])
	p.setClient(x, y, z, ns, changes)
	if debugWire := p.debugWire.Load(); debugWire != nil {
		(*debugWire)(x, y, z, 0)
	}
	p.wireReshaped(x, y, z, state, ns, changes)
	p.wireWake(x, y, z, changes)
}

func (p *Physics) wireTargetStrength(x, y, z int32) int {
	block := p.wireBlockSignal(x, y, z)
	if block == 15 {
		return 15
	}
	in := p.wireIncomingSignal(x, y, z)
	if in > block {
		return in
	}
	return block
}

func (p *Physics) wireBlockSignal(x, y, z int32) int {
	prev := p.wireShouldSignal
	p.wireShouldSignal = false
	defer func() { p.wireShouldSignal = prev }()
	best := 0
	for _, d := range updateNeighborOrder {
		if s := p.signalAt(x, y, z, d); s > best {
			if best = s; best >= 15 {
				return 15
			}
		}
	}
	return best
}

func (p *Physics) wireIncomingSignal(x, y, z int32) int {
	r := p.w.readBlocks()
	defer r.done()
	best := 0
	take := func(x, y, z int32) {
		state := r.at(x, y, z)
		if signalKindOf(state) != kindWire {
			return
		}
		if power := registry.StatePower(state); power > best {
			best = power
		}
	}
	above := 0
	for _, d := range [4]int{dirNorth, dirSouth, dirEast, dirWest} {
		nx, ny, nz := x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2]
		state := r.at(nx, ny, nz)
		if signalKindOf(state) == kindWire {
			if power := registry.StatePower(state); power > best {
				best = power
			}
		}
		if p.w.conductorState(nx, ny, nz, state) {
			if above == 0 {
				above = 1
				if r.conductor(x, y+1, z) {
					above = 2
				}
			}
			if above == 1 {
				take(nx, ny+1, nz)
			}
		} else {
			take(nx, ny-1, nz)
		}
		if best >= 15 {
			break
		}
	}
	if best-1 > 0 {
		return best - 1
	}
	return 0
}

func wireWakeBucket(x, y, z int32) uint8 {
	h := uint32((y+z*31)*31 + x)
	return uint8((h ^ (h >> 16)) & 15)
}

func (p *Physics) wireWake(x, y, z int32, changes *[]BlockChange) {
	type wakeCell struct {
		x, y, z int32
		bucket  uint8
	}
	cells := [7]wakeCell{
		{x, y, z, wireWakeBucket(x, y, z)},
		{x, y - 1, z, wireWakeBucket(x, y-1, z)},
		{x, y + 1, z, wireWakeBucket(x, y+1, z)},
		{x, y, z - 1, wireWakeBucket(x, y, z-1)},
		{x, y, z + 1, wireWakeBucket(x, y, z+1)},
		{x - 1, y, z, wireWakeBucket(x-1, y, z)},
		{x + 1, y, z, wireWakeBucket(x+1, y, z)},
	}
	for i := 1; i < len(cells); i++ {
		c := cells[i]
		j := i - 1
		for j >= 0 && cells[j].bucket > c.bucket {
			cells[j+1] = cells[j]
			j--
		}
		cells[j+1] = c
	}
	for _, c := range cells {
		p.wireWakeNeighbors(c.x, c.y, c.z, changes)
	}
}

func (p *Physics) wireWakeNeighbors(x, y, z int32, changes *[]BlockChange) {
	p.wireWakeFrom(x, y, z, registry.IsRedstoneSignalSourceState(p.w.BlockAt(x, y, z)), changes)
}

func (p *Physics) wireWakeFrom(x, y, z int32, source bool, changes *[]BlockChange) {
	for _, d := range updateNeighborOrder {
		nx, ny, nz := x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2]
		p.redstoneNeighborChanged(nx, ny, nz, p.w.BlockAt(nx, ny, nz), changes, false, source)
	}
}

func (p *Physics) wireOnPlace(x, y, z int32, changes *[]BlockChange) {
	p.wireUpdatePower(x, y, z, p.w.BlockAt(x, y, z), changes)
	for _, d := range [2]int{dirUp, dirDown} {
		p.wireWakeNeighbors(x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2], changes)
	}
	p.wireCornerChanges(x, y, z, changes)
}

func (p *Physics) wireAfterRemoval(x, y, z int32, oldState uint16, changes *[]BlockChange) {
	for _, d := range updateNeighborOrder {
		p.wireWakeNeighbors(x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2], changes)
	}
	if isWire[registry.BlockOf(p.w.BlockAt(x, y, z))] {
		p.wireUpdatePower(x, y, z, p.w.BlockAt(x, y, z), changes)
	} else {
		oldPower := wirePowerOfState(oldState)
		target := p.wireTargetStrength(x, y, z)
		if oldPower != target {
			p.wireWake(x, y, z, changes)
		}
	}
	p.wireCornerChanges(x, y, z, changes)
}

func wirePowerOfState(state uint16) int {
	return registry.StatePower(state)
}

func (p *Physics) wireCornerChanges(x, y, z int32, changes *[]BlockChange) {
	for _, d := range []int{dirNorth, dirSouth, dirEast, dirWest} {
		nx, ny, nz := x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2]
		p.wireCornerChangeAt(nx, ny, nz, changes)
	}
	for _, d := range []int{dirNorth, dirSouth, dirEast, dirWest} {
		nx, ny, nz := x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2]
		if p.w.ConductorAt(nx, ny, nz) {
			p.wireCornerChangeAt(nx, ny+1, nz, changes)
		} else {
			p.wireCornerChangeAt(nx, ny-1, nz, changes)
		}
	}
}

func (p *Physics) wireCornerChangeAt(x, y, z int32, changes *[]BlockChange) {
	if !isWire[registry.BlockOf(p.w.BlockAt(x, y, z))] {
		return
	}
	p.wireWakeNeighbors(x, y, z, changes)
	for _, d := range [6]int{dirDown, dirUp, dirNorth, dirSouth, dirWest, dirEast} {
		p.wireWakeNeighbors(x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2], changes)
	}
}

func (p *Physics) clickWire(x, y, z int32, state uint16, changes *[]BlockChange) bool {
	if !wireIsCross(state) && !wireIsDot(state) {
		return false
	}
	power := registry.StatePower(state)
	newConns := blocklogic.WireShape(p.w, x, y, z, wireIsCross(state))
	ns := blocklogic.WireState(power, newConns[2], newConns[0], newConns[1], newConns[3])
	if ns == state {
		return false
	}
	p.setClient(x, y, z, ns, changes)
	p.wireWakeNeighbors(x, y, z, changes)
	p.wireReshaped(x, y, z, state, ns, changes)
	p.wireUpdatesOnShapeChange(x, y, z, blocklogic.WireSides(state), newConns, changes)
	return true
}

func (p *Physics) wireUpdatesOnShapeChange(x, y, z int32, oldConns, newConns [4]int, changes *[]BlockChange) {
	for _, d := range []int{dirNorth, dirEast, dirSouth, dirWest} {
		if (oldConns[blocklogic.WireSideIndex(d)] != wireNone) == (newConns[blocklogic.WireSideIndex(d)] != wireNone) {
			continue
		}
		nx, ny, nz := x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2]
		if !p.w.ConductorAt(nx, ny, nz) {
			continue
		}
		for _, nd := range updateNeighborOrder {
			if nd == blocklogic.Opposite(d) {
				continue
			}
			qx, qy, qz := nx+dirDelta[nd][0], ny+dirDelta[nd][1], nz+dirDelta[nd][2]
			p.redstoneNeighborChanged(qx, qy, qz, p.w.BlockAt(qx, qy, qz), changes, false, false)
		}
	}
}
