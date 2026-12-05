package protocol

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/golem-mc/golem/nbt"
)

const rawNBTDepth = 512

func RawTextFits(tag nbt.Tag) bool {
	return textCharge(tag) <= textQuota && nbtDepth(tag, 1) <= rawNBTDepth
}

func nbtDepth(tag nbt.Tag, depth int) int {
	deepest := depth
	switch v := tag.(type) {
	case *nbt.OrderedCompound:
		return nbtDepth(v.Entries(), depth)
	case nbt.Compound:
		for _, item := range v {
			deepest = max(deepest, nbtDepth(item, depth+1))
		}
	case nbt.List:
		for _, item := range v.Items {
			deepest = max(deepest, nbtDepth(listElementOf(item), depth+1))
		}
	}
	return deepest
}

func RawTextOf(tag nbt.Tag) (Text, bool) {
	if !RawTextFits(tag) {
		return Text{}, false
	}
	if text, ok := StyledTextOf(tag); ok {
		return text, true
	}
	return Text{Raw: canonicalText(tag)}, true
}

func ComponentTextOf(tag nbt.Tag) (Text, bool) {
	if text, ok := StyledTextOf(tag); ok {
		return text, true
	}
	if !IsTextComponent(tag) {
		return Text{}, false
	}
	return RawTextOf(tag)
}

var DialogRefValid func(nbt.Tag) bool

func StyledTextOf(tag nbt.Tag) (Text, bool) {
	return StyledTextWithDialog(tag, DialogRefValid)
}

func StyledTextWithDialog(tag nbt.Tag, validDialog func(nbt.Tag) bool) (Text, bool) {
	modelled, styled, ok := stripStyle(tag, validDialog, false)
	if !ok {
		return Text{}, false
	}
	text, ok := TextOf(modelled)
	if !ok || !styled {
		return text, ok
	}
	if !RawTextFits(tag) {
		return Text{}, false
	}
	return Text{Raw: canonicalText(tag)}, true
}

func LenientTextOf(tag nbt.Tag) (Text, bool) {
	return LenientTextWithDialog(tag, DialogRefValid)
}

func LenientTextWithDialog(tag nbt.Tag, validDialog func(nbt.Tag) bool) (Text, bool) {
	cleaned, _, ok := stripStyle(tag, validDialog, true)
	if !ok {
		return Text{}, false
	}
	return StyledTextWithDialog(cleaned, validDialog)
}

func CleanStyle(tag nbt.Tag) nbt.Tag {
	cleaned, _, _ := stripStyle(tag, DialogRefValid, true)
	return cleaned
}

