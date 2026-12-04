package registry

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

// ProfileComponentMalformed validates bounded profile fields with the codec's error wording.
func ProfileComponentMalformed(tag nbt.Tag) string {
	if name, isString := tag.(nbt.String); isString {
		if err := playerNameMalformed(string(name)); err != "" {
			return profileEitherMalformed("Not a map: "+nbt.Stringify(tag), err)
		}
		return ""
	}
	fields, isMap := nbt.CompoundView(tag)
	if !isMap {
		return profileEitherMalformed("Not a map: "+nbt.Stringify(tag), "Not a string")
	}
	name, hasName := fields["name"]
	nameErr := ""
	if hasName {
		nameErr = profileNameMalformed(name)
	}
	propertiesErr := profilePropertiesMalformed(fields["properties"])
	fieldErr := JoinFieldErrors(propertiesErr, nameErr)
	id, hasID := fields["id"]
	idErr := ""
	if hasID {
		idErr = profileUUIDMalformed(id)
	}
	missingName := ""
	if !hasName {
		missingName = "No key name in MapLike[" + nbt.Stringify(tag) + "]"
	}
	skinErr := profileSkinMalformed(fields)
	if idErr != "" {
		inner := idErr
		if missingName != "" {
			inner += "; " + missingName
		}
		return profileEitherMalformed(skinPrefix(skinErr)+inner+"; "+idErr, "Not a string")
	}
	if fieldErr == "" {
		return skinErr
	}
	inner := skinPrefix(skinErr) + fieldErr + "; " + fieldErr
	if missingName != "" {
		inner += "; " + missingName
	}
	if !hasID {
		inner += "; No key id in MapLike[" + nbt.Stringify(tag) + "]"
	}
	return profileEitherMalformed(inner, "Not a string")
}

func skinPrefix(skinErr string) string {
	if skinErr == "" {
		return ""
	}
	return skinErr + "; "
}

func profileEitherMalformed(inner, nameErr string) string {
	return "Failed to parse either. First: " + inner + "; Second: " + nameErr
}

func profileNameMalformed(name nbt.Tag) string {
	s, isString := name.(nbt.String)
	if !isString {
		return "Not a string"
	}
	return playerNameMalformed(string(s))
}

func playerNameMalformed(name string) string {
	if err := tooLongStringMalformed(name, 16); err != "" {
		return err
	}
	if protocol.HasDisallowedNameChar(name) {
		return "Player name contained disallowed characters: '" + name + "'"
	}
	return ""
}

func profileUUIDMalformed(id nbt.Tag) string {
	words, ok := protocol.UUIDWords(id)
	if !ok {
		return "Not a list"
	}
	if len(words) != 4 {
		return "Input is not a list of 4 ints"
	}
	return ""
}

func profileSkinMalformed(fields nbt.Compound) string {
	modelErr := ""
	if model, present := fields["model"]; present {
		modelErr = profileModelMalformed(model)
	}
	return JoinFieldErrors(
		modelErr,
		profileSkinLocationMalformed(fields["elytra"]),
		profileSkinLocationMalformed(fields["cape"]),
		profileSkinLocationMalformed(fields["texture"]),
	)
}

func profileSkinLocationMalformed(tag nbt.Tag) string {
	if tag == nil {
		return ""
	}
	return resourceLocationMalformed(tag)
}

func profileModelMalformed(tag nbt.Tag) string {
	s, isString := tag.(nbt.String)
	if !isString {
		return "Not a string"
	}
	switch string(s) {
	case "slim", "wide":
		return ""
	}
	return "Unknown element name:" + string(s)
}

func profilePropertiesMalformed(value nbt.Tag) string {
	if value == nil {
		return ""
	}
	switch v := value.(type) {
	case nbt.CompoundTag:
		if err := profilePropertyMapMalformed(v.Entries()); err != "" {
			return profileEitherMalformed(err, "Not a list: "+nbt.Stringify(value))
		}
		return ""
	case nbt.List:
		if len(v.Items) > 16 {
			return "List is too long: " + strconv.Itoa(len(v.Items)) + ", expected range [0-16]"
		}
		for _, item := range v.Items {
			entry := nbt.ListElement(item)
			property, isMap := nbt.CompoundView(entry)
			if !isMap {
				return "Not a map: " + nbt.Stringify(entry)
			}
			if err := profilePropertyField(property, "name", 64); err != "" {
				return err
			}
			if err := profilePropertyField(property, "value", 32767); err != "" {
				return err
			}
			if err := profilePropertyField(property, "signature", 1024); err != "" {
				return err
			}
		}
		return ""
	default:
		text := nbt.Stringify(value)
		return profileEitherMalformed("Not a map: "+text, "Not a list: "+text)
	}
}

func profilePropertyMapMalformed(fields nbt.Compound) string {
	if len(fields) > 16 {
		return "Cannot have more than 16 properties, but was " + strconv.Itoa(len(fields))
	}
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		list, isList := fields[name].(nbt.List)
		if !isList {
			return "Not a list: " + nbt.Stringify(fields[name])
		}
		for _, item := range list.Items {
			if _, isString := nbt.ListElement(item).(nbt.String); !isString {
				return "Not a string"
			}
		}
	}
	return ""
}

func profilePropertyField(property nbt.Compound, key string, limit int) string {
	value, present := property[key]
	if !present {
		if key == "signature" {
			return ""
		}
		return "No key " + key + " in MapLike[" + nbt.Stringify(property) + "]"
	}
	s, isString := value.(nbt.String)
	if !isString {
		return "Not a string"
	}
	return tooLongStringMalformed(string(s), limit)
}

func tooLongStringMalformed(s string, limit int) string {
	n := len(utf16.Encode([]rune(s)))
	if n <= limit {
		return ""
	}
	return "String \"" + s + "\" is too long: " + strconv.Itoa(n) +
		", expected range [0-" + strconv.Itoa(limit) + "]"
}

// JoinFieldErrors preserves field order while omitting absent errors.
func JoinFieldErrors(errs ...string) string {
	var parts []string
	for _, err := range errs {
		if err != "" {
			parts = append(parts, err)
		}
	}
	return strings.Join(parts, "; ")
}
