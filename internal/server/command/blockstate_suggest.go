package command

import (
	"slices"
	"strconv"
	"strings"

	"github.com/golem-mc/golem/registry"
)

func blockPropertyCompletions(partial string, tags bool) (int, []string) {
	start, matches, _ := blockPropertyAnswer(partial, tags)
	return start, matches
}

func blockPropertyIntegers(partial string, tags bool) []string {
	_, _, ints := blockPropertyAnswer(partial, tags)
	return ints
}

func blockPropertyAnswer(partial string, tags bool) (int, []string, []string) {
	open := strings.IndexByte(partial, '[')
	id := partial[:open]
	var blocks []string
	if rest, isTag := strings.CutPrefix(id, "#"); isTag {
		if tags {
			blocks, _ = registry.BlockTagMembers(withMinecraftNamespace(rest))
		}
	} else if name := withMinecraftNamespace(id); slices.Contains(registry.BlockNames, name) {
		blocks = []string{name}
	}
	if len(blocks) == 0 {
		return 0, nil, nil
	}
	exact := !strings.HasPrefix(id, "#")

	set := map[string]bool{}
	entries := strings.Split(partial[open+1:], ",")
	start := open + 1
	for _, done := range entries[:len(entries)-1] {
		key, value, ok := strings.Cut(done, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !ok || set[key] || (exact && !blockHasPropertyValue(blocks[0], key, value)) {
			return 0, nil, nil
		}
		set[key] = true
		start += len(done) + 1
	}
	last := entries[len(entries)-1]
	lead := len(last) - len(strings.TrimLeft(last, " "))
	start += lead
	last = last[lead:]
	if strings.HasSuffix(last, "]") && strings.Count(last, "]") == 1 {
		start, matches := closedListCompletions(partial, blocks, set, strings.TrimSpace(last[:len(last)-1]), exact)
		return start, matches, nil
	}
	if strings.Contains(last, "]") {
		return 0, nil, nil
	}
	key, value, hasValue := strings.Cut(last, "=")
	if !hasValue {
		bare := strings.TrimRight(key, " ")
		if exact && !set[bare] && slices.Contains(registry.BlockPropertyNames(blocks[0]), bare) {
			return len(partial), []string{"="}, nil
		}
		if bare != key {
			return 0, nil, nil
		}
		return start, propertyNameCompletions(blocks, set, key, len(entries) == 1), nil
	}
	key = strings.TrimRight(key, " ")
	valueStart := start + len(last) - len(value)
	lead = len(value) - len(strings.TrimLeft(value, " "))
	valueStart += lead
	value = value[lead:]
	whole := strings.TrimRight(value, " ")
	if set[key] || strings.Contains(value, "=") {
		return 0, nil, nil
	}
	if exact {
		if _, ok := registry.BlockPropertyOrder(blocks[0], key); !ok {
			return 0, nil, nil
		}
		if blockHasPropertyValue(blocks[0], key, whole) {
			set[key] = true
			var next []string
			if len(set) < len(registry.BlockPropertyNames(blocks[0])) {
				next = append(next, ",")
			}
			return len(partial), append([]string{"]"}, next...), nil
		}
	}
	if whole != value {
		if exact || whole == "" {
			return 0, nil, nil
		}
		set[key] = true
		next := []string{"]"}
		if tagHasUnsetProperty(blocks, set) {
			next = append(next, ",")
		}
		return len(partial), next, nil
	}
	values := propertyValues(blocks, key)
	ints := integerValues(values)
	if exact {
		return valueStart, values, ints
	}
	set[key] = true
	if tagHasUnsetProperty(blocks, set) {
		values = append(values, ",")
	}
	values = append(values, "]")
	return valueStart, slices.DeleteFunc(values, func(s string) bool { return s == value }), ints
}

func closedListCompletions(partial string, blocks []string, set map[string]bool, last string, exact bool) (int, []string) {
	if last != "" {
		key, value, ok := strings.Cut(last, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !ok || set[key] || (exact && !blockHasPropertyValue(blocks[0], key, value)) {
			return 0, nil
		}
	}
	for _, block := range blocks {
		if _, ok := registry.BlockEntityTypes[block]; ok {
			return len(partial), []string{"{"}
		}
	}
	return 0, nil
}

func withMinecraftNamespace(name string) string {
	if strings.Contains(name, ":") {
		return name
	}
	return "minecraft:" + name
}

func blockHasPropertyValue(block, key, value string) bool {
	values, ok := registry.BlockPropertyValues(block, key)
	return ok && values[value]
}

func propertyNameCompletions(blocks []string, set map[string]bool, prefix string, first bool) []string {
	var out []string
	if prefix == "" && first {
		out = append(out, "]")
	}
	prefix = strings.ToLower(prefix)
	for _, block := range blocks {
		for _, name := range registry.BlockPropertyNames(block) {
			if set[name] || !strings.HasPrefix(name, prefix) {
				continue
			}
			out = append(out, name+"=")
		}
	}
	return slices.Compact(slices.Sorted(slices.Values(out)))
}

func propertyValues(blocks []string, key string) []string {
	var out []string
	for _, block := range blocks {
		order, _ := registry.BlockPropertyOrder(block, key)
		for _, v := range order {
			if !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	return out
}

func tagHasUnsetProperty(blocks []string, set map[string]bool) bool {
	for _, block := range blocks {
		for _, name := range registry.BlockPropertyNames(block) {
			if !set[name] {
				return true
			}
		}
	}
	return false
}

func integerValues(values []string) []string {
	var ints []string
	for _, v := range values {
		if _, err := strconv.Atoi(v); err == nil {
			ints = append(ints, v)
		}
	}
	return ints
}
