package datapack

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type lootFailure struct {
	msg         string
	fatal       error
	partial     bool
	overflow    bool
	unsupported bool
}

var ErrUnsupported = errors.New("unsupported")

func fail(format string, args ...any) { panic(lootFailure{msg: fmt.Sprintf(format, args...)}) }

func unsupported(format string, args ...any) {
	panic(lootFailure{msg: fmt.Sprintf(format, args...), unsupported: true})
}

func recoverLoot(err *error) {
	switch r := recover().(type) {
	case nil:
	case lootFailure:
		if r.fatal != nil {
			*err = r.fatal
			return
		}
		if r.overflow {
			*err = ErrWeightOverflow
			return
		}
		*err = errors.New(r.msg)
		if r.unsupported {
			*err = fmt.Errorf("%w: %s", ErrUnsupported, r.msg)
		}
	default:
		panic(r)
	}
}

func partialLoot() {
	r := recover()
	if failure, ok := r.(lootFailure); ok {
		failure.partial = true
		panic(failure)
	}
	if r != nil {
		panic(r)
	}
}

func parseJSON(data []byte) any {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		fail("%s", err)
	}
	if _, err := dec.Token(); err == nil {
		fail("trailing data after the JSON value")
	}
	return v
}

func DecodeLootTable(layers *registry.PackLayers, data []byte) (table registry.LootTable, err error) {
	defer recoverLoot(&err)
	decoder := NewResourceDecoder(layers)
	return (lootDecoder{ResourceDecoder: decoder, legacyFunctions: true}).lootTable(object(parseJSON(data), "loot table")), nil
}

func DecodeLootTableValue(v any) (table registry.LootTable, err error) {
	defer recoverLoot(&err)
	return (lootDecoder{ResourceDecoder: liveResourceDecoder(), inlineLootTable: true}).lootTable(object(v, "loot table")), nil
}

func init() {
	registry.DecodeBuiltinPredicate = func(data []byte) (registry.LootCondition, error) { return DecodePredicate(nil, data) }
}

func DecodePredicate(layers *registry.PackLayers, data []byte) (registry.LootCondition, error) {
	return (lootDecoder{ResourceDecoder: NewResourceDecoder(layers)}).decodePredicate(data)
}

func (d lootDecoder) decodePredicate(data []byte) (cond registry.LootCondition, err error) {
	defer recoverLoot(&err)
	v := parseJSON(data)
	if list, ok := v.([]any); ok {
		terms := make([]registry.LootCondition, len(list))
		for i, t := range list {
			terms[i] = d.condition(object(t, "predicate"))
		}
		return registry.LootAllOf{Terms: terms}, nil
	}
	return d.condition(object(v, "predicate")), nil
}

func DecodeItemModifier(layers *registry.PackLayers, data []byte) (fn registry.LootFunction, err error) {
	defer recoverLoot(&err)
	decoder := NewResourceDecoder(layers)
	return (lootDecoder{ResourceDecoder: decoder, legacyFunctions: true}).itemModifier(parseJSON(data)), nil
}

func DecodeItemModifierValue(v any) (fn registry.LootFunction, err error) {
	defer recoverLoot(&err)
	return (lootDecoder{ResourceDecoder: liveResourceDecoder()}).itemModifier(v), nil
}

type lootDecoder struct {
	ResourceDecoder
	legacyFunctions bool
	inlineLootTable bool
	nbtInput        bool
}

func (d lootDecoder) itemModifier(v any) registry.LootFunction {
	if o, ok := v.(obj); ok {
		return d.function(o)
	}
	return registry.LootFunctionSequence{Functions: d.modifierHolders(v)}
}

type obj = map[string]any

func object(v any, what string) obj {
	o, ok := v.(map[string]any)
	if !ok {
		fail("Not a map: %s", snbt(v))
	}
	return o
}

func list(v any, what string) []any {
	if v == nil {
		return nil
	}
	l, ok := v.([]any)
	if !ok {
		fail("%s is not a list", what)
	}
	return l
}

func holderList(v any) []any {
	if v == nil {
		return nil
	}
	if l, ok := v.([]any); ok {
		return l
	}
	return []any{v}
}

func str(v any, what string) string {
	s, ok := v.(string)
	if !ok {
		fail("%s is not a string", what)
	}
	return s
}

func requireStr(o obj, key string) string {
	return str(required(o, key), key)
}

func num(v any) (float64, bool) {
	if b, isBool := v.(bool); isBool {
		if b {
			return 1, true
		}
		return 0, true
	}
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := n.Float64()
	return f, err == nil
}

func requireNum(o obj, key string) float64 {
	f, ok := num(o[key])
	if !ok {
		fail("%q is not a number", key)
	}
	return f
}

func optNum(o obj, key string, def float64) float64 {
	if _, ok := o[key]; !ok {
		return def
	}
	return requireNum(o, key)
}

func requireFlag(o obj, key string) bool {
	required(o, key)
	return flag(o, key, false)
}

func flag(o obj, key string, def bool) bool {
	v, ok := o[key]
	if !ok {
		return def
	}
	if n, isNum := num(v); isNum && (n == 0 || n == 1) {
		return n == 1
	}
	b, isBool := v.(bool)
	if !isBool {
		fail("%q is not a boolean", key)
	}
	return b
}

func unknownKeys(o obj, what string, known ...string) {
	for k := range o {
		if !slices.Contains(known, k) {
			unsupported("%s field %q is not supported by this server", what, k)
		}
	}
}

//go:fix inline

//go:fix inline

func (d lootDecoder) lootTable(o obj) registry.LootTable {
	var t registry.LootTable
	if sequence, ok := o["random_sequence"]; ok {
		t.RandomSequence = qualifiedID(str(sequence, "random_sequence"), "random_sequence")
	}
	for _, p := range list(o["pools"], "pools") {
		t.Pools = append(t.Pools, d.lootPool(object(p, "pool")))
	}
	t.Functions = d.modifiers(o)
	return t
}

func (d lootDecoder) lootPool(o obj) registry.LootPool {
	p := registry.LootPool{Rolls: d.intAt(o, "rolls")}
	if _, ok := o["bonus_rolls"]; ok {
		p.BonusRolls = d.floatProvider(o["bonus_rolls"])
	} else {
		p.BonusRolls = registry.LootConstant{}
	}
	for _, e := range list(o["entries"], "entries") {
		p.Entries = append(p.Entries, d.entry(object(e, "entry")))
	}
	p.Conditions = d.conditions(o)
	p.Functions = d.modifiers(o)
	return p
}

func required(o obj, key string) any {
	v, ok := o[key]
	if !ok {
		fail("No key %s in MapLike[%s]", key, snbt(o))
	}
	return v
}

func (d lootDecoder) intAt(o obj, key string) registry.LootNumber {
	return d.intProvider(required(o, key))
}
func (d lootDecoder) floatAt(o obj, key string) registry.LootNumber {
	return d.floatProvider(required(o, key))
}

func (d lootDecoder) intProvider(v any) registry.LootNumber { return providerOf(v, d.nestedIntTag) }

func (d lootDecoder) floatProvider(v any) registry.LootNumber { return providerOf(v, d.nestedFloatTag) }

func providerOf(v any, decode func(nbt.Tag) (registry.LootNumber, string)) registry.LootNumber {
	tag, err := protocol.JSONValueTag(v)
	if err != nil {
		fail("%s", err)
	}
	n, msg := decode(tag)
	if msg != "" {
		fail("%s", msg)
	}
	return n
}

func valueOr(o obj, key string, def any) any {
	if v, ok := o[key]; ok {
		return v
	}
	return def
}

