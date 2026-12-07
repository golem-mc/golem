package world

import (
	"math"

	"github.com/golem-mc/golem/registry"
)

func PotentSulfurState(get func(x, y, z int32) uint16, state uint16, x, y, z int32) (next uint16, reset bool) {
	value := "dry"
	if above := fluidHolding(get(x, y+1, z)); above.kind == fluidWater && above.isSource() {
		below := get(x, y-1, z)
		fluid := fluidHolding(below)
		value = "wet"
		if fluid.kind == fluidNone || fluid.isSource() {
			cur := registry.StateValue(state, potentSulfurState)
			switch {
			case registry.BlockOf(below).InTag(continuousGeyser):
				value = "continuous"
			case registry.BlockOf(below).InTag(periodicGeyser):
				reset = cur != "erupting" && cur != "dormant"
				value = "dormant"
				if cur == "erupting" {
					value = "erupting"
				}
			}
		}
	}
	next, _ = registry.WithProp(state, potentSulfurState, value)
	return next, reset
}

func PotentSulfurErupts(state uint16) bool {
	v := registry.StateValue(state, potentSulfurState)
	return v == "erupting" || v == "continuous"
}

func PotentSulfurGeyserStart(state uint16, x, y, z int32) Effect {
	sound := registry.SoundBlockPotentSulfurGeyserEruption
	if registry.StateValue(state, potentSulfurState) == "continuous" {
		sound = registry.SoundBlockPotentSulfurGeyserContinuousEruption
	}
	return Effect{
		SoundID: sound, X: x, Y: y, Z: z, Volume: 1, Pitch: 1,
		GameEvent:      registry.GameEventBlockActivate,
		HasBlockAction: true, BlockActionBlock: int32(registry.BlockIDs["minecraft:potent_sulfur"]),
	}
}

func (p *Physics) potentSulfurShapeUpdate(x, y, z int32, state uint16, changes *[]BlockChange) {
	next, reset := PotentSulfurState(p.w.BlockAt, state, x, y, z)
	if reset {
		if be := p.w.BlockEntity(x, y, z); be != nil {
			be.UseLive(func(b *BlockEntity) { b.Countdown = -1 })
		}
	}
	if next == state {
		return
	}
	if p.setClientShaped(x, y, z, next, changes) && PotentSulfurErupts(next) && !PotentSulfurErupts(state) {
		p.effects = append(p.effects, PotentSulfurGeyserStart(next, x, y, z))
	}
}

const potentSulfurReach = 3.0

func (w *World) geyserPassable(x, y, z int32) bool {
	state := w.BlockAt(x, y, z)
	if state == airState || registry.BlockOf(state) == registry.BlockWater {
		return true
	}
	return len(CollisionBoxes(state)) == 0
}

func (w *World) PotentSulfurGasSource(x, y, z int32) (sy int32, ok bool) {
	for cy := y + 1; cy <= y+5; cy++ {
		state := w.BlockAt(x, cy, z)
		f := fluidHolding(state)
		water := f.kind == fluidWater && f.isSource()
		if !water || registry.BlockOf(state) != registry.BlockWater && !w.geyserPassable(x, cy, z) {
			if state != airState && !w.geyserPassable(x, cy, z) {
				return 0, false
			}
			return cy, true
		}
	}
	return 0, false
}

func (w *World) PotentSulfurLaunchHeight(x, y, z int32, waterBlocks int) int {
	height := 6 * waterBlocks
	for i := range height {
		if !w.geyserPassable(x, y+1+int32(i), z) {
			return i
		}
	}
	return height
}

func (w *World) PotentSulfurGasReaches(sx, sy, sz int32, ex, ey, ez float64) bool {
	bx, by, bz := int32(math.Floor(ex)), int32(math.Floor(ey)), int32(math.Floor(ez))
	if !w.geyserPassable(bx, by, bz) {
		return false
	}
	dx, dy, dz := ex-(float64(sx)+0.5), ey-(float64(sy)+0.5), ez-(float64(sz)+0.5)
	if dx*dx+dy*dy+dz*dz > potentSulfurReach*potentSulfurReach {
		return false
	}
	wy := ey - 1
	f := fluidHolding(w.BlockAt(bx, int32(math.Floor(wy)), bz))
	if f.kind != fluidWater || !f.isSource() {
		return false
	}
	fx, fy, fz := float64(sx)+0.5, float64(sy)-0.5, float64(sz)+0.5
	rx, ry, rz := ex-fx, wy-fy, ez-fz
	blocked := TraverseBlocks(fx, fy, fz, rx, ry, rz, func(x, y, z, _ int32) bool {
		for _, b := range CollisionBoxes(w.BlockAt(x, y, z)) {
			if _, _, ok := SegmentAABB(fx, fy, fz, rx, ry, rz,
				float64(x)+b.MinX, float64(y)+b.MinY, float64(z)+b.MinZ,
				float64(x)+b.MaxX, float64(y)+b.MaxY, float64(z)+b.MaxZ); ok {
				return true
			}
		}
		return false
	})
	return !blocked
}

var PotentSulfurStateProp = potentSulfurState
