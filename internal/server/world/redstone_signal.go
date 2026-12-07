package world

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

func (p *Physics) signalThrough(x, y, z int32, state uint16, d int) int {
	if state == airState {
		return 0
	}
	kind := signalKindOf(state)
	var s int
	switch kind {
	case kindComparator:
		s = p.comparatorSignal(x, y, z, state, d)
	case kindTrappedChest:
		s = p.trappedChestSignal(x, y, z)
	case kindJukebox:
		s = p.jukeboxSignal(x, y, z)
	case kindTestBlock:
		s = p.testBlockSignal(x, y, z, state)
	default:
		s = p.signalThroughState(x, y, z, kind, state, d)
	}
	if s < 15 && p.w.conductorState(x, y, z, state) {
		if strong := p.directSignalTo(x, y, z); strong > s {
			return strong
		}
	}
	return s
}

func (p *Physics) signalThroughState(x, y, z int32, kind signalKind, state uint16, d int) int {
	switch kind {
	case kindWire:
		if !p.wireShouldSignal {
			return 0
		}
		power := registry.StatePower(state)
		if d == dirUp {
			return 0
		}
		if d == dirDown {
			return power
		}
		if blocklogic.WireShape(p.w, x, y, z, wireIsDot(state))[blocklogic.WireSideIndex(d)] != 0 {
			return power
		}
		return 0
	case kindTorch:
		if !registry.StateLit(state) {
			return 0
		}
		if registry.StateHasFacing(state) {
			if facing := facingOfState(state); d == blocklogic.Opposite(facing) {
				return 0
			}
			return 15
		}
		if d == dirDown {
			return 0
		}
		return 15
	case kindRepeater:
		if d == blocklogic.Opposite(facingOfState(state)) {
			if registry.StatePowered(state) {
				return 15
			}
			return 0
		}
		return 0
	case kindObserver:
		if d == blocklogic.Opposite(facingOfState(state)) {
			if registry.StatePowered(state) {
				return 15
			}
			return 0
		}
		return 0
	case kindRedstoneBlock:
		return 15
	case kindPressurePlate:
		return plateCurrentSignal(registry.BlockOf(state), state)
	case kindButton:
		if registry.StatePowered(state) {
			return 15
		}
		return 0
	case kindDaylightDetector:
		return registry.StatePower(state)
	case kindTripHook:
		if registry.StatePowered(state) {
			return 15
		}
		return 0
	case kindTarget:
		return registry.StatePower(state)
	case kindDetectorRail:
		if registry.StatePowered(state) {
			return 15
		}
		return 0
	case kindLectern:
		if registry.StatePowered(state) {
			return 15
		}
		return 0
	case kindSculkSensor:
		if registry.BlockOf(state) == registry.BlockCalibratedSculkSensor && d == blocklogic.Opposite(facingOfState(state)) {
			return 0
		}
		return registry.StatePower(state)
	case kindLightningRod:
		if registry.StatePowered(state) {
			return 15
		}
		return 0
	}
	if kind == kindLever {
		if registry.StatePowered(state) {
			return 15
		}
		return 0
	}
	return 0
}

func (p *Physics) directThrough(x, y, z int32, state uint16, d int) int {
	kind := signalKindOf(state)
	switch kind {
	case kindWire:
		return p.signalThroughState(x, y, z, kind, state, d)
	case kindTorch:
		if d == dirUp {
			return p.signalThroughState(x, y, z, kind, state, d)
		}
		return 0
	case kindLever, kindButton:
		attached := attachedFace(state)
		if d == attached {
			return p.signalThroughState(x, y, z, kind, state, d)
		}
		return 0
	case kindPressurePlate:
		if d == dirDown {
			return p.signalThroughState(x, y, z, kind, state, d)
		}
		return 0
	case kindRepeater, kindObserver:
		return p.signalThroughState(x, y, z, kind, state, d)
	case kindComparator:
		return p.comparatorSignal(x, y, z, state, d)
	case kindTrappedChest:
		if d == dirDown {
			return p.trappedChestSignal(x, y, z)
		}
		return 0
	case kindDetectorRail:
		if d == dirDown && registry.StatePowered(state) {
			return 15
		}
		return 0
	case kindLectern:
		if d == dirDown && registry.StatePowered(state) {
			return 15
		}
		return 0
	case kindSculkSensor:
		if d == dirDown {
			return registry.StatePower(state)
		}
		return 0
	case kindLightningRod:
		if registry.StatePowered(state) && d == blocklogic.Opposite(facingOfState(state)) {
			return 15
		}
		return 0
	case kindTripHook:
		if registry.StatePowered(state) && d == blocklogic.Opposite(facingOfState(state)) {
			return 15
		}
		return 0
	}
	return 0
}

func attachedFace(state uint16) int {
	face := registry.StateValue(state, registry.PropFace)
	if b := registry.BlockOf(state); b == registry.BlockLever || isButton[b] {
		switch face {
		case "ceiling":
			return dirUp
		case "wall":
			return blocklogic.Opposite(facingOfState(state))
		default:
			return dirDown
		}
	}
	return dirDown
}

func (p *Physics) signalAt(x, y, z int32, d int) int {
	gx, gy, gz := x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2]
	return p.signalThrough(gx, gy, gz, p.w.BlockAt(gx, gy, gz), blocklogic.Opposite(d))
}

func (p *Physics) directAt(x, y, z int32, d int) int {
	gx, gy, gz := x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2]
	return p.directThrough(gx, gy, gz, p.w.BlockAt(gx, gy, gz), blocklogic.Opposite(d))
}

func (p *Physics) directSignalTo(x, y, z int32) int {
	best := 0
	for _, d := range updateNeighborOrder {
		if s := p.directAt(x, y, z, d); s > best {
			best = s
			if best >= 15 {
				break
			}
		}
	}
	return best
}

func (p *Physics) hasNeighborSignal(x, y, z int32) bool {
	for d := range dirCount {
		if p.signalAt(x, y, z, d) > 0 {
			return true
		}
	}
	return false
}

func (p *Physics) HasNeighborSignal(x, y, z int32) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.hasNeighborSignal(x, y, z)
}

func (p *Physics) bestNeighborSignal(x, y, z int32) int {
	best := 0
	for d := range dirCount {
		signal := p.signalAt(x, y, z, d)
		if signal >= 15 {
			return 15
		}
		best = max(best, signal)
	}
	return best
}

func (p *Physics) NeighborSignal(x, y, z int32) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bestNeighborSignal(x, y, z)
}

func (p *Physics) HasOwnOrNeighborSignal(x, y, z int32) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.w.BlockAt(x, y, z)
	kind := signalKindOf(state)
	if kind == kindOther {
		return p.hasNeighborSignal(x, y, z)
	}
	if kind == kindWire && registry.StatePower(state) > 0 {
		return true
	}
	for _, d := range updateNeighborOrder {
		var signal int
		switch kind {
		case kindComparator:
			signal = p.comparatorSignal(x, y, z, state, d)
		case kindTrappedChest:
			signal = p.trappedChestSignal(x, y, z)
		case kindJukebox:
			signal = p.jukeboxSignal(x, y, z)
		case kindTestBlock:
			signal = p.testBlockSignal(x, y, z, state)
		default:
			signal = p.signalThroughState(x, y, z, kind, state, d)
		}
		if signal > 0 {
			return true
		}
	}
	return p.hasNeighborSignal(x, y, z)
}