func (d lootDecoder) entry(o obj) registry.LootEntry {
	kind := registry.Qualify(str(o["type"], "entry type"))
	weight := int32(optNum(o, "weight", 1))
	quality := int32(optNum(o, "quality", 0))
	conds := d.conditions(o)
	switch kind {
	case "minecraft:item":
		item := registry.Qualify(requireStr(o, "name"))
		id, ok := registry.ItemByName(item)
		if !ok {
			fail("Unknown registry key in ResourceKey[minecraft:root / minecraft:item]: %s", item)
		}
		if id == registry.ItemAir {
			fail("Item must not be minecraft:air")
		}
		return registry.LootItemEntry{Item: id, Weight: weight, Quality: quality, Conditions: conds, Functions: d.modifiers(o)}
	case "minecraft:alternatives", "minecraft:group", "minecraft:sequence":
		var children []registry.LootEntry
		for _, c := range list(o["children"], "children") {
			children = append(children, d.entry(object(c, "entry")))
		}
		switch kind {
		case "minecraft:alternatives":
			return registry.LootAlternatives{Children: children, Conditions: conds, Functions: d.modifiers(o)}
		case "minecraft:group":
			return registry.LootGroup{Children: children, Conditions: conds, Functions: d.modifiers(o)}
		}
		return registry.LootSequence{Children: children, Conditions: conds, Functions: d.modifiers(o)}
	case "minecraft:empty":
		return registry.LootEmpty{Weight: weight, Quality: quality, Conditions: conds}
	case "minecraft:loot_table":
		ref, ok := o["value"].(string)
		if !ok {
			inline := d.lootTable(object(o["value"], "value"))
			return registry.LootReference{Inline: &inline, Weight: weight, Quality: quality, Conditions: conds, Functions: d.modifiers(o)}
		}
		return registry.LootReference{Table: registry.Qualify(ref), Weight: weight, Quality: quality, Conditions: conds, Functions: d.modifiers(o)}
	case "minecraft:tag":
		if items, ok := o["items"]; ok {
			return registry.LootTag{Items: lootItems(holderSet(items, "item", d.tags.ItemTagMembers)), Expand: flag(o, "expand", false), Weight: weight, Quality: quality, Conditions: conds, Functions: d.modifiers(o)}
		}
		items, _ := d.tags.ItemTagMembers(registry.Qualify(strings.TrimPrefix(requireStr(o, "name"), "#")))
		items = slices.Clone(items)
		slices.Sort(items)
		return registry.LootTag{Items: lootItems(items), Expand: requireFlag(o, "expand"), Weight: weight, Quality: quality, Conditions: conds, Functions: d.modifiers(o)}
	case "minecraft:slots":
		return registry.LootSlots{Source: d.slotSource(required(o, "slot_source")), Weight: weight, Quality: quality, Conditions: conds, Functions: d.modifiers(o)}
	case "minecraft:dynamic":
		return registry.LootDynamic{Name: registry.Qualify(requireStr(o, "name")), Weight: weight, Quality: quality, Conditions: conds}
	}
	unsupported("loot entry %s is not supported by this server", kind)
	return nil
}

func tagMembers(kind, tag string, members func(string) ([]string, bool)) []string {
	names, ok := members(registry.Qualify(tag))
	if !ok {
		fail("unknown %s tag %s", kind, tag)
	}
	names = slices.Clone(names)
	slices.Sort(names)
	return names
}

func holderSet(v any, kind string, members func(string) ([]string, bool)) []string {
	switch k := v.(type) {
	case []any:
		out := make([]string, len(k))
		for i, e := range k {
			out[i] = registry.Qualify(str(e, kind))
		}
		return out
	case string:
		if tag, ok := strings.CutPrefix(k, "#"); ok {
			return tagMembers(kind, tag, members)
		}
		return []string{registry.Qualify(k)}
	}
	fail("%s is not a name, a list or a tag", kind)
	return nil
}

func (d lootDecoder) conditions(o obj) []registry.LootCondition {
	if v, ok := o["condition"]; ok {
		return []registry.LootCondition{d.conditionHolder(v)}
	}
	return nil
}

func (d lootDecoder) conditionHolder(v any) registry.LootCondition {
	if name, ok := v.(string); ok {
		return registry.LootReferenceCondition{Name: holderName(name)}
	}
	return d.condition(object(v, "condition"))
}

func stateProperties(v any) []registry.LootStateProperty {
	props := []registry.LootStateProperty{}
	if v == nil {
		return props
	}
	o := object(v, "properties")
	for _, k := range sortedKeys(o) {
		s, ok := o[k].(string)
		if !ok {
			fail("block property %q is not an exact string value", k)
		}
		props = append(props, registry.LootStateProperty{Key: k, Value: s})
	}
	return props
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func condition(c obj) registry.LootCondition {
	return (lootDecoder{ResourceDecoder: liveResourceDecoder()}).condition(c)
}

func (d lootDecoder) condition(c obj) registry.LootCondition {
	kind := registry.Qualify(requireStr(c, "type"))
	switch kind {
	case "minecraft:survives_explosion":
		return registry.LootSurvivesExplosion{}
	case "minecraft:killed_by_player":
		return registry.LootKilledByPlayer{}
	case "minecraft:match_tool":
		return registry.LootMatchTool{Predicate: d.itemPredicate(object(valueOr(c, "predicate", obj{}), "predicate"))}
	case "minecraft:random_chance":
		return registry.LootRandomChance{Chance: d.floatAt(c, "chance")}
	case "minecraft:random_chance_with_enchanted_bonus":
		out := registry.LootEnchantedChance{
			Enchantment: registry.Qualify(requireStr(c, "enchantment")), Unenchanted: requireNum(c, "unenchanted_chance"),
		}
		if enchanted, ok := c["enchanted_chance"].(obj); ok && registry.Qualify(optStr(enchanted, "type")) == "minecraft:linear" {
			out.Base, out.PerLevel = requireNum(enchanted, "base"), requireNum(enchanted, "per_level_above_first")
			return out
		}
		out.Chance = levelValueOf(c["enchanted_chance"])
		return out
	case "minecraft:table_bonus":
		var chances []float64
		for _, v := range list(c["chances"], "chances") {
			f, ok := num(v)
			if !ok {
				fail("a table_bonus chance is not a number")
			}
			chances = append(chances, f)
		}
		if len(chances) == 0 {
			fail("table_bonus without chances")
		}
		return registry.LootTableBonus{Enchantment: registry.Qualify(requireStr(c, "enchantment")), Chances: chances}
	case "minecraft:block_state_property":
		return registry.LootBlockState{Block: registry.Qualify(requireStr(c, "block")), Properties: stateProperties(c["properties"])}
	case "minecraft:match_block":
		out := registry.LootMatchBlock{Properties: stateProperties(c["state"])}
		if raw := c["blocks"]; raw != nil {
			out.Blocks = holderSet(raw, "block", d.tags.BlockTagMembers)
			if out.Blocks == nil {
				out.Blocks = []string{}
			}
		}
		return out
	case "minecraft:location_check":
		predicate := object(valueOr(c, "predicate", obj{}), "predicate")
		out := d.locationPredicate(predicate)
		out.OffsetX, out.OffsetY, out.OffsetZ = int32(optNum(c, "offsetX", 0)), int32(optNum(c, "offsetY", 0)), int32(optNum(c, "offsetZ", 0))
		return out
	case "minecraft:entity_properties":
		entity, _ := c["entity"].(string)
		if entity == "" {
			entity = "this"
		}
		return registry.LootEntityProperties{Entity: entity, Predicate: d.entityPredicate(object(valueOr(c, "predicate", obj{}), "predicate"))}
	case "minecraft:damage_source_properties":
		return d.damageSource(object(valueOr(c, "predicate", obj{}), "predicate"))
	case "minecraft:inverted":
		return registry.LootInverted{Term: d.conditionHolder(required(c, "term"))}
	case "minecraft:any_of", "minecraft:all_of":
		terms := []registry.LootCondition{}
		for _, t := range holderList(c["terms"]) {
			terms = append(terms, d.conditionHolder(t))
		}
		if kind == "minecraft:any_of" {
			return registry.LootAnyOf{Terms: terms}
		}
		return registry.LootAllOf{Terms: terms}
	case "minecraft:reference":
		return registry.LootReferenceCondition{Name: registry.Qualify(requireStr(c, "name"))}
	case "minecraft:time_check":
		clock := registry.Qualify(requireStr(c, "clock"))
		if clocks, _ := registry.Get("minecraft:world_clock"); clocks.ID(clock) < 0 {
			fail("Failed to get element %s from registry minecraft:world_clock", clock)
		}
		out := registry.LootTimeCheck{Clock: clock, Value: contextRange(required(c, "value"), d.intProvider)}
		if _, ok := c["period"]; ok {
			out.Period = int64(requireNum(c, "period"))
		}
		return out
	case "minecraft:weather_check":
		var out registry.LootWeatherCheck
		if _, ok := c["raining"]; ok {
			out.Raining = new(flag(c, "raining", false))
		}
		if _, ok := c["thundering"]; ok {
			out.Thundering = new(flag(c, "thundering", false))
		}
		return out
	case "minecraft:entity_scores":
		entity := requireStr(c, "entity")
		if !slices.Contains(lootEntityTargets, entity) {
			fail("Unknown entity target: %s", entity)
		}
		scores := object(required(c, "scores"), "scores")
		out := registry.LootEntityScores{Entity: entity}
		for _, k := range sortedKeys(scores) {
			out.Scores = append(out.Scores, registry.LootScoreRange{Objective: k, Range: contextRange(scores[k], d.intProvider)})
		}
		return out
	case "minecraft:enchantment_active_check":
		return registry.LootEnchantmentActive{Active: requireFlag(c, "active")}
	case "minecraft:environment_attribute_check":
		name := registry.Qualify(requireStr(c, "attribute"))
		attr, ok := registry.EnvAttributeByName(name)
		if !ok {
			fail("Unknown registry key in ResourceKey[minecraft:root / minecraft:environment_attribute]: %s", name)
		}
		out := registry.LootEnvironmentCheck{Attribute: name}
		switch {
		case attr.RGB || attr.ARGB:
			out.Color = new(envColorValue(required(c, "value"), attr.ARGB))
		case attr.Discrete:
			out.Value = envDiscreteValue(required(c, "value"), attr.Min < 0)
		case attr.Float:
			out.Value = float32(requireNum(c, "value"))
		default:
			unsupported("environment attribute %s is not supported by this server", name)
		}
		return out
	case "minecraft:int_value_check", "minecraft:float_value_check":
		provider := d.intProvider
		if kind == "minecraft:float_value_check" {
			provider = d.floatProvider
		}
		return registry.LootValueCheck{
			Value: provider(required(c, "value")), Range: contextRange(required(c, "test"), provider),
			Float: kind == "minecraft:float_value_check",
		}
	}
	if !slices.Contains(lootConditionTypes, strings.TrimPrefix(kind, "minecraft:")) {
		fail("Unknown registry key in ResourceKey[minecraft:root / minecraft:loot_condition_type]: %s", kind)
	}
	unsupported("condition %s is not supported by this server", kind)
	return nil
}

func envDiscreteValue(v any, triState bool) float32 {
	if n, ok := num(v); ok && (n == 0 || n == 1) {
		return float32(n)
	}
	if triState {
		switch v {
		case "true":
			return 1
		case "false":
			return 0
		case "default":
			return -1
		}
	}
	fail("Not a boolean: %v", v)
	return 0
}

func envColorValue(v any, argb bool) registry.EnvColor {
	channels := 3
	if argb {
		channels = 4
	}
	switch x := v.(type) {
	case string:
		hex, ok := strings.CutPrefix(x, "#")
		if !ok {
			fail("Hex color must begin with #")
		}
		if len(hex) != 2*channels {
			fail("Hex color is wrong size, expected %d digits but got %d", 2*channels, len(hex))
		}
		n, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			fail("Invalid color format: %s", x)
		}
		if !argb {
			n |= 0xff000000
		}
		return registry.EnvColorFromARGB(uint32(n))
	case json.Number:
		n, err := x.Int64()
		if err != nil || n != int64(int32(n)) {
			fail("Not a color: %s", x)
		}
		c := registry.EnvColorFromARGB(uint32(n))
		if !argb {
			c[3] = 1
		}
		return c
	case []any:
		c := registry.EnvColor{3: 1}
		if len(x) != channels {
			fail("Input is not a list of %d elements", channels)
		}
		for i, e := range x {
			f, ok := num(e)
			if !ok {
				fail("Not a number: %v", e)
			}
			c[i] = float32(f)
		}
		return c
	}
	fail("Not a color: %v", v)
	return registry.EnvColor{}
}

