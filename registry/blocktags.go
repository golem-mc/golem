package registry

import (
	"maps"
	"slices"
)

// BlockTagID indexes a block tag, with built-in IDs stable across reloads.
type BlockTagID uint16

const noBlockTag BlockTagID = unknownTag

var baseBlockTagNames = func() []string {
	names := slices.AppendSeq([]string{"minecraft:consumable_does_not_teleport_to"}, maps.Keys(BlockTags))
	slices.Sort(names)
	return names
}()

// BlockTagLookup is an immutable snapshot of block tag membership.
type BlockTagLookup = tagTable[BlockTagID, Block]

// BlockTagOf returns the ID of a block tag or an ID with no members for an unknown name.
func BlockTagOf(tag string) BlockTagID { return CurrentBlockTags().id(tag) }

// CurrentBlockTags returns the current snapshot, replaced on each tag reload.
func CurrentBlockTags() *BlockTagLookup { return &tagsNow.Load().blockTable }

// InTag reports whether the block is in the tag, vanilla's BlockState.is(TagKey).
func (b Block) InTag(t BlockTagID) bool {
	return b < BlockCount && CurrentBlockTags().contains(int(b), t)
}

// NameInTag is InTag for a registry name; a name that is no block is in no tag.
//
// Deprecated: resolve the name once with BlockByName and use Block.InTag.
func NameInTag(name string, t BlockTagID) bool {
	b, ok := blockByName[name]
	return ok && b.InTag(t)
}

// BlockTagMembers returns the names of the blocks a block tag groups, after
// the data packs, or false for a tag nothing defines.
func BlockTagMembers(tag string) ([]string, bool) {
	return CurrentTagLookup().BlockTagMembers(tag)
}

func (lookup *TagLookup) BlockTagMembers(tag string) ([]string, bool) {
	m, ok := lookup.blockTags[tag]
	return m, ok
}

// BlockTagNames returns every block tag name, sorted.
func BlockTagNames() []string {
	return slices.Sorted(maps.Keys(tagsNow.Load().blockTags))
}

// Blocks returns the tag's members in encounter order; the returned slice is immutable.
func (tag BlockTagID) Blocks() []Block {
	tbl := CurrentBlockTags()
	if int(tag) >= len(tbl.members) {
		return nil
	}
	return tbl.members[tag]
}
