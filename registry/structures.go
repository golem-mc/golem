package registry

import (
	"slices"
	"sync/atomic"
)

var packStructures atomic.Pointer[[]string]

// ApplyPackStructures sets the structures the data packs add; nil clears them.
func ApplyPackStructures(ids []string) {
	if len(ids) == 0 {
		packStructures.Store(nil)
		return
	}
	packStructures.Store(&ids)
}

// StructureExists reports whether the structure registry holds the id, whether built in or from a data pack.
func StructureExists(id string) bool {
	if slices.Contains(structureIDs, id) {
		return true
	}
	p := packStructures.Load()
	return p != nil && slices.Contains(*p, id)
}

// StructureTagMembers returns the structures a tag holds, nested tags expanded, and false for a tag that does not exist.
func StructureTagMembers(tag string) ([]string, bool) {
	members, ok := structureTags[tag]
	if !ok {
		return nil, false
	}
	var out []string
	for _, m := range members {
		if inner, isTag := cutHash(m); isTag {
			sub, _ := StructureTagMembers(inner)
			out = append(out, sub...)
		} else {
			out = append(out, m)
		}
	}
	return out, true
}

func cutHash(s string) (string, bool) {
	if len(s) > 0 && s[0] == '#' {
		return s[1:], true
	}
	return s, false
}

// PointOfInterestID returns the registry ID of a point-of-interest type, or false for an unknown name.
func PointOfInterestID(id string) (int32, bool) {
	i := slices.Index(pointOfInterestTypes, id)
	return int32(i), i >= 0
}

func pointOfInterestTypeName(id int32) (string, bool) {
	if id < 0 || int(id) >= len(pointOfInterestTypes) {
		return "", false
	}
	return pointOfInterestTypes[id], true
}

// PointOfInterestTypeExists reports whether the point of interest registry holds the id.
func PointOfInterestTypeExists(id string) bool { return slices.Contains(pointOfInterestTypes, id) }

// PointOfInterestTagExists reports whether the point of interest registry has a tag of the name.
func PointOfInterestTagExists(tag string) bool {
	return CurrentTagLookup().PointOfInterestTagExists(tag)
}

// PointOfInterestTagExists reports whether this tag snapshot defines the point-of-interest tag.
func (lookup *TagLookup) PointOfInterestTagExists(tag string) bool {
	return lookup.poiTable.hasTag(tag)
}

// PointOfInterestTagMembers returns the point-of-interest types a tag holds, and false for a tag that does not exist.
func PointOfInterestTagMembers(tag string) ([]string, bool) {
	return CurrentTagLookup().PointOfInterestTagMembers(tag)
}

// PointOfInterestTagMembers returns the point-of-interest types a tag holds in this tag snapshot.
func (lookup *TagLookup) PointOfInterestTagMembers(tag string) ([]string, bool) {
	return lookup.builtinTagMembers("minecraft:point_of_interest_type", tag, pointOfInterestTypeName)
}