func stripStyle(tag nbt.Tag, validDialog func(nbt.Tag) bool, lenient bool) (nbt.Tag, bool, bool) {
	switch v := tag.(type) {
	case *nbt.OrderedCompound:
		return stripStyle(v.Entries(), validDialog, lenient)
	case nbt.List:
		var items []nbt.Tag
		for i, item := range v.Items {
			inner := listElementOf(item)
			out, s, ok := stripStyle(inner, validDialog, lenient)
			if !ok {
				return nil, false, false
			}
			if !s {
				if items != nil {
					items[i] = item
				}
				continue
			}
			if items == nil {
				items = make([]nbt.Tag, len(v.Items))
				copy(items, v.Items[:i])
			}
			items[i] = rewrapListElement(item, out)
		}
		if items == nil {
			return tag, false, true
		}
		return nbt.List{Elem: v.Elem, Items: items}, true, true
	case nbt.CompoundTag:
		compoundFields := v.Entries()
		var out nbt.Compound
		styled := false
		set := func(key string, value nbt.Tag, drop bool) {
			if out == nil {
				out = maps.Clone(compoundFields)
			}
			if drop {
				delete(out, key)
			} else {
				out[key] = value
			}
			styled = true
		}
		strip := func(key string, value nbt.Tag, drop bool) {
			if !lenient {
				set(key, value, drop)
			}
		}
		for key, value := range compoundFields {
			if lenient && !validStyleField(key, value, validDialog) {
				set(key, nil, true)
				continue
			}
			switch key {
			case "click_event":
				event, ok := nbt.CompoundView(value)
				if !ok {
					continue
				}
				switch event["action"] {
				case nbt.String("show_dialog"), nbt.String("custom"):
					if !validClickEvent(value, validDialog) {
						return nil, false, false
					}
					strip(key, nil, true)
				}
			case "bold", "italic", "underlined", "strikethrough", "obfuscated":
				if !validStyleField(key, value, validDialog) {
					return nil, false, false
				}
				if (key != "italic" && key != "underlined") || !FlagOn(value) {
					strip(key, nil, true)
				}
			case "keybind":
				if _, ok := value.(nbt.String); !ok {
					return nil, false, false
				}
				if _, has := compoundFields["text"]; has {
					continue
				}
				strip(key, nil, true)
				strip("text", nbt.String(""), false)
			case "font", "shadow_color":
				if !validStyleField(key, value, validDialog) {
					return nil, false, false
				}
				strip(key, nil, true)
			case "extra", "with", "separator":
				inner, s, ok := stripStyle(value, validDialog, lenient)
				if !ok {
					return nil, false, false
				}
				if s {
					set(key, inner, false)
				}
			case "hover_event":
				event, ok := nbt.CompoundView(value)
				if !ok {
					if lenient {
						set(key, nil, true)
					}
					continue
				}
				changed := false
				for _, field := range [...]string{"value", "name"} {
					nested, present := event[field]
					if !present {
						continue
					}
					inner, s, ok := stripStyle(nested, validDialog, lenient)
					if !ok {
						if !lenient {
							return nil, false, false
						}
						continue
					}
					if s {
						if !changed {
							event = maps.Clone(event)
							changed = true
						}
						event[field] = inner
					}
				}
				if lenient {
					if _, ok := StyledTextWithDialog(nbt.Compound{"text": nbt.String(""), "hover_event": event}, validDialog); !ok {
						set(key, nil, true)
						continue
					}
				}
				if changed {
					set(key, event, false)
				}
			}
		}
		if !styled {
			return tag, false, true
		}
		return out, true, true
	}
	return tag, false, true
}

func validStyleField(key string, value nbt.Tag, validDialog func(nbt.Tag) bool) bool {
	switch key {
	case "color":
		s, ok := value.(nbt.String)
		if !ok {
			return false
		}
		_, msg := ParseTextColor(string(s))
		return msg == ""
	case "bold", "italic", "underlined", "strikethrough", "obfuscated":
		var flag bool
		return booleanTag(value, &flag)
	case "font":
		s, ok := value.(nbt.String)
		return ok && ValidIdentifier(string(s))
	case "shadow_color":
		return validARGB(value)
	case "insertion":
		_, ok := value.(nbt.String)
		return ok
	case "click_event":
		return validClickEvent(value, validDialog)
	}
	return true
}

func rewrapListElement(orig, inner nbt.Tag) nbt.Tag {
	if wrapper, ok := nbt.CompoundView(orig); ok && len(wrapper) == 1 && wrapper[""] != nil {
		return nbt.Compound{"": inner}
	}
	return inner
}

func validARGB(value nbt.Tag) bool {
	switch v := value.(type) {
	case nbt.Int:
		return true
	case nbt.List:
		if len(v.Items) != 4 {
			return false
		}
		for _, item := range v.Items {
			if _, ok := listElementOf(item).(nbt.Float); !ok {
				return false
			}
		}
		return true
	}
	return false
}

func FlagOn(v nbt.Tag) bool {
	switch f := v.(type) {
	case nbt.Byte:
		return f != 0
	case nbt.Short:
		return f != 0
	case nbt.Int:
		return f != 0
	case nbt.Long:
		return f != 0
	case nbt.Float:
		return f != 0
	case nbt.Double:
		return f != 0
	}
	return false
}

var contentTypes = map[string]string{
	"text": "text", "translatable": "translate", "score": "score",
	"selector": "selector", "keybind": "keybind", "nbt": "nbt",
}

func ComponentContent(c nbt.Compound) string {
	if t, ok := c["type"]; ok {
		name, ok := t.(nbt.String)
		if !ok {
			return ""
		}
		kind, ok := contentTypes[strings.TrimPrefix(string(name), "minecraft:")]
		if !ok {
			return ""
		}
		return kind
	}
	for _, field := range []string{"text", "translate", "score", "selector", "keybind", "nbt"} {
		if _, ok := c[field]; ok {
			return field
		}
	}
	return ""
}