var lootEntityTargets = []string{
	"this", "attacker", "direct_attacker", "attacking_player", "target_entity", "interacting_entity",
}

func contextRange(v any, provider func(any) registry.LootNumber) registry.LootRange {
	if o, ok := v.(map[string]any); ok && o["type"] == nil {
		var out registry.LootRange
		if m, has := o["min"]; has {
			out.Min = provider(m)
		}
		if m, has := o["max"]; has {
			out.Max = provider(m)
		}
		return out
	}
	return registry.LootRange{Exact: provider(v)}
}

func (decoder ResourceDecoder) damageSource(p obj) registry.LootCondition {
	if tags := list(valueOr(p, "tags", []any{}), "tags"); len(tags) == 1 && (len(p) == 1 || len(p) == 2 && p["direct_entity"] != nil) {
		tag := object(tags[0], "tag")
		if expected, _ := tag["expected"].(bool); expected && len(tag) == 2 {
			var direct string
			if d, isObj := p["direct_entity"].(map[string]any); len(p) == 2 && isObj && len(d) == 1 {
				if t, isStr := d["minecraft:entity_type"].(string); isStr && !strings.HasPrefix(t, "#") {
					direct = registry.Qualify(t)
				}
			}
			if len(p) == 1 || direct != "" {
				return decoder.damageTypeSet(required(tag, "id"), direct)
			}
		}
	}
	if source, isObj := p["source_entity"].(map[string]any); isObj && len(p) == 1 {
		if t, isStr := source["minecraft:entity_type"].(string); isStr {
			rest := len(source) - 1
			var variant string
			ok := true
			if c, has := source["minecraft:components"]; has {
				comps, isMap := c.(map[string]any)
				v, isStr := comps["minecraft:frog/variant"].(string)
				ok = isMap && len(comps) == 1 && isStr
				variant, rest = v, rest-1
			}
			if ok && rest == 0 {
				return registry.LootDamageSource{SourceType: registry.Qualify(t), FrogVariant: variant}
			}
		}
	}
	var out registry.LootDamageSource
	for _, x := range list(valueOr(p, "tags", []any{}), "tags") {
		t := object(x, "a damage source tag")
		out.Tags = append(out.Tags, registry.LootDamageTag{Set: decoder.damageHolderSet(required(t, "id")), Expected: requireFlag(t, "expected")})
	}
	for key, dst := range map[string]**registry.LootEntityPredicate{"direct_entity": &out.Direct, "source_entity": &out.Source} {
		if v, ok := p[key]; ok {
			e := decoder.entityPredicate(object(v, key))
			*dst = &e
		}
	}
	if _, ok := p["is_direct"]; ok {
		out.IsDirect = new(requireFlag(p, "is_direct"))
	}
	return out
}

func (decoder ResourceDecoder) damageTypeSet(id any, direct string) registry.LootCondition {
	set := decoder.damageHolderSet(id)
	if set.IsTag || len(set.Types) == 1 {
		return registry.LootDamageSource{DamageTypes: set, DirectType: direct}
	}
	terms := make([]registry.LootCondition, len(set.Types))
	for i, damage := range set.Types {
		terms[i] = registry.LootDamageSource{DamageTypes: &registry.DamageTypeSet{Types: []registry.DamageType{damage}}, DirectType: direct}
	}
	return registry.LootAnyOf{Terms: terms}
}

func damageHolderSet(id any) *registry.DamageTypeSet {
	return liveResourceDecoder().damageHolderSet(id)
}

func (decoder ResourceDecoder) damageHolderSet(id any) *registry.DamageTypeSet {
	types, _ := registry.Get("minecraft:damage_type")
	known := func(v any) registry.DamageType {
		name := registry.Qualify(str(v, "damage type"))
		if types.ID(name) < 0 {
			fail("Unknown registry key in ResourceKey[minecraft:root / minecraft:damage_type]: %s", name)
		}
		return damageTypeOf(name)
	}
	switch v := id.(type) {
	case string:
		name := registry.Qualify(strings.TrimPrefix(v, "#"))
		if strings.HasPrefix(v, "#") || types.ID(name) < 0 && decoder.tags.DamageTypeTagExists(name) {
			return &registry.DamageTypeSet{Tag: registry.DamageTypeTagOf(name), IsTag: true}
		}
		return &registry.DamageTypeSet{Types: []registry.DamageType{known(v)}}
	case []any:
		set := &registry.DamageTypeSet{Types: make([]registry.DamageType, len(v))}
		for i, e := range v {
			set.Types[i] = known(e)
		}
		return set
	}
	fail("damage type is not a name, a list or a tag")
	return nil
}

func qualifyKeys(o obj) obj {
	out := make(obj, len(o))
	for k, v := range o {
		q := registry.Qualify(k)
		if _, dup := out[q]; dup {
			fail("Duplicate entry for key %s", q)
		}
		out[q] = v
	}
	return out
}

func (decoder ResourceDecoder) itemPredicate(p obj) registry.LootItemPredicate {
	if preds, ok := p["predicates"]; ok {
		p = maps.Clone(p)
		p["predicates"] = qualifyKeys(object(preds, "predicates"))
	}
	var out registry.LootItemPredicate
	if needsFullItemPredicate(p) {
		full := decoder.tags.DecodeItemPredicate(nbtOf(p))
		out.Full = &full
	}
	if items, ok := p["items"]; ok {
		out.Items = holderSet(items, "item", decoder.tags.ItemTagMembers)
	}
	if preds, ok := p["predicates"]; ok {
		po := object(preds, "predicates")
		unknownKeys(po, "item predicates", componentPredicateTypes...)
		for _, presence := range []struct {
			key string
			dst *bool
		}{{"minecraft:dyed_color", &out.HasDyedColor}, {"minecraft:map_id", &out.HasMapID}} {
			if v, ok := po[presence.key]; ok {
				unknownKeys(object(v, presence.key+" predicate"), presence.key+" predicate")
				*presence.dst = true
			}
		}
		for _, component := range []struct {
			key string
			dst *[]registry.LootEnchantments
		}{
			{"minecraft:enchantments", &out.Enchantments}, {"minecraft:stored_enchantments", &out.StoredEnchantments},
		} {
			if _, ok := po[component.key]; !ok {
				continue
			}
			for _, e := range list(po[component.key], component.key) {
				eo := object(e, "enchantment predicate")
				var ench registry.LootEnchantments
				if names, has := eo["enchantments"]; has {
					ench.Enchantments = holderSet(names, "enchantment", decoder.tags.EnchantmentTagMembers)
				}
				switch lv := eo["levels"].(type) {
				case nil:
				case json.Number:
					f, _ := lv.Float64()
					ench.Min, ench.Max = int32(f), int32(f)
				default:
					lo := object(lv, "levels")
					ench.Min, ench.Max = int32(optNum(lo, "min", 0)), int32(optNum(lo, "max", 0))
				}
				*component.dst = append(*component.dst, ench)
			}
		}
	}
	return out
}

