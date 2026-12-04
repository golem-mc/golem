package registry

import "slices"

// EntityTypeInTag reports whether an entity type belongs to a tag, by the
// tag's name in the minecraft:entity_type tag registry.
func EntityTypeInTag(id int32, tag string) bool {
	t := &tagsNow.Load().entityTable
	return t.InTag(EntityType(id), t.id(tag))
}

// ItemTagExists reports whether the minecraft:item tag registry defines a tag
// of the name, which an item predicate's tag argument is looked up against.
func ItemTagExists(tag string) bool {
	return CurrentTagLookup().itemTagExists(tag)
}

func (lookup *TagLookup) itemTagExists(tag string) bool {
	return lookup.itemTable.hasTag(tag)
}

func syncTagsByName(sync []TaggedRegistry, registry string) map[string][]string {
	m := make(map[string][]string)
	for _, r := range sync {
		if r.Registry == registry {
			for _, tag := range r.Tags {
				m[tag.Name] = tag.Entries
			}
		}
	}
	return m
}

// DamageTypeTagExists reports whether the minecraft:damage_type registry
// has a tag of this name.
func DamageTypeTagExists(tag string) bool {
	return CurrentTagLookup().DamageTypeTagExists(tag)
}

func (lookup *TagLookup) DamageTypeTagExists(tag string) bool {
	return lookup.damageTable.hasTag(tag)
}

// EnchantmentInTag reports whether an enchantment is in a minecraft:enchantment
// tag; the table's exclusive-set test runs on it.
func EnchantmentInTag(id int32, tag string) bool {
	name, ok := EnchantmentName(id)
	if !ok {
		return false
	}
	return slices.Contains(tagsNow.Load().enchantment[tag], name)
}

// EnchantingTableIDs is the enchanting table's pool by numeric ID, in the
// loaded minecraft:in_enchanting_table tag's order: the registry's alphabetical
// order would land every weighted draw elsewhere.
func EnchantingTableIDs() []int32 {
	return EnchantmentTagIDs("minecraft:in_enchanting_table")
}

// EnchantmentTagIDs resolves an enchantment tag to member IDs in tag order,
// the order a weighted draw walks.
func EnchantmentTagIDs(tag string) []int32 {
	return CurrentTagLookup().enchantmentTagIDs(tag)
}

func (lookup *TagLookup) enchantmentTagIDs(tag string) []int32 {
	return lookup.enchantmentIDs[tag]
}
