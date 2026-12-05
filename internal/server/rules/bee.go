package rules

import "github.com/golem-mc/golem/registry"

func BeeAttracts(state uint16) bool {
	b := registry.BlockOf(state)
	if !b.InTag(registry.TagIDBeeAttractive) {
		return false
	}
	if registry.StateBool(state, registry.PropWaterlogged) {
		return false
	}
	if b == registry.BlockSunflower {
		return registry.StateValue(state, registry.PropHalf) == "upper"
	}
	return true
}

func BeeGrownCrop(state uint16) (uint16, bool) {
	block := registry.BlockOf(state)
	if !block.InTag(registry.TagIDBeeGrowables) {
		return 0, false
	}
	switch block {
	case registry.BlockCaveVines, registry.BlockCaveVinesPlant:
		if registry.StateBool(state, registry.PropBerries) {
			return 0, false
		}
		return registry.WithBool(state, registry.PropBerries, true)
	case registry.BlockTorchflowerCrop:

		if age, _ := registry.StateInt(state, registry.PropAge); age == 1 {
			return registry.BlockTorchflower.DefaultState(), true
		}
	case registry.BlockWheat, registry.BlockCarrots, registry.BlockPotatoes, registry.BlockBeetroots,
		registry.BlockMelonStem, registry.BlockPumpkinStem, registry.BlockSweetBerryBush:
	default:
		return 0, false
	}

	age, ok := registry.StateInt(state, registry.PropAge)
	if !ok {
		return 0, false
	}
	return registry.WithInt(state, registry.PropAge, age+1)
}