var componentPredicateTypes = []string{
	"minecraft:damage", "minecraft:enchantments", "minecraft:stored_enchantments", "minecraft:potion_contents",
	"minecraft:custom_data", "minecraft:container", "minecraft:bundle_contents", "minecraft:firework_explosion",
	"minecraft:fireworks", "minecraft:writable_book_content", "minecraft:written_book_content",
	"minecraft:attribute_modifiers", "minecraft:trim", "minecraft:jukebox_playable", "minecraft:villager/variant",
	"minecraft:dyed_color", "minecraft:map_id",
}

func needsFullItemPredicate(p obj) bool {
	full := false
	if c, ok := p["count"]; ok {
		switch c.(type) {
		case json.Number:
		case map[string]any:
		default:
			fail("count is not a number or a range")
		}
		full = true
	}
	if c, ok := p["components"]; ok {
		for key := range object(c, "components") {
			if _, known := registry.ComponentID(registry.Qualify(key)); !known {
				fail("Unknown registry key in ResourceKey[minecraft:root / minecraft:data_component_type]: %s", registry.Qualify(key))
			}
		}
		full = true
	}
	if preds, ok := p["predicates"]; ok {
		for key := range object(preds, "predicates") {
			if !slices.Contains(componentPredicateTypes, key) || key == "minecraft:enchantments" ||
				key == "minecraft:stored_enchantments" || key == "minecraft:dyed_color" || key == "minecraft:map_id" {
				continue
			}
			full = true
		}
	}
	return full
}

func nbtOf(v obj) nbt.Compound {
	compound, err := nbt.ParseOrderedSNBT(snbt(map[string]any(v)))
	if err != nil {
		fail("Failed to convert the item predicate: %v", err)
	}
	return compound.Entries()
}

func (decoder ResourceDecoder) componentTests(predicates obj) []registry.LootComponentTest {
	var out []registry.LootComponentTest
	for name, v := range predicates {
		switch name {
		case "minecraft:villager/variant":
			out = append(out, registry.LootComponentTest{VillagerTypes: holderSet(v, "villager type", func(string) ([]string, bool) { return nil, false })})
		case "minecraft:custom_data":
			out = append(out, registry.LootComponentTest{CustomData: nbtPredicate(v, "custom_data")})
		case "minecraft:potion_contents":
			potion := object(v, "potion_contents predicate")
			if _, has := potion["effects"]; has {
				unsupported("a potion_contents predicate with effects is not supported by this server")
			}
			test := registry.LootComponentTest{Potion: true}
			if set, has := potion["potions"]; has {
				test.Potions = holderSet(set, "potion", decoder.tags.PotionTagMembers)
			}
			out = append(out, test)
		case "minecraft:damage", "minecraft:enchantments", "minecraft:stored_enchantments",
			"minecraft:container", "minecraft:bundle_contents", "minecraft:firework_explosion", "minecraft:fireworks",
			"minecraft:writable_book_content", "minecraft:written_book_content", "minecraft:attribute_modifiers",
			"minecraft:trim", "minecraft:jukebox_playable":
			out = append(out, registry.LootComponentTest{Never: true})
		default:
			fail("unknown component predicate %s", name)
		}
	}
	return out
}

func (decoder ResourceDecoder) locationPredicate(predicate obj) registry.LootLocationCheck {
	var out registry.LootLocationCheck
	if v, ok := predicate["position"]; ok {
		position := object(v, "position")
		out.Position = &[3]registry.AdvancementRange{doubleRange(position, "x"), doubleRange(position, "y"), doubleRange(position, "z")}
	}
	if v, ok := predicate["block"]; ok {
		block := object(v, "block predicate")
		if raw := block["blocks"]; raw != nil {
			if name, isStr := raw.(string); isStr {
				if tag, isTag := strings.CutPrefix(name, "#"); isTag {
					tagMembers("block", tag, decoder.tags.BlockTagMembers)
					out.Block = "#" + registry.Qualify(tag)
				} else {
					out.Block = registry.Qualify(name)
				}
			} else {
				out.Blocks = holderSet(raw, "block", decoder.tags.BlockTagMembers)
				if out.Blocks == nil {
					out.Blocks = []string{}
				}
			}
		}
		out.Properties = stateProperties(block["state"])
		if text, has := block["nbt"]; has {
			compound, err := nbt.ParseOrderedSNBT(str(text, "block nbt"))
			if err != nil {
				fail("Failed to parse block nbt: %v", err)
			}
			out.BlockNBT = compound
		}
		out.BlockComponents = decoder.blockComponentMatchers(block)
	}
	if raw := predicate["biomes"]; raw != nil {
		out.Biomes = holderSet(raw, "worldgen/biome", decoder.tags.BiomeTagMembers)
	}
	if raw := predicate["structures"]; raw != nil {
		out.Structures = append([]string{}, holderSet(raw, "worldgen/structure", registry.StructureTagMembers)...)
	}
	if raw, ok := predicate["dimension"]; ok {
		out.Dimension = registry.Qualify(str(raw, "dimension"))
	}
	if _, ok := predicate["smokey"]; ok {
		out.Smokey = new(requireFlag(predicate, "smokey"))
	}
	if _, ok := predicate["can_see_sky"]; ok {
		out.CanSeeSky = new(requireFlag(predicate, "can_see_sky"))
	}
	if v, ok := predicate["light"]; ok {
		light := object(v, "light predicate")
		r := doubleRange(light, "light")
		out.Light = &r
	}
	if v, ok := predicate["fluid"]; ok {
		fluid := object(v, "fluid predicate")
		out.Fluid = &registry.LootFluidCheck{Properties: stateProperties(fluid["state"])}
		if raw := fluid["fluids"]; raw != nil {
			out.Fluid.Fluids = holderSet(raw, "fluid", fluidTagMembers)
		}
	}
	return out
}

func fluidTagMembers(tag string) ([]string, bool) {
	switch registry.Qualify(tag) {
	case "minecraft:water":
		return []string{"minecraft:water", "minecraft:flowing_water"}, true
	case "minecraft:lava":
		return []string{"minecraft:lava", "minecraft:flowing_lava"}, true
	}
	return nil, false
}

func (decoder ResourceDecoder) playerPredicate(o obj) *registry.LootPlayerPredicate {
	out := &registry.LootPlayerPredicate{}
	out.LevelMin, out.LevelMax = intRange(o["level"])
	if v, ok := o["food"]; ok {
		food := object(v, "food")
		out.FoodMin, out.FoodMax = intRange(food["level"])
		out.SaturationMin, out.SaturationMax = intRange(food["saturation"])
	}
	if v, ok := o["gamemode"]; ok {
		out.GameModes = []string{}
		for _, m := range list(v, "gamemode") {
			mode := str(m, "gamemode")
			if !slices.Contains([]string{"survival", "creative", "adventure", "spectator"}, mode) {
				fail("unknown game type %s", mode)
			}
			out.GameModes = append(out.GameModes, mode)
		}
	}
	for _, sv := range list(o["stats"], "stats") {
		so := object(sv, "stat matcher")
		st := registry.LootStatPredicate{Type: registry.Qualify(requireStr(so, "type")), Stat: registry.Qualify(requireStr(so, "stat"))}
		if _, _, ok := registry.StatID(st.Type, st.Stat); !ok {
			fail("unknown statistic %s of type %s", st.Stat, st.Type)
		}
		st.Min, st.Max = intRange(so["value"])
		out.Stats = append(out.Stats, st)
	}
	if v, ok := o["recipes"]; ok {
		out.Recipes = map[string]bool{}
		for name := range object(v, "recipes") {
			out.Recipes[registry.Qualify(name)] = requireFlag(object(v, "recipes"), name)
		}
	}
	if v, ok := o["advancements"]; ok {
		out.Advancements = map[string]registry.LootAdvancementPredicate{}
		for name, av := range object(v, "advancements") {
			if criteria, isMap := av.(obj); isMap {
				ap := registry.LootAdvancementPredicate{Criteria: map[string]bool{}}
				for c := range criteria {
					ap.Criteria[c] = requireFlag(criteria, c)
				}
				out.Advancements[registry.Qualify(name)] = ap
				continue
			}
			b, isBool := av.(bool)
			if !isBool {
				fail("advancement %s is neither a boolean nor a criteria map", name)
			}
			out.Advancements[registry.Qualify(name)] = registry.LootAdvancementPredicate{Done: b}
		}
	}
	if v, ok := o["looking_at"]; ok {
		nested := decoder.entityPredicate(object(v, "looking_at"))
		out.LookingAt = &nested
	}
	if v, ok := o["input"]; ok {
		input := object(v, "input")
		out.Input = &registry.LootInputPredicate{}
		for key, dst := range map[string]**bool{
			"forward": &out.Input.Forward, "backward": &out.Input.Backward, "left": &out.Input.Left, "right": &out.Input.Right,
			"jump": &out.Input.Jump, "sneak": &out.Input.Sneak, "sprint": &out.Input.Sprint,
		} {
			if _, has := input[key]; has {
				*dst = new(flag(input, key, false))
			}
		}
	}
	return out
}

