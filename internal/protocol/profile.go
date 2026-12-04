package protocol

import (
	"maps"
	"slices"

	"github.com/golem-mc/golem/nbt"
	"github.com/google/uuid"
)

func ProfileToTag(raw []byte) (nbt.Compound, bool) {
	tag := nbt.Compound{}
	if !writeProfileTag(raw, tag) {
		return nil, false
	}
	return tag, true
}

func OrderedProfileToTag(raw []byte) (*nbt.OrderedCompound, bool) {
	tag := &nbt.OrderedCompound{}
	if !writeProfileTag(raw, tag) {
		return nil, false
	}
	return tag, true
}

func writeProfileTag(raw []byte, tag nbt.CompoundTag) bool {
	r := NewReader(raw)
	var id uuid.UUID
	var name string
	hasID, hasName := false, false
	complete := r.ReadBool()
	if complete {
		id = r.ReadUUID()
		name = r.ReadString(16)
		hasID, hasName = true, true
	} else {
		if r.ReadBool() {
			name = r.ReadString(16)
			hasName = true
		}
		if r.ReadBool() {
			id = r.ReadUUID()
			hasID = true
		}
	}
	count := r.ReadVarInt()
	if r.Err() != nil || count < 0 || count > 16 {
		return false
	}
	properties := make([]nbt.Tag, 0, count)
	for range count {
		var property nbt.CompoundTag = nbt.Compound{}
		if _, ordered := tag.(*nbt.OrderedCompound); ordered {
			property = &nbt.OrderedCompound{}
		}
		property.Set("name", nbt.String(r.ReadString(64)))
		property.Set("value", nbt.String(r.ReadString(32767)))
		if r.ReadBool() {
			property.Set("signature", nbt.String(r.ReadString(1024)))
		}
		if r.Err() != nil {
			return false
		}
		properties = append(properties, property)
	}
	skin, ok := skinPatchValue(r)
	if !ok {
		return false
	}
	if !complete && hasName {
		tag.Set("name", nbt.String(name))
	}
	if hasID {
		tag.Set("id", nbt.UUIDToIntArray(id))
	}
	if complete {
		tag.Set("name", nbt.String(name))
	}
	if len(properties) > 0 {
		tag.Set("properties", nbt.List{Elem: nbt.TypeCompound, Items: properties})
	}
	if skin.Body != "" {
		tag.Set("texture", nbt.String(skin.Body))
	}
	if skin.Cape != "" {
		tag.Set("cape", nbt.String(skin.Cape))
	}
	if skin.Elytra != "" {
		tag.Set("elytra", nbt.String(skin.Elytra))
	}
	if skin.Model != "" {
		tag.Set("model", nbt.String(skin.Model))
	}
	return true
}

func ProfileFromTag(tag nbt.Compound) ([]byte, bool) {
	var id uuid.UUID
	hasID := false
	if words, ok := UUIDWords(tag["id"]); ok {
		id, hasID = nbt.UUIDFromIntArray(words)
	}
	name, hasName := nbt.Get[nbt.String](tag.Entries(), "name")
	if hasName && (utf16Len(string(name)) > 16 || HasDisallowedNameChar(string(name))) {
		return nil, false
	}

	type property struct {
		name, value string
		signature   string
		hasSig      bool
	}
	var properties []property
	switch props := tag["properties"].(type) {
	case nbt.List:
		if len(props.Items) > 16 {
			return nil, false
		}
		for _, item := range props.Items {
			compound, ok := nbt.CompoundView(item)
			if !ok {
				continue
			}
			propertyName, nameOK := nbt.Get[nbt.String](compound, "name")
			value, valueOK := nbt.Get[nbt.String](compound, "value")
			if !nameOK || !valueOK {
				continue
			}
			property := property{name: string(propertyName), value: string(value)}
			if utf16Len(property.name) > 64 || utf16Len(property.value) > 32767 {
				return nil, false
			}
			if signature, ok := nbt.Get[nbt.String](compound, "signature"); ok {
				if utf16Len(string(signature)) > 1024 {
					return nil, false
				}
				property.signature, property.hasSig = string(signature), true
			}
			properties = append(properties, property)
		}
	case nbt.CompoundTag:
		if len(props.Entries()) > 16 {
			return nil, false
		}
		for _, name := range slices.Sorted(maps.Keys(props.Entries())) {
			list, ok := props.Entries()[name].(nbt.List)
			if !ok {
				return nil, false
			}
			for _, item := range list.Items {
				value, ok := item.(nbt.String)
				if !ok {
					return nil, false
				}
				property := property{name: name, value: string(value)}
				if utf16Len(property.name) > 64 || utf16Len(property.value) > 32767 {
					return nil, false
				}
				properties = append(properties, property)
			}
		}
		if len(properties) > 16 {
			return nil, false
		}
	}

	var skin SkinPatch
	for _, texture := range []struct {
		key string
		dst *string
	}{
		{"texture", &skin.Body},
		{"cape", &skin.Cape},
		{"elytra", &skin.Elytra},
	} {
		value, ok := nbt.Get[nbt.String](tag, texture.key)
		if !ok {
			continue
		}
		if !ValidIdentifier(string(value)) {
			return nil, false
		}
		*texture.dst = string(value)
	}
	if value, ok := nbt.Get[nbt.String](tag, "model"); ok {
		switch string(value) {
		case "slim", "wide":
			skin.Model = string(value)
		default:
			return nil, false
		}
	}

	var b Buffer
	if hasID && hasName {
		b.PutBool(true)
		b.PutUUID(id)
		b.PutString(string(name))
	} else {
		b.PutBool(false)
		b.PutBool(hasName)
		if hasName {
			b.PutString(string(name))
		}
		b.PutBool(hasID)
		if hasID {
			b.PutUUID(id)
		}
	}
	b.PutVarInt(int32(len(properties)))
	for _, property := range properties {
		b.PutString(property.name)
		b.PutString(property.value)
		b.PutBool(property.hasSig)
		if property.hasSig {
			b.PutString(property.signature)
		}
	}
	for _, texture := range []string{skin.Body, skin.Cape, skin.Elytra} {
		b.PutBool(texture != "")
		if texture != "" {
			b.PutString(texture)
		}
	}
	b.PutBool(skin.Model != "")
	if skin.Model != "" {
		b.PutBool(skin.Model == "slim")
	}
	return b.Bytes(), true
}

func UUIDWords(tag nbt.Tag) ([]int32, bool) {
	return nbt.UUIDWords(tag)
}

func HasDisallowedNameChar(name string) bool {
	for _, c := range name {
		if c <= 32 || c >= 127 {
			return true
		}
	}
	return false
}

func (s ItemStack) ProfileTag() (*nbt.OrderedCompound, bool) {
	for _, raw := range s.Raw {
		if raw.Type == DataComponentProfile {
			return OrderedProfileToTag(raw.Data)
		}
	}
	return nil, false
}

func (s ItemStack) ProfileName() (string, bool) {
	tag, ok := s.ProfileTag()
	if !ok {
		return "", false
	}
	name, ok := nbt.Get[nbt.String](tag.Entries(), "name")
	return string(name), ok
}

func SkipProfile(r *Reader) bool {
	_, ok := profileValue(r)
	return ok
}