func PlainTextOf(tag nbt.Tag) string {
	switch v := tag.(type) {
	case *nbt.OrderedCompound:
		return PlainTextOf(v.Entries())
	case nbt.Byte:
		return strconv.FormatInt(int64(v), 10)
	case nbt.Short:
		return strconv.FormatInt(int64(v), 10)
	case nbt.Int:
		return strconv.FormatInt(int64(v), 10)
	case nbt.Long:
		return strconv.FormatInt(int64(v), 10)
	case nbt.Float:
		return javaFloat(float32(v))
	case nbt.Double:
		return javaDouble(float64(v))
	case nbt.String:
		return string(v)
	case nbt.List:
		var sb strings.Builder
		for _, item := range v.Items {
			sb.WriteString(PlainTextOf(item))
		}
		return sb.String()
	case nbt.CompoundTag:
		compoundFields := v.Entries()
		if inner, ok := compoundFields[""]; ok && len(compoundFields) == 1 {
			return PlainTextOf(inner)
		}
		var out string
		switch ComponentContent(compoundFields) {
		case "text":
			text, _ := nbt.Get[nbt.String](compoundFields, "text")
			out = string(text)
		case "translate":
			key, _ := nbt.Get[nbt.String](compoundFields, "translate")
			fallback, ok := nbt.Get[nbt.String](compoundFields, "fallback")
			if !ok {
				fallback = key
			}
			with, _ := nbt.Get[nbt.List](compoundFields, "with")
			args := make([]Text, len(with.Items))
			for i, item := range with.Items {
				item = listElementOf(item)
				arg, ok := textArgumentOf(item)
				if !ok {
					arg = Text{Raw: item}
				}
				args[i] = arg
			}
			w := textWriter{}
			w.template(translationTemplate(string(key), string(fallback)), args, style{})
			out = w.String()
		}
		if extra, ok := nbt.Get[nbt.List](compoundFields, "extra"); ok {
			out += PlainTextOf(extra)
		}
		return out
	}
	return ""
}

func canonicalText(tag nbt.Tag) nbt.Tag {
	switch v := tag.(type) {
	case *nbt.OrderedCompound:
		return canonicalText(v.Entries())
	case nbt.List:
		var items []nbt.Tag
		for i, item := range v.Items {
			inner := listElementOf(item)
			out := canonicalText(inner)
			if reflect.DeepEqual(out, inner) {
				continue
			}
			if items == nil {
				items = slices.Clone(v.Items)
			}
			items[i] = rewrapListElement(item, out)
		}
		if items == nil {
			return tag
		}
		return nbt.List{Elem: v.Elem, Items: items}
	case nbt.CompoundTag:
		fields := v.Entries()
		var out nbt.Compound
		set := func(key string, value nbt.Tag) {
			if out == nil {
				out = maps.Clone(fields)
			}
			if value == nil {
				delete(out, key)
			} else {
				out[key] = value
			}
		}
		for key, value := range fields {
			switch key {
			case "color":
				if s, ok := value.(nbt.String); ok {
					if color, msg := ParseTextColor(string(s)); msg == "" && color != string(s) {
						set(key, nbt.String(color))
					}
				}
			case "shadow_color":
				if list, ok := value.(nbt.List); ok && len(list.Items) == 4 {
					var c [4]float32
					floats := true
					for i, item := range list.Items {
						f, ok := listElementOf(item).(nbt.Float)
						floats = floats && ok
						c[i] = float32(f)
					}
					if floats {
						set(key, nbt.Int(ColorFromFloat(c[3], c[0], c[1], c[2])))
					}
				}
			case "sprite", "atlas":
				if s, ok := value.(nbt.String); ok {
					id := string(s)
					if !strings.Contains(id, ":") {
						id = "minecraft:" + id
					} else if strings.HasPrefix(id, ":") {
						id = "minecraft" + id
					}
					switch {
					case key == "atlas" && id == "minecraft:blocks":
						set(key, nil)
					case id != string(s):
						set(key, nbt.String(id))
					}
				}
			case "player":
				if s, ok := value.(nbt.String); ok {
					set(key, nbt.Compound{"name": s})
				}
			case "extra", "with", "separator", "fallback":
				if inner := canonicalText(value); !reflect.DeepEqual(inner, value) {
					set(key, inner)
				}
			}
		}
		if out == nil {
			return tag
		}
		return out
	}
	return tag
}
