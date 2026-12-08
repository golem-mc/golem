package registry

import "slices"

const unknownTag = 0xffff

type tagTable[ID ~uint16, Member ~uint8 | ~uint16 | ~int32] struct {
	ids          map[string]ID
	words, count int
	bits         []uint64
	members      [][]Member
	defined      []bool
}

func newTagTable[ID ~uint16, Member ~uint8 | ~uint16 | ~int32](builtinNames []string, tags map[string][]int32, count int, keepMembers bool) tagTable[ID, Member] {
	names := make([]string, 0, len(builtinNames)+len(tags))
	names = append(names, builtinNames...)
	ids := make(map[string]ID, cap(names))
	for i, name := range names {
		ids[name] = ID(i)
	}
	for name := range tags {
		if _, ok := ids[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names[len(builtinNames):])
	words := len(names)
	words = (words + 63) / 64
	t := tagTable[ID, Member]{ids: ids, words: words, count: count, bits: make([]uint64, words*count), defined: make([]bool, len(names))}
	if keepMembers {
		t.members = make([][]Member, len(names))
	}
	for i, name := range names {
		id := ID(i)
		ids[name] = id
		members, defined := tags[name]
		t.defined[i] = defined
		for _, member := range members {
			if member < 0 || int(member) >= count {
				continue
			}
			t.bits[int(member)*words+int(id)/64] |= 1 << (id % 64)
			if keepMembers {
				t.members[i] = append(t.members[i], Member(member))
			}
		}
	}
	return t
}

func (t *tagTable[ID, Member]) id(name string) ID {
	if id, ok := t.ids[name]; ok {
		return id
	}
	return unknownTag
}

func (t *tagTable[ID, Member]) hasTag(name string) bool {
	id, ok := t.ids[name]
	return ok && t.defined[id]
}

func (t *tagTable[ID, Member]) InTag(member Member, tag ID) bool {
	return uint(member) < uint(t.count) && t.contains(int(member), tag)
}

func (t *tagTable[ID, Member]) contains(member int, tag ID) bool {
	word := int(tag) / 64
	return tag != unknownTag && word < t.words && t.bits[member*t.words+word]&(1<<(tag%64)) != 0
}

func builtinTagNames(registry string) []string {
	var names []string
	for _, r := range BuiltinTags {
		if r.Registry == registry {
			for _, t := range r.Tags {
				names = append(names, t.Name)
			}
		}
	}
	slices.Sort(names)
	return names
}

func builtinTagIDs(builtin []BuiltinTaggedRegistry, registry string) map[string][]int32 {
	tags := make(map[string][]int32)
	for _, r := range builtin {
		if r.Registry == registry {
			for _, t := range r.Tags {
				tags[t.Name] = t.IDs
			}
		}
	}
	return tags
}

func namedTagIDs[Member ~uint16 | ~int32](tags map[string][]string, idOf func(string) (Member, bool)) map[string][]int32 {
	ids := make(map[string][]int32, len(tags))
	for tag, entries := range tags {
		members := make([]int32, 0, len(entries))
		for _, name := range entries {
			if id, ok := idOf(name); ok {
				members = append(members, int32(id))
			}
		}
		ids[tag] = members
	}
	return ids
}
