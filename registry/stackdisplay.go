package registry

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

// ComponentID is the registry ID of a data component type by name.
func ComponentID(name string) (int32, bool) {
	id, ok := ItemComponentIDs[name]
	return id, ok
}

// DropRemovalsWithoutDefault takes out the stack's removals of components its item prototype lacks, as a decoded patch does.
func DropRemovalsWithoutDefault(stack *protocol.ItemStack) {
	if stack.Removed == (protocol.Removals{}) {
		return
	}
	for _, name := range stack.RemovedNames() {
		if id, ok := ComponentID(name); ok && !ItemHasComponentDefault(stack.ItemID, name) {
			stack.ResetComponent(id)
		}
	}
}

var componentNames = func() map[int32]string {
	names := make(map[int32]string, len(ItemComponentIDs))
	for name, id := range ItemComponentIDs {
		names[id] = name
	}
	return names
}()

func addDisplayComponents(stack protocol.ItemStack, components nbt.Compound) {
	if model, ok := stack.ItemModelOf(); ok {
		components["minecraft:item_model"] = nbt.String(model)
	}
	if style, ok := stack.TooltipStyleOf(); ok {
		components["minecraft:tooltip_style"] = nbt.String(style)
	}
	if rarity, ok := stack.RarityOf(); ok && rarity != int32(RarityOf(stack.ItemID)) {
		if name, ok := rarityName(Rarity(rarity)); ok {
			components["minecraft:rarity"] = nbt.String(name)
		}
	}
	if hide, hidden := stack.HiddenTooltipOf(); hide || len(hidden) > 0 {
		tooltip := nbt.NewOrderedCompound(2)
		if hide {
			tooltip.Set("hide_tooltip", nbt.Byte(1))
		}
		names := make([]nbt.Tag, 0, len(hidden))
		for _, id := range hidden {
			if name, ok := componentNames[id]; ok {
				names = append(names, nbt.String(name))
			}
		}
		if len(names) > 0 {
			tooltip.Set("hidden_components", nbt.List{Elem: nbt.TypeString, Items: names})
		}
		components["minecraft:tooltip_display"] = tooltip
	}
	if sound, ok := stack.BreakSoundOf(); ok {
		if tag, ok := soundHolderTag(sound); ok {
			components["minecraft:break_sound"] = tag
		}
	}
}

var rarityNames = [...]string{"common", "uncommon", "rare", "epic"}

func rarityName(r Rarity) (string, bool) {
	if r < 0 || int(r) >= len(rarityNames) {
		return "", false
	}
	return rarityNames[r], true
}

func readDisplayComponent(stack *protocol.ItemStack, name string, value nbt.Tag, exact bool) (ok, modeled bool) {
	switch name {
	case "minecraft:item_model", "minecraft:tooltip_style":
		id, ok := value.(nbt.String)
		if !ok || !protocol.ValidIdentifier(string(id)) {
			return false, true
		}
		if name == "minecraft:item_model" {
			if own, _ := ItemName(stack.ItemID); exact || Qualify(string(id)) != own {
				stack.SetItemModel(Qualify(string(id)))
			}
		} else {
			stack.SetTooltipStyle(Qualify(string(id)))
		}
	case "minecraft:rarity":
		text, ok := value.(nbt.String)
		if !ok {
			return false, true
		}
		for i, n := range rarityNames {
			if n == string(text) {
				if exact || Rarity(i) != RarityOf(stack.ItemID) {
					stack.SetRarity(int32(i))
				}
				return true, true
			}
		}
		return false, true
	case "minecraft:tooltip_display":
		compound, ok := nbt.CompoundView(value)
		if !ok {
			return false, true
		}
		hide := false
		if tag, present := compound["hide_tooltip"]; present {
			b, ok := nbt.ByteValue(tag)
			if !ok {
				return false, true
			}
			hide = b != 0
		}
		var ids []int32
		if tag, present := compound["hidden_components"]; present {
			list, ok := tag.(nbt.List)
			if !ok {
				return false, true
			}
			for _, item := range list.Items {
				n, ok := item.(nbt.String)
				if !ok {
					return false, true
				}
				id, ok := ComponentID(Qualify(string(n)))
				if !ok {
					return false, true
				}
				if !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
			}
		}
		if exact || hide || len(ids) > 0 {
			stack.SetTooltipDisplay(hide, ids)
		}
	case "minecraft:break_sound":
		sound, ok := soundHolderOf(value)
		if !ok {
			return false, true
		}
		if !exact {
			if id, ok := SoundEventID(defaultBreakSound(Item(stack.ItemID))); ok && sound == (protocol.SoundHolder{ID: id}) {
				return true, true
			}
		}
		var out protocol.Buffer
		putSoundHolder(&out, sound)
		stack.SetRaw(protocol.RawComponent{Type: protocol.DataComponentBreakSound, Data: out.Bytes()})
	default:
		return false, false
	}
	return true, true
}

func defaultBreakSound(item Item) string {
	switch item {
	case ItemShield:
		return "minecraft:item.shield.break"
	case ItemWolfArmor:
		return "minecraft:item.wolf_armor.break"
	}
	return "minecraft:entity.item.break"
}
