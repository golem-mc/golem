package nbt

import (
	"iter"
	"slices"
)

// CollectionValues iterates the elements of a list or typed array, or returns nil for other tags.
func CollectionValues(tag Tag) iter.Seq[Tag] {
	switch v := tag.(type) {
	case List:
		return collectionValues(v.Items, ListElement)
	case ByteArray:
		return collectionValues(v, func(n byte) Tag { return Byte(n) })
	case IntArray:
		return collectionValues(v, func(n int32) Tag { return Int(n) })
	case LongArray:
		return collectionValues(v, func(n int64) Tag { return Long(n) })
	}
	return nil
}

func collectionValues[T any](values []T, tag func(T) Tag) iter.Seq[Tag] {
	return func(yield func(Tag) bool) {
		for _, v := range values {
			if !yield(tag(v)) {
				return
			}
		}
	}
}

// NewList builds a homogeneous list.
func NewList(items []Tag) List {
	return normalizedList(items, true)
}

// ListOf builds a list holding items as they are.
func ListOf(items []Tag) List {
	if len(items) == 0 {
		return List{Elem: TypeEnd}
	}
	return List{Elem: listElem(items, items[0].Type()), Items: items}
}

// wrapIfNeeded wraps a mixed list's entry under the empty name unless it is a compound that
// does not itself look like a wrapper.
func wrapIfNeeded(item Tag) CompoundTag {
	if compound, ok := unwrappedCompound(item); ok {
		return compound
	}
	return Compound{"": item}
}

func unwrappedCompound(item Tag) (CompoundTag, bool) {
	if compound, ok := item.(CompoundTag); ok {
		_, wrapper := unwrap(item)
		return compound, !wrapper
	}
	return nil, false
}

// normalizedList wraps parser-owned slices in place; other callers keep their aliases.
func normalizedList(items []Tag, copyMixed bool) List {
	if len(items) == 0 {
		return List{Elem: TypeEnd}
	}
	if heterogeneous(items) {
		if copyMixed {
			items = slices.Clone(items)
		}
		for i, item := range items {
			items[i] = wrapIfNeeded(item)
		}
		return List{Elem: TypeCompound, Items: items}
	}
	return List{Elem: items[0].Type(), Items: items}
}
