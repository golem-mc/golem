package world

import "github.com/golem-mc/golem/registry"

func RemovalLeaves(state uint16) uint16 {
	return fluidHolding(state).createLegacy()
}

func HoldsWater(state uint16) bool {
	return fluidHolding(state).kind == fluidWater
}

func HoldsFluid(state uint16) bool {
	return fluidHolding(state).kind != fluidNone
}

func HoldsFluidSource(state uint16) bool {
	return fluidHolding(state).isSource()
}

func IsLowerHalfBelow(w BlockReader, block registry.Block, x, y, z int32) bool {
	below := w.BlockAt(x, y-1, z)
	return registry.BlockOf(below) == block && registry.StateValue(below, registry.PropHalf) == "lower"
}

func isDoublePlantState(b registry.Block, age int) bool {
	if !b.IsDoublePlant() {
		return false
	}
	if b == registry.BlockPitcherCrop {
		return age >= 3
	}
	return true
}

func (w *World) DoublePlantSurvives(state uint16, x, y, z int32) bool {
	return doublePlantSurvives(w, state, x, y, z)
}

func doublePlantSurvives(w BlockReader, state uint16, x, y, z int32) bool {
	block := registry.BlockOf(state)
	if registry.StateValue(state, registry.PropHalf) == "upper" {
		return IsLowerHalfBelow(w, block, x, y, z)
	}
	belowState := w.BlockAt(x, y-1, z)
	if int(belowState) >= registry.StateCount {
		return false
	}
	below := registry.BlockOf(belowState)
	switch block {
	case registry.BlockSmallDripleaf:
		if below.InTag(registry.TagIDSupportsSmallDripleaf) {
			return true
		}
		fs := fluidHolding(w.BlockAt(x, y, z))
		return fs.kind == fluidWater && fs.isSource() && below.InTag(registry.TagIDSupportsVegetation)
	case registry.BlockTallSeagrass:
		return registry.FaceSturdy(belowState, dirUp, registry.SupportFull) &&
			!below.InTag(registry.TagIDCannotSupportSeagrass)
	case registry.BlockPitcherCrop:
		return rawLightAt(w, x, y, z) >= 8 && below.InTag(registry.TagIDSupportsCrops)
	}
	return below.InTag(registry.TagIDSupportsVegetation)
}

func isDoublePlantHalf(block registry.Block, state uint16) bool {
	return block.IsDoublePlant() && (block != registry.BlockPitcherCrop || isDoublePlantState(block, stateIntOr(state, registry.PropAge, 0)))
}

func (p *Physics) doublePlantUpdate(x, y, z int32, block registry.Block, state uint16, from [3]int32, changes *[]BlockChange) {
	lower := registry.StateValue(state, registry.PropHalf) == "lower"
	partnerChecked := from[0] == 0 && from[2] == 0 && lower == (from[1] == 1)
	if partnerChecked {
		partner := p.w.BlockAt(x, y+from[1], z)
		if registry.BlockOf(partner) != block || (registry.StateValue(partner, registry.PropHalf) == "lower") == lower {
			p.breakWithDrop(x, y, z, changes)
			return
		}
		if !lower {
			return
		}
	}
	if !p.w.DoublePlantSurvives(state, x, y, z) {
		p.breakWithDrop(x, y, z, changes)
	}
}
