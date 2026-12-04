package registry

import (
	"slices"
	"sync"
)

// DamageTypeTagID indexes a damage type's tag membership bitset. IDs stay
// valid across reloads, including pack-only tags.
type DamageTypeTagID uint16

const noDamageTypeTag DamageTypeTagID = unknownTag

var damageTagNames = slices.Clone(baseDamageTypeTagNames)
var damageTagMu sync.Mutex

func newDamageTypeTagTable(tags map[string][]string) tagTable[DamageTypeTagID, DamageType] {
	state := damageTypesNow.Load()
	members := namedTagIDs(tags, func(name string) (DamageType, bool) {
		id, ok := state.ids[name]
		return id, ok
	})
	damageTagMu.Lock()
	defer damageTagMu.Unlock()
	var extra []string
	for name := range tags {
		if !slices.Contains(damageTagNames, name) {
			extra = append(extra, name)
		}
	}
	slices.Sort(extra)
	for _, name := range extra {
		internDamageTag(name)
	}
	return newTagTable[DamageTypeTagID, DamageType](damageTagNames, members, len(state.names), false)
}

// DamageTypeTagOf binds a tag name at data and component decoding boundaries.
// An undefined tag holds nothing until a reload defines it.
func DamageTypeTagOf(name string) DamageTypeTagID {
	damageTagMu.Lock()
	defer damageTagMu.Unlock()
	return internDamageTag(name)
}

func internDamageTag(name string) DamageTypeTagID {
	if i := slices.Index(damageTagNames, name); i >= 0 {
		return DamageTypeTagID(i)
	}
	if len(damageTagNames) >= int(noDamageTypeTag) {
		return noDamageTypeTag
	}
	id := DamageTypeTagID(len(damageTagNames))
	damageTagNames = append(damageTagNames, name)
	return id
}

// InTag reports whether the damage type belongs to the tag.
func (d DamageType) InTag(tag DamageTypeTagID) bool {
	tbl := &tagsNow.Load().damageTable
	return d > 0 && tbl.InTag(d, tag)
}
