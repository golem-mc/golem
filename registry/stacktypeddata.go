package registry

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

func typedEntityDataOf(value nbt.Tag, lookup func(string) (int32, bool)) (int32, nbt.CompoundTag, bool) {
	tag, ok := compoundTagOrSNBT(value)
	if !ok {
		return 0, nil, false
	}
	name, ok := tag.Entries()["id"].(nbt.String)
	if !ok || !protocol.ValidIdentifier(string(name)) {
		return 0, nil, false
	}
	id, ok := lookup(Qualify(string(name)))
	if !ok {
		return 0, nil, false
	}
	rest := nbt.ShallowCopyCompound(tag)
	rest.Delete("id")
	return id, rest, true
}

func typedEntityDataTag(name string, tag nbt.CompoundTag) nbt.CompoundTag {
	out := nbt.ShallowCopyCompound(tag)
	out.Set("id", nbt.String(name))
	return out
}

func compoundTagOrSNBT(value nbt.Tag) (nbt.CompoundTag, bool) {
	switch v := value.(type) {
	case nbt.CompoundTag:
		return v, true
	case nbt.String:
		tag, err := nbt.ParseOrderedSNBT(string(v))
		return tag, err == nil
	}
	return nil, false
}

func compoundOrSNBT(value nbt.Tag) (nbt.Compound, bool) {
	tag, ok := compoundTagOrSNBT(value)
	if !ok {
		return nil, false
	}
	view := tag.Entries()
	if view == nil {
		view = nbt.Compound{}
	}
	return view, true
}
