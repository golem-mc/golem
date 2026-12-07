package protocol

const (
	keptDamage uint8 = 1 << iota
	keptStoredEnchantments
	keptRecipes
	keptDebugStick
	keptMapDecorations
)

func keptBit(component int32) uint8 {
	switch component {
	case DataComponentDamage:
		return keptDamage
	case DataComponentStoredEnchantments:
		return keptStoredEnchantments
	case DataComponentRecipes:
		return keptRecipes
	case DataComponentDebugStickState:
		return keptDebugStick
	case DataComponentMapDecorations:
		return keptMapDecorations
	}
	return 0
}

// KeepEmpty makes the stack carry an empty value for the component, reporting false for a component whose empty value is its absence.
func (s *ItemStack) KeepEmpty(component int32) bool {
	bit := keptBit(component)
	if bit == 0 {
		return false
	}
	s.clearComponent(component)
	s.clearRemoval(component)
	s.NotePatch(component)
	s.kept |= bit
	return true
}

// KeptEmpty reports whether the stack carries the component with an empty value.
func (s ItemStack) KeptEmpty(component int32) bool {
	bit := keptBit(component)
	if bit == 0 || s.kept&bit == 0 {
		return false
	}
	switch component {
	case DataComponentDamage:
		return s.Damage == 0
	case DataComponentStoredEnchantments:
		return len(s.StoredEnchantments) == 0
	case DataComponentRecipes:
		return len(s.Recipes) == 0
	case DataComponentDebugStickState:
		return len(s.DebugStick) == 0
	}
	return len(s.MapDecorations) == 0
}

func (s ItemStack) sameKeptEmpty(other *ItemStack) bool {
	if s.kept == 0 && other.kept == 0 {
		return true
	}
	for _, component := range [...]int32{DataComponentDamage, DataComponentStoredEnchantments, DataComponentRecipes, DataComponentDebugStickState, DataComponentMapDecorations} {
		if s.KeptEmpty(component) != other.KeptEmpty(component) {
			return false
		}
	}
	return true
}
