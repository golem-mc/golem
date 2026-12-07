package world

import (
	"github.com/golem-mc/golem/registry"
)

const scaffoldingStabilityMax = 7

const scaffoldingTickDelay = 1

const scaffoldingTickEvent = 1<<5 | 1<<6 | 1<<7 | 5

func (p *Physics) scheduleScaffolding(x, y, z int32, due int64) {
	p.scheduleBooked(p.scaffoldingBooked, x, y, z, due, scaffoldingTickEvent)
}

func scaffoldingDistanceOf(state uint16) int {
	return stateIntOr(state, registry.PropDistance, scaffoldingStabilityMax)
}

func scaffoldingDistance(w BlockReader, x, y, z int32) int {
	below := w.BlockAt(x, y-1, z)
	d := scaffoldingStabilityMax
	if int(below) < registry.StateCount {
		switch {
		case registry.BlockOf(below) == registry.BlockScaffolding:
			d = scaffoldingDistanceOf(below)
		case registry.FaceSturdy(below, dirUp, registry.SupportFull):
			return 0
		}
	}
	for _, side := range horizontal4 {
		s := w.BlockAt(x+side[0], y, z+side[1])
		if registry.BlockOf(s) != registry.BlockScaffolding {
			continue
		}
		if v := scaffoldingDistanceOf(s) + 1; v < d {
			d = v
		}
	}
	return d
}

func scaffoldingBottom(w *World, x, y, z int32, distance int) bool {
	if distance == 0 {
		return false
	}
	return registry.BlockOf(w.BlockAt(x, y-1, z)) != registry.BlockScaffolding
}

func (w *World) ScaffoldingRefusesPlacement(x, y, z int32) bool {
	if registry.BlockOf(w.BlockAt(x, y, z)) == registry.BlockScaffolding {
		return false
	}
	return scaffoldingDistance(w, x, y, z) == scaffoldingStabilityMax
}

func (w *World) ScaffoldingStateForPlacement(placed uint16, x, y, z int32) uint16 {
	if int(placed) >= registry.StateCount {
		return placed
	}
	distance := scaffoldingDistance(w, x, y, z)
	if s, ok := registry.WithInt(placed, registry.PropDistance, distance); ok {
		s, _ = registry.WithBool(s, registry.PropBottom, scaffoldingBottom(w, x, y, z, distance))
		return s
	}
	return placed
}

func (p *Physics) scaffoldingTick(x, y, z int32, state uint16, changes *[]BlockChange, falls *[]FallingSpawn) {
	if registry.BlockOf(state) != registry.BlockScaffolding {
		return
	}
	stoodAt := scaffoldingDistanceOf(state)
	distance := scaffoldingDistance(p.w, x, y, z)
	newState, _ := registry.WithInt(state, registry.PropDistance, distance)
	newState, _ = registry.WithBool(newState, registry.PropBottom, scaffoldingBottom(p.w, x, y, z, distance))
	if distance == scaffoldingStabilityMax {
		if stoodAt == scaffoldingStabilityMax {
			p.fallSpawn(x, y, z, newState, changes, falls)
		} else {
			p.popBlock(x, y, z, state, changes)
		}
		return
	}
	if newState != state {
		p.setShaped(x, y, z, newState, changes)
	}
}
