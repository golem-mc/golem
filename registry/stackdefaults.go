package registry

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

type itemPrototypeValues struct {
	common    nbt.Tag
	overrides itemPrototypeOverrides
}

type itemPrototypeOverrides map[int32]nbt.Tag

func itemPrototypeTag(snbt string) nbt.Tag {
	tag, end, err := nbt.ParseValueTag(snbt)
	if err != nil || end != len(snbt) {
		panic("invalid generated item prototype: " + snbt)
	}
	return tag
}

func itemPrototypeValue(item, component int32) nbt.Tag {
	values, ok := itemPrototypeDefaults[component]
	if !ok || !itemHasComponentDefault(item, component) {
		return nil
	}
	if value, ok := values.overrides[item]; ok {
		return value
	}
	return values.common
}

// KeepEmptyComponent makes the stack carry an explicitly set empty value for a component its item does not default.
func KeepEmptyComponent(stack *protocol.ItemStack, component int32) {
	if itemPrototypeValue(stack.ItemID, component) == nil {
		stack.KeepEmpty(component)
	}
}

func resetDefaultComponent(stack *protocol.ItemStack, component int32, value nbt.Tag) bool {
	prototype := itemPrototypeValue(stack.ItemID, component)
	if prototype == nil || !nbt.Equal(canonicalComponentList(value), prototype) {
		return false
	}
	stack.ResetComponent(component)
	return true
}

func canonicalComponentList(value nbt.Tag) nbt.Tag {
	if list, ok := value.(nbt.List); ok && len(list.Items) == 0 {
		return nbt.List{}
	}
	return value
}

// StackComponentOrDefault returns a component's stored value or a copy of its generated prototype value.
func StackComponentOrDefault(stack protocol.ItemStack, name string) nbt.Tag {
	name = Qualify(name)
	component, ok := ComponentID(name)
	if !ok || stack.Removes(component) {
		return nil
	}
	if value := StackComponents(stack)[name]; value != nil {
		return canonicalComponentList(value)
	}
	if value := itemPrototypeValue(stack.ItemID, component); value != nil {
		return nbt.Copy(value)
	}
	if component == protocol.DataComponentItemName && itemHasComponentDefault(stack.ItemID, component) {
		if key, ok := ItemTranslationKey(stack.ItemID); ok {
			return protocol.TextTag(protocol.Text{Translate: key})
		}
	}
	return nil
}

// SetStackBlockState sets the stack's block state, clearing the patch when it matches the item's prototype.
func SetStackBlockState(stack *protocol.ItemStack, props nbt.CompoundTag) bool {
	return resetDefaultComponent(stack, protocol.DataComponentBlockState, props) || stack.SetBlockStatePropertiesTag(props)
}

// StackBlockState returns a mutable copy of the stack's effective block state.
func StackBlockState(stack protocol.ItemStack) *nbt.OrderedCompound {
	if tag, ok := stack.BlockStatePropertiesTag(); ok {
		return tag
	}
	if !stack.Removes(protocol.DataComponentBlockState) {
		if tag, ok := itemPrototypeValue(stack.ItemID, protocol.DataComponentBlockState).(nbt.CompoundTag); ok {
			return nbt.ShallowCopyCompound(tag)
		}
	}
	return &nbt.OrderedCompound{}
}