var SlotRangeKnown func(name string) bool

func doubleRange(o obj, key string) registry.AdvancementRange {
	if v, ok := o[key]; ok {
		return advDoubleRange(key, v)
	}
	return registry.AdvancementRange{}
}

func entityPredicate(p obj) registry.LootEntityPredicate {
	return liveResourceDecoder().entityPredicate(p)
}

func (decoder ResourceDecoder) entityPredicate(p obj) registry.LootEntityPredicate {
	p = qualifyKeys(p)
	unknownKeys(p, "entity predicate", "minecraft:flags", "minecraft:vehicle", "minecraft:components",
		"minecraft:type_specific/sheep", "minecraft:type_specific/cube_mob", "minecraft:type_specific/raider", "minecraft:entity_type", "minecraft:equipment",
		"minecraft:type_specific/player", "minecraft:type_specific/lightning", "minecraft:type_specific/fishing_hook", "minecraft:predicates",
		"minecraft:effects", "minecraft:nbt", "minecraft:team", "minecraft:entity_tags", "minecraft:periodic_tick", "minecraft:passenger", "minecraft:targeted_entity",
		"minecraft:location", "minecraft:stepping_on", "minecraft:movement_affected_by", "minecraft:distance", "minecraft:movement", "minecraft:slots")
	var out registry.LootEntityPredicate
	if v, ok := p["minecraft:flags"]; ok {
		flags := object(v, "flags")
		for key, dst := range map[string]**bool{
			"is_on_ground": &out.OnGround, "is_on_fire": &out.OnFire, "is_sneaking": &out.Sneaking,
			"is_sprinting": &out.Sprinting, "is_swimming": &out.Swimming, "is_flying": &out.Flying,
			"is_baby": &out.Baby, "is_in_water": &out.InWater, "is_fall_flying": &out.FallFlying,
		} {
			if _, has := flags[key]; has {
				*dst = new(flag(flags, key, false))
			}
		}
	}
	for key, dst := range map[string]**registry.LootEntityPredicate{
		"minecraft:vehicle": &out.VehiclePredicate, "minecraft:passenger": &out.Passenger, "minecraft:targeted_entity": &out.Targeted,
	} {
		if v, ok := p[key]; ok {
			obj := object(v, key)
			nested := decoder.entityPredicate(obj)
			if key == "minecraft:vehicle" && len(obj) == 1 && nested.Type != "" {
				out.Vehicle = nested.Type
				continue
			}
			*dst = &nested
		}
	}
	for key, dst := range map[string]**registry.LootLocationCheck{
		"minecraft:location": &out.Location, "minecraft:stepping_on": &out.SteppingOn, "minecraft:movement_affected_by": &out.MovementAffectedBy,
	} {
		if v, ok := p[key]; ok {
			loc := decoder.locationPredicate(object(v, key))
			*dst = &loc
		}
	}
	if v, ok := p["minecraft:distance"]; ok {
		d := object(v, "distance")
		out.Distance = &registry.AdvancementDistance{X: doubleRange(d, "x"), Y: doubleRange(d, "y"), Z: doubleRange(d, "z"),
			Horizontal: doubleRange(d, "horizontal"), Absolute: doubleRange(d, "absolute")}
	}
	if v, ok := p["minecraft:movement"]; ok {
		m := object(v, "movement")
		out.Movement = &registry.LootMovement{X: doubleRange(m, "x"), Y: doubleRange(m, "y"), Z: doubleRange(m, "z"), Speed: doubleRange(m, "speed"),
			HorizontalSpeed: doubleRange(m, "horizontal_speed"), VerticalSpeed: doubleRange(m, "vertical_speed"), FallDistance: doubleRange(m, "fall_distance")}
	}
	if v, ok := p["minecraft:slots"]; ok {
		out.Slots = []registry.LootSlotPredicate{}
		for name, item := range object(v, "slots") {
			if SlotRangeKnown != nil && !SlotRangeKnown(name) {
				fail("unknown slot range %s", name)
			}
			out.Slots = append(out.Slots, registry.LootSlotPredicate{Slots: name, Item: decoder.itemPredicate(object(item, "item predicate"))})
		}
		slices.SortFunc(out.Slots, func(a, b registry.LootSlotPredicate) int { return strings.Compare(a.Slots, b.Slots) })
	}
	if v, ok := p["minecraft:effects"]; ok {
		out.Effects = lootEffects(v)
	}
	if v, ok := p["minecraft:nbt"]; ok {
		out.NBT = nbtPredicate(v, "nbt")
	}
	if v, ok := p["minecraft:team"]; ok {
		out.Team, out.HasTeam = str(v, "team"), true
	}
	if v, ok := p["minecraft:entity_tags"]; ok {
		tags := object(v, "entity tags")
		read := func(key string) []string {
			var names []string
			if lv, has := tags[key]; has {
				names = []string{}
				for _, n := range list(lv, key) {
					names = append(names, str(n, key))
				}
			}
			return names
		}
		out.TagsAny, out.TagsAll, out.TagsNone, out.HasTags = read("any_of"), read("all_of"), read("none_of"), true
	}
	if v, ok := p["minecraft:periodic_tick"]; ok {
		f, isNum := num(v)
		if !isNum || f < 1 {
			fail("periodic_tick must be a positive integer")
		}
		out.Period = int32(f)
	}
	if v, ok := p["minecraft:components"]; ok {
		components := object(v, "components")
		out.Components = map[string]string{}
		for name, value := range components {
			if _, held := registry.LootEntityTagComponents[name]; held {
				if typed, isTyped := typedNBT(value); isTyped {
					if out.ExactTagComponents == nil {
						out.ExactTagComponents = map[string]nbt.Tag{}
					}
					out.ExactTagComponents[name] = typed
					continue
				}
				tag, err := protocol.JSONValueTag(value)
				if err != nil {
					fail("entity component %s: %v", name, err)
				}
				if out.TagComponents == nil {
					out.TagComponents = map[string]nbt.Tag{}
				}
				out.TagComponents[name] = tag
				continue
			}
			if !slices.Contains(registry.LootEntityComponents[:], name) {
				fail("entity component %s is not modelled", name)
			}
			out.Components[name] = str(value, name)
			if _, isEnum := registry.EnumComponentName(name, 0); !isEnum && strings.Contains(name, "variant") {
				out.Components[name] = registry.Qualify(out.Components[name])
			}
		}
	}
	if v, ok := p["minecraft:predicates"]; ok {
		out.ComponentTests = decoder.componentTests(object(v, "predicates"))
	}
	if v, ok := p["minecraft:type_specific/player"]; ok {
		out.Player = decoder.playerPredicate(object(v, "player predicate"))
	}
	if v, ok := p["minecraft:type_specific/lightning"]; ok {
		bolt := object(v, "lightning predicate")
		out.Lightning = &registry.LootLightningPredicate{}
		out.Lightning.FiredMin, out.Lightning.FiredMax = intRange(bolt["blocks_set_on_fire"])
		if struck, has := bolt["entity_struck"]; has {
			nested := decoder.entityPredicate(object(struck, "entity_struck"))
			out.Lightning.Struck = &nested
		}
	}
	if v, ok := p["minecraft:type_specific/fishing_hook"]; ok {
		hook := object(v, "fishing hook predicate")
		out.FishingHook = &registry.LootFishingHookPredicate{}
		if _, has := hook["in_open_water"]; has {
			out.FishingHook.InOpenWater = new(flag(hook, "in_open_water", false))
		}
	}
	if v, ok := p["minecraft:type_specific/sheep"]; ok {
		sheep := object(v, "sheep predicate")
		out.Sheared = new(flag(sheep, "sheared", false))
	}
	if v, ok := p["minecraft:type_specific/raider"]; ok {
		raider := object(v, "raider predicate")
		out.Captain = new(flag(raider, "is_captain", false))
		out.HasRaid = new(flag(raider, "has_raid", false))
	}
	if v, ok := p["minecraft:type_specific/cube_mob"]; ok {
		cube := object(v, "cube mob predicate")
		out.CubeSizeMin, out.CubeSizeMax = intRange(cube["size"])
	}
	if v, ok := p["minecraft:entity_type"]; ok {
		if typ, isStr := v.(string); isStr && !strings.HasPrefix(typ, "#") {
			out.Type = registry.Qualify(typ)
		} else {
			out.Types = holderSet(v, "entity type", decoder.tags.EntityTypeTagMembers)
			if out.Types == nil {
				out.Types = []string{}
			}
		}
	}
	if v, ok := p["minecraft:equipment"]; ok {
		equipment := object(v, "equipment")
		for key, dst := range map[string]**registry.LootItemPredicate{
			"head": &out.Head, "chest": &out.Chest, "legs": &out.Legs, "feet": &out.Feet,
			"body": &out.Body, "mainhand": &out.Mainhand, "offhand": &out.Offhand,
		} {
			if slot, has := equipment[key]; has {
				pred := decoder.itemPredicate(object(slot, key))
				*dst = &pred
			}
		}
	}
	return out
}

