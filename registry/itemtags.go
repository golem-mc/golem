package registry

// ItemTagID indexes an item tag, with built-in IDs stable across reloads.
type ItemTagID uint16

const noItemTag ItemTagID = unknownTag

var baseItemTagNames = builtinTagNames("minecraft:item")

// ItemTagLookup is an immutable snapshot of item tag membership.
type ItemTagLookup = tagTable[ItemTagID, Item]

// ItemTagOf returns the ID of an item tag or an ID with no members for an unknown name.
func ItemTagOf(tag string) ItemTagID { return tagsNow.Load().itemTable.id(tag) }

// InTag reports whether the item belongs to the tag.
func (item Item) InTag(tag ItemTagID) bool { return tagsNow.Load().itemTable.InTag(item, tag) }

func itemTagIDs(builtin []BuiltinTaggedRegistry) map[string][]int32 {
	return builtinTagIDs(builtin, "minecraft:item")
}
