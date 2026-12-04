package registry

// EntityTypeTagID indexes an entity type tag, with built-in IDs stable across reloads.
type EntityTypeTagID uint16

const noEntityTypeTag EntityTypeTagID = unknownTag

var baseEntityTypeTagNames = builtinTagNames("minecraft:entity_type")

// EntityTypeTagLookup is an immutable snapshot of entity type tag membership.
type EntityTypeTagLookup = tagTable[EntityTypeTagID, EntityType]

// EntityTypeTagOf returns the ID of an entity type tag or an ID with no members for an unknown name.
func EntityTypeTagOf(tag string) EntityTypeTagID { return tagsNow.Load().entityTable.id(tag) }

// InTag reports whether the entity type belongs to the tag.
func (t EntityType) InTag(tag EntityTypeTagID) bool {
	return tagsNow.Load().entityTable.InTag(t, tag)
}
