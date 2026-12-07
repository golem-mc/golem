package world

import "github.com/golem-mc/golem/registry"

func ChestConnectedOffset(state uint16) (dx, dz int32, ok bool) {
	switch registry.StateValue(state, registry.PropFacing) {
	case "north":
		dx = 1
	case "east":
		dz = 1
	case "south":
		dx = -1
	case "west":
		dz = -1
	default:
		return 0, 0, false
	}
	switch registry.StateValue(state, registry.PropType) {
	case "left":
		return dx, dz, true
	case "right":
		return -dx, -dz, true
	}
	return 0, 0, false
}

func CopperChestStage(b registry.Block) (int, bool) {
	if bare, ok := b.Unwaxed(); ok {
		b = bare
	}
	switch b {
	case registry.BlockCopperChest:
		return 0, true
	case registry.BlockExposedCopperChest:
		return 1, true
	case registry.BlockWeatheredCopperChest:
		return 2, true
	case registry.BlockOxidizedCopperChest:
		return 3, true
	}
	return 0, false
}

func LeastOxidizedCopperChest(b, partner registry.Block) registry.Block {
	sa, aok := CopperChestStage(b)
	sb, bok := CopperChestStage(partner)
	if !aok || !bok {
		return b
	}
	na, np := b, partner
	bareB, waxedB := b.Unwaxed()
	barePartner, waxedPartner := partner.Unwaxed()
	if waxedB != waxedPartner {
		if waxedB {
			na = bareB
		}
		if waxedPartner {
			np = barePartner
		}
	}
	if sb < sa {
		return np
	}
	return na
}

func (p *Physics) copperChestShapeUpdate(x, y, z int32, state uint16, d [3]int32) uint16 {
	dx, dz, ok := ChestConnectedOffset(state)
	if !ok || dx != -d[0] || dz != -d[2] || d[1] != 0 {
		return state
	}
	partner := registry.BlockOf(p.w.BlockAt(x+dx, y, z+dz))
	if !partner.InTag(registry.TagIDCopperChests) || registry.BlockOf(state) == partner {
		return state
	}
	if next, ok := registry.WithPropertiesOf(partner, state); ok {
		return next
	}
	return state
}