func intRange(v any) (lo, hi *float64) {
	if v == nil {
		return nil, nil
	}
	if f, ok := num(v); ok {
		return new(f), new(f)
	}
	o := object(v, "range")
	if _, ok := o["min"]; ok {
		lo = new(requireNum(o, "min"))
	}
	if _, ok := o["max"]; ok {
		hi = new(requireNum(o, "max"))
	}
	return lo, hi
}

func (d lootDecoder) intLimit(o obj) (lo, hi registry.LootNumber) {
	bound := func(key string) registry.LootNumber {
		if v, ok := o[key]; ok {
			return d.intProvider(v)
		}
		return nil
	}
	return bound("min"), bound("max")
}

var lootConditionTypes = []string{
	"inverted", "any_of", "all_of", "random_chance", "random_chance_with_enchanted_bonus",
	"entity_properties", "killed_by_player", "entity_scores", "match_block", "match_tool",
	"table_bonus", "survives_explosion", "damage_source_properties", "location_check",
	"weather_check", "time_check", "int_value_check", "float_value_check",
	"enchantment_active_check", "environment_attribute_check",
}

var lootFunctionTypes = []string{
	"set_count", "set_item", "enchant_with_levels", "enchant_randomly",
	"set_enchantments", "set_custom_data", "set_components", "furnace_smelt",
	"enchanted_count_increase", "set_damage", "set_attributes", "set_name",
	"exploration_map", "set_stew_effect", "copy_name", "set_contents",
	"modify_contents", "filtered", "limit_count", "apply_bonus",
	"set_loot_table", "explosion_decay", "set_lore", "fill_player_head",
	"copy_custom_data", "copy_state", "set_banner_pattern", "set_potion",
	"set_random_dyes", "set_random_potion", "set_instrument", "reference",
	"sequence", "copy_components", "set_fireworks", "set_firework_explosion",
	"set_book_cover", "set_written_book_pages", "set_writable_book_pages",
	"toggle_tooltips", "set_ominous_bottle_amplifier", "set_custom_model_data",
	"discard",
}

func (d lootDecoder) functions(v any) []registry.LootFunction {
	var out []registry.LootFunction
	for _, f := range list(v, "functions") {
		out = append(out, d.function(object(f, "function")))
	}
	return out
}

func holderName(name string) string {
	if strings.HasPrefix(name, "#") {
		unsupported("a holder set %s is not supported by this server", name)
	}
	return registry.Qualify(name)
}

func (d lootDecoder) modifiers(o obj) []registry.LootFunction {
	v, ok := o["modifier"]
	if !ok {
		if !d.inlineLootTable {
			return d.functions(o["functions"])
		}
		return nil
	}
	if d.inlineLootTable {
		defer partialLoot()
	}
	fn := d.modifierHolder(v)
	if seq, ok := fn.(registry.LootFunctionSequence); ok {
		return seq.Functions
	}
	return []registry.LootFunction{fn}
}

func (d lootDecoder) modifierHolder(v any) registry.LootFunction {
	switch h := v.(type) {
	case string:
		return registry.LootFunctionReference{Name: holderName(h)}
	case []any:
		return registry.LootFunctionSequence{Functions: d.modifierHolders(h)}
	}
	if d.inlineLootTable {
		defer modifierAlternatives(v, true)
	}
	return d.function(object(v, "modifier"))
}

func modifierAlternatives(v any, direct bool) {
	r := recover()
	if r == nil {
		return
	}
	failure, ok := r.(lootFailure)
	if !ok {
		panic(r)
	}
	if failure.partial || failure.overflow {
		panic(failure)
	}
	if _, list := v.([]any); list {
		failure.partial = true
		panic(failure)
	}
	msg := fmt.Sprintf("Failed to parse either. First: Not a string; Second: Failed to parse either. First: Not a list: %s; Second: %s", snbt(v), failure.msg)
	if direct {
		msg = fmt.Sprintf("Failed to parse either. First: %s; Second: %s", failure.msg, msg)
	}
	panic(lootFailure{msg: msg})
}

func (d lootDecoder) modifierHolders(v any) []registry.LootFunction {
	if d.inlineLootTable {
		if _, name := v.(string); !name {
			defer modifierAlternatives(v, false)
		}
	}
	var out []registry.LootFunction
	for _, f := range holderList(v) {
		if name, ok := f.(string); ok {
			out = append(out, registry.LootFunctionReference{Name: holderName(name)})
			continue
		}
		out = append(out, d.function(object(f, "function")))
	}
	return out
}

func (decoder ResourceDecoder) enchantOptions(f obj) (names []string, tag string) {
	v, ok := f["options"]
	if !ok {
		return nil, ""
	}
	names = holderSet(v, "enchantment", decoder.tags.EnchantmentTagMembers)
	if s, isTag := v.(string); isTag {
		if name, ok := strings.CutPrefix(s, "#"); ok {
			return nil, registry.Qualify(name)
		}
	}
	return names, ""
}

