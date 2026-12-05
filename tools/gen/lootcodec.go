package main

import (
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/golem-mc/golem/tools/internal/vanilla"
)

type lootCodec struct{ dp *vanilla.DataPack }

func singleRegistryName(o obj, key string) string {
	v := o.field(key)
	if list, ok := v.([]any); ok && len(list) == 1 {
		v = list[0]
	}
	name := asStr(v, "a single "+key+" holder")
	if strings.HasPrefix(name, "#") {
		fail("%s: a %s tag needs a holder-set model", name, key)
	}
	return qualified(name)
}

func (r lootCodec) reference(kind, name string, stack []string, read func(any, []string) any) any {
	if strings.HasPrefix(name, "#") {
		fail("%s: a single %s holder cannot be a tag", name, kind)
	}
	namespace, local, _ := strings.Cut(qualified(name), ":")
	file := path.Join(namespace, kind, local+".json")
	if !fs.ValidPath(namespace) || !fs.ValidPath(local) || slices.Contains(stack, file) {
		fail("%s: cyclic or invalid %s reference via %v", name, kind, stack)
	}
	if r.dp == nil {
		fail("%s: no data pack for %s reference", name, kind)
	}
	return read(decodeValue(mustRead(r.dp, file), file), append(slices.Clone(stack), file))
}

func (r lootCodec) holders(kind string, v any, stack []string) []any {
	if name, ok := v.(string); ok && strings.HasPrefix(name, "#") {
		return r.reference("tags/"+kind, name[1:], stack, func(raw any, stack []string) any {
			tag := asObj(raw, "a "+kind+" tag")
			var out []any
			seen := map[string]bool{}
			for _, value := range tag.list("values") {
				name := asStr(value, "a "+kind+" tag member")
				for _, member := range r.holders(kind, name, stack) {
					id := qualified(asStr(member, "a "+kind+" tag member"))
					if !seen[id] {
						seen[id] = true
						out = append(out, id)
					}
				}
			}
			return out
		}).([]any)
	}
	if list, ok := v.([]any); ok {
		return list
	}
	return []any{v}
}

func (r lootCodec) predicate(v any, stack []string) obj {
	if name, ok := v.(string); ok {
		return r.reference("predicate", name, stack, func(raw any, stack []string) any {
			return r.predicate(raw, stack)
		}).(obj)
	}
	c := maps.Clone(asObj(v, "a loot condition"))
	if c.has("type") {
		if c.has("condition") {
			fail("a loot condition has both type and condition: %v", c)
		}
		c["condition"] = c.str("type")
		delete(c, "type")
	}
	switch qualified(c.str("condition")) {
	case "minecraft:all_of", "minecraft:any_of":
		var terms []any
		for _, term := range r.holders("predicate", c.field("terms"), stack) {
			terms = append(terms, map[string]any(r.predicate(term, stack)))
		}
		c["terms"] = terms
	case "minecraft:inverted":
		c["term"] = map[string]any(r.predicate(c.field("term"), stack))
	}
	c["condition"] = qualified(c.str("condition"))
	return c
}

func (r lootCodec) optionalPredicate(o obj, key string) obj {
	if !o.has(key) {
		return nil
	}
	return r.predicate(o[key], nil)
}

func (r lootCodec) context(v any) []any {
	if list, ok := v.([]any); ok {
		out := make([]any, len(list))
		for i, term := range list {
			out[i] = map[string]any(r.predicate(term, nil))
		}
		return out
	}
	c := r.predicate(v, nil)
	if c["condition"] == "minecraft:all_of" && keysAre(c, "condition", "terms") {
		return c.list("terms")
	}
	return []any{map[string]any(c)}
}

func (r lootCodec) advancementConditions(o obj) obj {
	o = maps.Clone(o)
	for _, key := range []string{"source", "player", "entity", "child", "parent", "partner", "projectile", "lightning", "bystander", "cause", "location"} {
		if o.has(key) {
			o[key] = r.context(o[key])
		}
	}
	if o.has("victims") {
		victims := slices.Clone(o.list("victims"))
		for i, victim := range victims {
			victims[i] = r.context(victim)
		}
		o["victims"] = victims
	}
	return o
}

func (r lootCodec) conditions(o obj) []any {
	if o.has("condition") {
		if o.has("conditions") {
			fail("both condition and conditions: %v", o)
		}
		return []any{map[string]any(r.predicate(o["condition"], nil))}
	}
	var out []any
	for _, v := range o.listOr("conditions") {
		out = append(out, map[string]any(r.predicate(v, nil)))
	}
	return out
}

func (r lootCodec) modifier(v any, stack []string) []any {
	if name, ok := v.(string); ok {
		return r.reference("item_modifier", name, stack, func(raw any, stack []string) any {
			return r.modifier(raw, stack)
		}).([]any)
	}
	if list, ok := v.([]any); ok {
		var out []any
		for _, term := range list {
			out = append(out, r.modifier(term, stack)...)
		}
		return out
	}
	f := maps.Clone(asObj(v, "an item modifier"))
	if f.has("type") {
		if f.has("function") {
			fail("an item modifier has both type and function: %v", f)
		}
		f["function"] = f.str("type")
		delete(f, "type")
	}
	f["function"] = qualified(f.str("function"))
	if f["function"] == "minecraft:sequence" {
		if !keysAre(f, "function", "functions") {
			fail("a conditional or unknown item modifier sequence: %v", f)
		}
		var out []any
		for _, term := range r.holders("item_modifier", f.field("functions"), stack) {
			out = append(out, r.modifier(term, stack)...)
		}
		return out
	}
	if f["function"] == "minecraft:filtered" {
		for _, key := range []string{"on_pass", "on_fail"} {
			if f.has(key) {
				branch := r.modifier(f[key], stack)
				if len(branch) != 1 {
					fail("a filtered %s needs a single item modifier: %v", key, f)
				}
				f[key] = branch[0]
			}
		}
	}
	conditions := r.conditions(f)
	delete(f, "condition")
	if len(conditions) > 0 {
		f["conditions"] = conditions
	}
	return []any{map[string]any(f)}
}

func (r lootCodec) functions(o obj) []any {
	return r.modifiers(o, "modifier")
}

func (r lootCodec) modifiers(o obj, key string) []any {
	if !o.has(key) {
		return nil
	}
	return r.modifier(o[key], nil)
}
