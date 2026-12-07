package world

import (
	"github.com/golem-mc/golem/registry"
)

const leafTickDelay = 1

const leafTickEvent = 1 << 6

func (p *Physics) scheduleLeaf(x, y, z int32, due int64) {
	p.scheduleBooked(p.leafBooked, x, y, z, due, leafTickEvent)
}

func (p *Physics) leafShapeUpdate(x, y, z int32, state, changed uint16) {
	if i := leafDistanceOf(changed) + 1; i != 1 || leafDistanceOf(state) != 1 {
		p.scheduleLeaf(x, y, z, p.now+leafTickDelay)
	}
}

func leafDistanceOf(state uint16) int {
	b := registry.BlockOf(state)
	if b.IsPreventsNearbyLeafDecay() {
		return 0
	}
	if b.IsLeaves() {
		if d, ok := registry.StateInt(state, registry.PropDistance); ok {
			return d
		}
	}
	return 7
}

func leafDistanceAround(w *World, x, y, z int32) int {
	d := 7
	for _, delta := range [6][3]int32{
		{0, 0, -1}, {0, 0, 1}, {0, -1, 0}, {0, 1, 0}, {-1, 0, 0}, {1, 0, 0},
	} {
		if v := leafDistanceOf(w.BlockAt(x+delta[0], y+delta[1], z+delta[2])) + 1; v < d {
			d = v
		}
	}
	return d
}

func (p *Physics) leafTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	block := registry.BlockOf(state)
	if !block.IsLeaves() {
		return
	}
	want := leafDistanceAround(p.w, x, y, z)
	current, ok := registry.StateInt(state, registry.PropDistance)
	if !ok || want == current {
		return
	}
	if next, ok := registry.WithInt(state, registry.PropDistance, want); ok {
		p.setShaped(x, y, z, next, changes)
	}
}

func (p *Physics) leafDecay(x, y, z int32, state uint16, changes *[]BlockChange, decays *[]Decay) {
	if p.listens(HookLeaves) {
		d := HookDecision{Kind: HookLeaves, X: x, Y: y, Z: z, Old: state}
		if p.ask(&d) {
			return
		}
	}
	p.setShaped(x, y, z, fluidHolding(state).createLegacy(), changes)
	*decays = append(*decays, Decay{X: x, Y: y, Z: z, State: state})
}

type Decay struct {
	X, Y, Z int32
	State   uint16
}

// Deliberately unlike vanilla, placed leaves are never waterlogged.
func (w *World) LeafStateForPlacement(block registry.Block, x, y, z int32) uint16 {
	state, ok := registry.WithBool(block.DefaultState(), registry.PropPersistent, true)
	if !ok {
		return 0
	}
	state, _ = registry.WithInt(state, registry.PropDistance, leafDistanceAround(w, x, y, z))
	return state
}