func (d lootDecoder) function(f obj) registry.LootFunction {
	key := "type"
	if _, ok := f[key]; !ok && d.legacyFunctions {
		if _, ok := f["function"]; ok {
			key = "function"
		}
	}
	typeName, ok := required(f, key).(string)
	if !ok {
		fail("Not a string")
	}
	kind := registry.Qualify(typeName)
	if !slices.Contains(lootFunctionTypes, strings.TrimPrefix(kind, "minecraft:")) {
		fail("Unknown registry key in ResourceKey[minecraft:root / minecraft:loot_function_type]: %s", kind)
	}
	if kind == "minecraft:sequence" {
		return registry.LootFunctionSequence{Functions: d.modifierHolders(f["functions"])}
	}
	conds := d.conditions(f)
	switch kind {
	case "minecraft:discard":
		return registry.LootDiscard{Conditions: conds}
	case "minecraft:set_item":
		name := registry.Qualify(requireStr(f, "item"))
		if _, ok := registry.ItemID(name); !ok {
			fail("Unknown registry key in ResourceKey[minecraft:root / minecraft:item]: %s", name)
		}
		if name == "minecraft:air" {
			fail("Item must not be minecraft:air")
		}
		return registry.LootSetItem{Item: name, Conditions: conds}
	case "minecraft:set_name":
		return setName(f, conds)
	case "minecraft:set_lore":
		var lines []protocol.Text
		for _, l := range list(required(f, "lore"), "lore") {
			lines = append(lines, textComponent(l))
		}
		if len(lines) > 256 {
			fail("List is too long: %d > 256", len(lines))
		}
		return registry.LootSetLore{Lines: lines, Operation: listOperation(f, 256), Entity: textEntity(f), Conditions: conds}
	case "minecraft:set_custom_data":
		tag, ok := required(f, "tag").(string)
		if !ok {
			object, isObject := f["tag"].(map[string]any)
			if !isObject {
				fail("Not a string")
			}
			tag = snbt(object)
		}
		compound, err := nbt.ParseOrderedSNBT(tag)
		if err != nil {
			fail("Failed to parse tag: %v", err)
		}
		return registry.LootSetCustomData{Tag: compound, Conditions: conds}
	case "minecraft:toggle_tooltips":
		toggles := map[string]bool{}
		for k, v := range object(required(f, "toggles"), "toggles") {
			name := registry.Qualify(k)
			if _, ok := registry.ComponentID(name); !ok {
				unsupported("data component %s is not supported by this server", name)
			}
			shown, isBool := v.(bool)
			if !isBool {
				fail("Not a boolean: %v", v)
			}
			toggles[name] = shown
		}
		return registry.LootToggleTooltips{Toggles: toggles, Conditions: conds}
	case "minecraft:copy_name":
		source := requireStr(f, "source")
		switch source {
		case "this", "attacker", "direct_attacker", "attacking_player", "target_entity", "interacting_entity", "block_entity":
		default:
			fail("Unknown context source %q", source)
		}
		return registry.LootCopyName{Source: source, Conditions: conds}
	case "minecraft:set_attributes":
		var modifiers []registry.LootAttributeModifier
		for _, m := range list(required(f, "modifiers"), "modifiers") {
			modifiers = append(modifiers, d.attributeModifier(object(m, "modifier")))
		}
		return registry.LootSetAttributes{Modifiers: modifiers, Replace: flag(f, "replace", true), Conditions: conds}
	case "minecraft:reference":
		return registry.LootFunctionReference{Name: registry.Qualify(requireStr(f, "name")), Conditions: conds}
	case "minecraft:set_count":
		return registry.LootSetCount{Count: d.intAt(f, "count"), Add: flag(f, "add", false), Conditions: conds}
	case "minecraft:apply_bonus":
		return registry.LootApplyBonus{Enchantment: registry.Qualify(requireStr(f, "enchantment")), Formula: bonusFormula(f), Conditions: conds}
	case "minecraft:explosion_decay":
		return registry.LootExplosionDecay{Conditions: conds}
	case "minecraft:limit_count":
		lo, hi := d.intLimit(object(valueOr(f, "limit", obj{}), "limit"))
		return registry.LootLimitCount{Min: lo, Max: hi, Conditions: conds}
	case "minecraft:enchanted_count_increase":
		return registry.LootEnchantedCount{
			Enchantment: registry.Qualify(requireStr(f, "enchantment")), Count: d.floatAt(f, "count"),
			Limit: int32(optNum(f, "limit", 0)), Conditions: conds,
		}
	case "minecraft:furnace_smelt":
		return registry.LootFurnaceSmelt{UseInputCount: flag(f, "use_input_count", true), Conditions: conds}
	case "minecraft:copy_components":
		src := requireStr(f, "source")
		switch src {
		case "block_entity", "tool", "this", "attacker", "direct_attacker", "attacking_player", "target_entity", "interacting_entity":
		default:
			fail("Unknown loot context parameter: %s", src)
		}
		if src == "block_entity" {
			src = ""
		}
		return registry.LootCopyComponents{Source: src, Include: includeList(f), Exclude: stringList(f["exclude"]), Conditions: conds}
	case "minecraft:set_random_dyes":
		return registry.LootSetRandomDyes{Count: d.intAt(f, "number_of_dyes"), Conditions: conds}
	case "minecraft:set_random_potion":
		var options []string
		if v, ok := f["options"]; ok {
			options = holderSet(v, "potion", d.tags.PotionTagMembers)
		}
		return registry.LootSetRandomPotion{Options: options, Conditions: conds}
	case "minecraft:set_potion":
		return registry.LootSetPotion{Potion: registry.Qualify(requireStr(f, "id")), Conditions: conds}
	case "minecraft:set_ominous_bottle_amplifier":
		return registry.LootSetOminousBottleAmplifier{Amplifier: d.intAt(f, "amplifier"), Conditions: conds}
	case "minecraft:set_stew_effect":
		effects := []registry.LootStewEffect{}
		for _, e := range list(f["effects"], "effects") {
			o := object(e, "a stew effect")
			effects = append(effects, registry.LootStewEffect{
				Effect: registry.Qualify(requireStr(o, "type")), Duration: d.intAt(o, "duration"),
			})
		}
		return registry.LootSetStewEffect{Effects: effects, Conditions: conds}
	case "minecraft:exploration_map":
		decoration := "minecraft:mansion"
		var destination any = "#minecraft:on_treasure_maps"
		if v, ok := f["destination"]; ok {
			destination = v
			if s, isStr := v.(string); isStr && !strings.HasPrefix(s, "#") && !registry.StructureExists(registry.Qualify(s)) {
				destination = "#" + s
			}
		}
		if _, ok := f["decoration"]; ok {
			decoration = registry.Qualify(requireStr(f, "decoration"))
		}
		return registry.LootExplorationMap{
			Destination: holderSet(destination, "structure", registry.StructureTagMembers), Decoration: decoration,
			Zoom: int32(optNum(f, "zoom", 2)), SearchRadius: int32(optNum(f, "search_radius", 50)),
			SkipExistingChunks: flag(f, "skip_existing_chunks", true), Conditions: conds,
		}
	case "minecraft:set_instrument":
		return registry.LootSetInstrument{Options: holderSet(f["options"], "instrument", d.tags.InstrumentTagMembers), Conditions: conds}
	case "minecraft:copy_state":
		return registry.LootCopyState{Block: registry.Qualify(requireStr(f, "block")), Properties: stringList(f["properties"]), Conditions: conds}
	case "minecraft:set_damage":
		return registry.LootSetDamage{Damage: d.floatAt(f, "damage"), Add: flag(f, "add", false), Conditions: conds}
	case "minecraft:set_enchantments":
		levels := map[string]registry.LootNumber{}
		for k, v := range object(f["enchantments"], "enchantments") {
			levels[registry.Qualify(k)] = d.intProvider(v)
		}
		return registry.LootSetEnchantments{Enchantments: levels, Add: flag(f, "add", false), Conditions: conds}
	case "minecraft:enchant_randomly":
		options, tag := d.enchantOptions(f)
		return registry.LootEnchantRandomly{Options: options, OptionsTag: tag, OnlyCompatible: flag(f, "only_compatible", true), IncludeAdditionalCost: flag(f, "include_additional_cost_component", false), Conditions: conds}
	case "minecraft:enchant_with_levels":
		options, tag := d.enchantOptions(f)
		return registry.LootEnchantWithLevels{Levels: d.intAt(f, "levels"), Options: options, OptionsTag: tag, IncludeAdditionalCost: flag(f, "include_additional_cost_component", false), Conditions: conds}
	case "minecraft:filtered":
		branch := func(key string) registry.LootFunction {
			if v, ok := f[key]; ok {
				if d.inlineLootTable {
					defer partialLoot()
				}
				return d.modifierHolder(v)
			}
			return nil
		}
		return registry.LootFiltered{Predicate: d.itemPredicate(object(f["item_filter"], "item_filter")),
			OnPass: branch("on_pass"), OnFail: branch("on_fail"), Conditions: conds}
	case "minecraft:copy_custom_data":
		return registry.LootCopyCustomData{Source: nbtSource(required(f, "source")), Ops: copyOps(f["ops"]), Conditions: conds}
	case "minecraft:set_contents":
		component := registry.Qualify(requireStr(f, "component"))
		switch component {
		case "minecraft:container", "minecraft:bundle_contents", "minecraft:charged_projectiles":
		default:
			fail("Unknown registry key in ResourceKey[minecraft:root / minecraft:data_component_type]: %s", component)
		}
		var entries []registry.LootEntry
		for _, e := range list(f["entries"], "entries") {
			entries = append(entries, d.entry(object(e, "entry")))
		}
		return registry.LootSetContents{Component: component, Entries: entries, Conditions: conds}
	case "minecraft:set_components":
		set := map[string]string{}
		var remove []string
		for k, v := range object(f["components"], "components") {
			if removed, ok := strings.CutPrefix(k, "!"); ok {
				remove = append(remove, registry.Qualify(removed))
				continue
			}
			set[registry.Qualify(k)] = snbt(v)
		}
		slices.Sort(remove)
		return registry.LootSetComponents{Set: set, Remove: remove, Conditions: conds}
	}
	if fn, ok := d.componentFunction(kind, f, conds); ok {
		return fn
	}
	unsupported("function %s is not supported by this server", kind)
	return nil
}

var contextNBTTargets = []string{
	"this", "attacker", "direct_attacker", "attacking_player", "target_entity", "interacting_entity", "block_entity",
}

func nbtSource(v any) registry.LootNBTSource {
	target := func(name string) registry.LootNBTSource {
		if !slices.Contains(contextNBTTargets, name) {
			fail("Invalid entity target %q", name)
		}
		return registry.LootNBTSource{Target: name}
	}
	if name, ok := v.(string); ok {
		return target(name)
	}
	o := object(v, "an NBT provider")
	switch kind := registry.Qualify(requireStr(o, "type")); kind {
	case "minecraft:context":
		return target(requireStr(o, "target"))
	case "minecraft:storage":
		return registry.LootNBTSource{Storage: registry.Qualify(requireStr(o, "source"))}
	default:
		fail("Unknown registry key in ResourceKey[minecraft:root / minecraft:loot_nbt_provider_type]: %s", kind)
	}
	return registry.LootNBTSource{}
}

func copyOps(v any) []registry.LootCopyOp {
	ops := []registry.LootCopyOp{}
	for _, e := range list(v, "ops") {
		o := object(e, "an operation")
		op := requireStr(o, "op")
		if op != "replace" && op != "append" && op != "merge" {
			fail("Unknown merge strategy %q", op)
		}
		ops = append(ops, registry.LootCopyOp{Source: requireStr(o, "source"), Target: requireStr(o, "target"), Op: op})
	}
	return ops
}

