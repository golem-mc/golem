package world

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

func IsChestBlock(b registry.Block) bool {
	return b == registry.BlockChest || b == registry.BlockTrappedChest || b.InTag(registry.TagIDCopperChests)
}

func ChestsConnect(block, partner registry.Block) bool {
	if block.InTag(registry.TagIDCopperChests) {
		return partner.InTag(registry.TagIDCopperChests)
	}
	return block == partner
}

func chestConnectedDir(state uint16) int {
	if registry.StateValue(state, registry.PropType) == "left" {
		return blocklogic.Clockwise(facingOfState(state))
	}
	return blocklogic.CounterClockwise(facingOfState(state))
}

func ChestPartnerStep(state uint16) (dx, dz int32) {
	d := dirDelta[chestConnectedDir(state)]
	return d[0], d[2]
}

func (w *World) ChestPair(x, y, z int32) (first, second [3]int32, ok bool) {
	return w.ChestPairForState(x, y, z, w.BlockAt(x, y, z))
}

func (w *World) ChestPairForState(x, y, z int32, state uint16) (first, second [3]int32, ok bool) {
	block := registry.BlockOf(state)
	if !IsChestBlock(block) {
		return first, second, false
	}
	typ := registry.StateValue(state, registry.PropType)
	if typ != "left" && typ != "right" {
		return first, second, false
	}
	dx, dz := ChestPartnerStep(state)
	pstate := w.BlockAt(x+dx, y, z+dz)
	if registry.BlockOf(pstate) != block {
		return first, second, false
	}
	ptyp := registry.StateValue(pstate, registry.PropType)
	if ptyp == "single" || ptyp == typ ||
		registry.StateValue(pstate, registry.PropFacing) != registry.StateValue(state, registry.PropFacing) {
		return first, second, false
	}
	here, there := [3]int32{x, y, z}, [3]int32{x + dx, y, z + dz}
	if typ == "right" {
		return here, there, true
	}
	return there, here, true
}

func (p *Physics) chestShapeUpdate(x, y, z int32, state uint16, d [3]int32) uint16 {
	toward := blocklogic.Opposite(directionOf(d))
	nstate := p.w.BlockAt(x-d[0], y-d[1], z-d[2])
	cur := registry.StateValue(state, registry.PropType)
	typ := cur
	if ChestsConnect(registry.BlockOf(state), registry.BlockOf(nstate)) && toward != dirUp && toward != dirDown {
		ntyp := registry.StateValue(nstate, registry.PropType)
		if typ == "single" && ntyp != "single" && facingOfState(nstate) == facingOfState(state) &&
			chestConnectedDir(nstate) == blocklogic.Opposite(toward) {
			typ = "left"
			if ntyp == "left" {
				typ = "right"
			}
		}
	} else if chestConnectedDir(state) == toward {
		typ = "single"
	}
	if typ == cur {
		return state
	}
	if next, ok := registry.WithProp(state, registry.PropType, typ); ok {
		return next
	}
	return state
}

type SittingCats interface {
	SittingCatIn(box Box) bool
}

// Set before sharing the world because readers take no lock.
func (w *World) SetSittingCats(c SittingCats) { w.sittingCats = c }

func (w *World) ChestBlockedAt(x, y, z int32) bool {
	return w.ChestBlockedAtBy(x, y, z, w.sittingCats)
}

// For callers that already hold the lock the registered cat source takes.
func (w *World) ChestBlockedAtBy(x, y, z int32, cats SittingCats) bool {
	if first, second, ok := w.ChestPair(x, y, z); ok {
		return w.chestBlockedByAbove(first[0], first[1], first[2], cats) ||
			w.chestBlockedByAbove(second[0], second[1], second[2], cats)
	}
	return w.chestBlockedByAbove(x, y, z, cats)
}

func (w *World) chestBlockedByAbove(x, y, z int32, cats SittingCats) bool {
	if w.conductorAbove(x, y, z) {
		return true
	}
	return cats != nil && cats.SittingCatIn(Box{
		MinX: float64(x), MinY: float64(y + 1), MinZ: float64(z),
		MaxX: float64(x + 1), MaxY: float64(y + 2), MaxZ: float64(z + 1)})
}

func (w *World) EnderChestBlockedAt(x, y, z int32) bool {
	return w.conductorAbove(x, y, z)
}

func (w *World) conductorAbove(x, y, z int32) bool {
	return w.ConductorAt(x, y+1, z)
}

func (w *World) ConductorAt(x, y, z int32) bool {
	return w.conductorState(x, y, z, w.BlockAt(x, y, z))
}

func (w *World) conductorState(x, y, z int32, state uint16) bool {
	if registry.IsShulkerBoxState(state) {
		progress, moving := w.shulkerLidsOpen.Load([3]int32{x, y, z})
		return !moving || progress.(int) == 0
	}
	return registry.IsRedstoneConductorState(state)
}

func (p *Physics) trappedChestSignal(x, y, z int32) int {
	be := p.w.BlockEntity(x, y, z)
	if be == nil {
		return 0
	}
	n := 0
	be.Use(func(b *BlockEntity) { n = b.Openers })
	return min(n, 15)
}

func (p *Physics) TrappedChestOpenersChanged(x, y, z int32) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var changes []BlockChange
	for _, at := range [2][3]int32{{x, y, z}, {x, y - 1, z}} {
		for _, d := range updateNeighborOrder {
			nx, ny, nz := at[0]+dirDelta[d][0], at[1]+dirDelta[d][1], at[2]+dirDelta[d][2]
			p.redstoneNeighborChanged(nx, ny, nz, p.w.BlockAt(nx, ny, nz), &changes, false, false)
		}
	}
	effects, primes := p.takeWake()
	return changes, effects, primes
}