func setName(f obj, conds []registry.LootCondition) registry.LootFunction {
	target, ok := f["target"].(string)
	if ok && target != "custom_name" && target != "item_name" {
		unsupported("name target %q is not supported by this server", target)
	}
	v, ok := f["name"]
	if !ok {
		return registry.LootFunctionSequence{}
	}
	name := textComponent(v)
	return registry.LootSetName{Name: name, ItemName: target == "item_name", Entity: textEntity(f), Conditions: conds}
}

func textEntity(f obj) string {
	v, ok := f["entity"]
	if !ok {
		return ""
	}
	name := str(v, "entity")
	if name == "block_entity" || !slices.Contains(contextNBTTargets, name) {
		fail("Invalid entity target %q", name)
	}
	return name
}

func textComponent(v any) protocol.Text {
	tag, ok := v.(nbt.Tag)
	if !ok {
		var err error
		if tag, err = protocol.JSONValueTag(v); err != nil {
			fail("not a text component: %v", err)
		}
	}
	if msg := registry.CurrentTagLookup().TextComponentMalformed(tag); msg != "" {
		fail("%s", msg)
	}
	text, ok := protocol.RawTextOf(tag)
	if !ok {
		fail("text component is too large")
	}
	return text
}

func listOperation(f obj, maxSize int) registry.LootListOperation {
	op := registry.LootListOperation{Mode: "append", Size: -1}
	if v, ok := f["mode"]; ok {
		op.Mode = str(v, "mode")
	}
	nonNegative := func(key string) int {
		n := optNum(f, key, 0)
		if n < 0 {
			fail("Value must be non-negative: %v", n)
		}
		return int(n)
	}
	switch op.Mode {
	case "replace_all", "append":
	case "insert":
		op.Offset = nonNegative("offset")
	case "replace_section":
		op.Offset = nonNegative("offset")
		if _, ok := f["size"]; ok {
			op.Size = nonNegative("size")
			if op.Size > maxSize {
				fail("Size value too large: %d, max size is %d", op.Size, maxSize)
			}
		}
	default:
		fail("Unknown list operation mode %q", op.Mode)
	}
	return op
}

func (d lootDecoder) attributeModifier(m obj) registry.LootAttributeModifier {
	out := registry.LootAttributeModifier{ID: registry.Qualify(requireStr(m, "id")), Amount: d.floatAt(m, "amount")}
	out.Attribute = registry.Qualify(requireStr(m, "attribute"))
	if _, ok := registry.AttributeByName(out.Attribute); !ok {
		fail("Unknown registry key in ResourceKey[minecraft:root / minecraft:attribute]: %s", out.Attribute)
	}
	op, ok := registry.AttributeOperationByName(requireStr(m, "operation"))
	if !ok {
		fail("Unknown operation %q", requireStr(m, "operation"))
	}
	out.Operation = op
	names := []any{required(m, "slot")}
	if l, isList := names[0].([]any); isList {
		names = l
	}
	if len(names) == 0 {
		fail("List must have contents")
	}
	for _, n := range names {
		id, ok := registry.SlotGroupID(str(n, "slot"))
		if !ok {
			fail("Unknown equipment slot group %q", n)
		}
		out.Slots = append(out.Slots, id)
	}
	return out
}

func includeList(f obj) []string {
	if _, ok := f["include"]; !ok {
		return nil
	}
	return append([]string{}, stringList(f["include"])...)
}

func stringList(v any) []string {
	var out []string
	for _, e := range list(v, "list") {
		out = append(out, str(e, "list entry"))
	}
	return out
}

func bonusFormula(f obj) registry.LootBonusFormula {
	switch kind := registry.Qualify(str(f["formula"], "formula")); kind {
	case "minecraft:ore_drops":
		return registry.LootOreDrops{}
	case "minecraft:uniform_bonus_count":
		params := object(valueOr(f, "parameters", obj{}), "parameters")
		return registry.LootUniformBonus{Multiplier: int32(optNum(params, "bonusMultiplier", 1))}
	case "minecraft:binomial_with_bonus_count":
		params := object(valueOr(f, "parameters", obj{}), "parameters")
		return registry.LootBinomialBonus{Extra: int32(optNum(params, "extra", 0)), Probability: optNum(params, "probability", 0)}
	default:
		unsupported("bonus formula %s is not supported by this server", kind)
	}
	return nil
}

// must never collide with a real key
const typedNBTKey = "\x00snbt"

func MarkTypedNBT(tag nbt.Tag) {
	switch v := tag.(type) {
	case nbt.Compound:
		for key, child := range v {
			if _, isCompound := child.(nbt.Compound); isCompound && slices.Contains([]string{"custom_data", "nbt"}, strings.TrimPrefix(key, "minecraft:")) {
				v[key] = nbt.Compound{typedNBTKey: nbt.String(nbt.Stringify(child))}
				continue
			}
			MarkTypedNBT(child)
		}
	case nbt.List:
		for _, item := range v.Items {
			MarkTypedNBT(item)
		}
	}
}

func typedNBT(v any) (nbt.Tag, bool) {
	o, isObj := v.(obj)
	text, isMarked := o[typedNBTKey].(string)
	if !isObj || !isMarked {
		return nil, false
	}
	tag, err := nbt.ParseOrderedSNBT(text)
	if err != nil {
		fail("Failed to parse %s: %v", text, err)
	}
	return tag, true
}

func nbtPredicate(v any, what string) nbt.CompoundTag {
	text, isStr := v.(string)
	if o, isObj := v.(obj); isObj {
		if typed, isTyped := typedNBT(o); isTyped {
			return typed.(nbt.CompoundTag)
		}
		text = snbt(map[string]any(o))
	} else if !isStr {
		fail("%s predicate is not a string or a compound", what)
	}
	compound, err := nbt.ParseOrderedSNBT(text)
	if err != nil {
		fail("Failed to parse %s predicate: %v", what, err)
	}
	return compound
}

func snbt(v any) string {
	switch k := v.(type) {
	case map[string]any:
		if text, isMarked := k[typedNBTKey].(string); isMarked {
			return text
		}
		parts := make([]string, 0, len(k))
		for _, key := range sortedKeys(k) {
			quoted := key
			if strings.Trim(key, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-.+") != "" || key == "true" || key == "false" {
				b, _ := json.Marshal(key)
				quoted = string(b)
			}
			parts = append(parts, quoted+":"+snbt(k[key]))
		}
		return "{" + strings.Join(parts, ",") + "}"
	case []any:
		parts := make([]string, len(k))
		for i, e := range k {
			parts[i] = snbt(e)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case bool:
		return strconv.FormatBool(k)
	case json.Number:
		if text := k.String(); strings.ContainsAny(text, ".eE") {
			f, _ := k.Float64()
			text = strconv.FormatFloat(f, 'g', -1, 64)
			if !strings.ContainsAny(text, ".e") {
				text += ".0"
			}
			return text + "d"
		}
		return k.String()
	case string:
		quoted, _ := json.Marshal(k)
		return string(quoted)
	}
	unsupported("a component value of this kind is not supported by this server")
	return ""
}

func lootItems(names []string) []registry.Item {
	items := make([]registry.Item, 0, len(names))
	for _, name := range names {
		if item, ok := registry.ItemByName(name); ok {
			items = append(items, item)
		}
	}
	return items
}

func lootEffects(v any) map[string]registry.LootEffectPredicate {
	out := map[string]registry.LootEffectPredicate{}
	for name, ev := range object(v, "effects") {
		name = registry.Qualify(name)
		if _, known := registry.MobEffectID(name); !known {
			fail("unknown mob effect %s", name)
		}
		eo := object(ev, "effect predicate")
		var ep registry.LootEffectPredicate
		ep.AmplifierMin, ep.AmplifierMax = intRange(eo["amplifier"])
		ep.DurationMin, ep.DurationMax = intRange(eo["duration"])
		if _, has := eo["ambient"]; has {
			ep.Ambient = new(flag(eo, "ambient", false))
		}
		if _, has := eo["visible"]; has {
			ep.Visible = new(flag(eo, "visible", false))
		}
		out[name] = ep
	}
	return out
}

func (decoder ResourceDecoder) blockComponentMatchers(block obj) *registry.ItemPredicate {
	matchers := obj{}
	if c, ok := block["components"]; ok {
		co := object(c, "components")
		for key := range co {
			if _, known := registry.ComponentID(registry.Qualify(key)); !known {
				fail("Unknown registry key in ResourceKey[minecraft:root / minecraft:data_component_type]: %s", registry.Qualify(key))
			}
		}
		if len(co) > 0 {
			matchers["components"] = co
		}
	}
	if preds, ok := block["predicates"]; ok {
		po := qualifyKeys(object(preds, "predicates"))
		unknownKeys(po, "block predicates", componentPredicateTypes...)
		if len(po) > 0 {
			matchers["predicates"] = po
		}
	}
	if len(matchers) == 0 {
		return nil
	}
	full := decoder.tags.DecodeItemPredicate(nbtOf(matchers))
	return &full
}
