package command

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/scoreboard"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const resolveDepthLimit = 100

func parseComponentArgument(text string) parsedComponent {
	return parseComponent(text, registry.CurrentTagLookup())
}

func parseComponent(text string, lookup *registry.TagLookup) parsedComponent {
	tag, end, perr := nbt.ParseValueTag(text)
	if perr != nil {
		return parsedComponent{perr: perr}
	}
	entry := parsedComponent{tag: tag, codecError: lookup.TextComponentMalformed(tag)}
	if strings.TrimSpace(text[end:]) != "" {
		entry.trailingAt = end
	}
	entry.ok = entry.trailingAt == 0 && entry.codecError == "" && protocol.RawTextFits(tag)
	return entry
}

func checkSNBTComponent(text string) *ParseError {
	entry := cachedComponent(text)
	perr := entry.perr
	if perr != nil {
		if perr.Key == "" {
			return nil
		}
		return nbtParseError(perr, 0)
	}
	if entry.codecError != "" {
		return &ParseError{Key: componentInvalidKey, With: []string{entry.codecError}}
	}
	if entry.trailingAt != 0 {
		return &ParseError{Key: keyExpectedSeparator, Cursor: entry.trailingAt}
	}
	return nil
}

func componentText(tag nbt.Tag) (protocol.Text, bool) {
	if !registry.ComponentDecodes(tag) {
		return protocol.Text{}, false
	}
	return protocol.RawTextOf(tag)
}

func ComponentDecodes(tag nbt.Tag) bool {
	return registry.ComponentDecodes(tag)
}

type componentCacheKey struct {
	text   string
	lookup *registry.TagLookup
}

type parsedComponent struct {
	tag        nbt.Tag
	perr       *nbt.ParseError
	codecError string
	trailingAt int
	ok         bool
}

func (entry parsedComponent) invalid(text string, cursor int) *ParseError {
	message := text
	if entry.tag != nil && entry.trailingAt == 0 {
		message = entry.codecError
		if message == "" {
			message = nbt.Stringify(entry.tag)
		}
	}
	return &ParseError{Key: componentInvalidKey, With: []string{message}, Cursor: cursor}
}

const componentCacheMax = 1024

var (
	componentCache      sync.Map
	componentCacheMu    sync.Mutex
	componentCacheTags  *registry.TagLookup
	componentCacheCount int
)

func cachedComponent(text string) parsedComponent {
	key := componentCacheKey{text, registry.CurrentTagLookup()}
	if entry, ok := componentCache.Load(key); ok {
		return entry.(parsedComponent)
	}
	componentCacheMu.Lock()
	defer componentCacheMu.Unlock()
	key.lookup = registry.CurrentTagLookup()
	if entry, ok := componentCache.Load(key); ok {
		return entry.(parsedComponent)
	}
	if componentCacheTags != key.lookup || componentCacheCount == componentCacheMax {
		componentCache.Clear()
		componentCacheTags = key.lookup
		componentCacheCount = 0
	}
	entry := parseComponent(text, key.lookup)
	componentCache.Store(key, entry)
	componentCacheCount++
	return entry
}

func componentAfter(src Source, input string, skip int) (nbt.Tag, error) {
	tokens := Tokenize(input)
	if len(tokens) <= skip {
		return nil, ErrRefused
	}
	raw := input[tokens[skip].Start:]
	entry := cachedComponent(raw)
	perr := entry.perr
	if perr != nil && perr.Key != "" {
		with := make([]protocol.Text, len(perr.With))
		for i, w := range perr.With {
			with[i] = protocol.Text{Text: w}
		}
		return nil, refuse(src, perr.Key, with...)
	}
	if !entry.ok {
		return nil, entry.invalid(raw, tokens[skip].Start)
	}
	return entry.tag, nil
}

func resolveToText(src Source, scoreEntity Entity, tag nbt.Tag) (protocol.Text, string) {
	var key string
	r := resolver{view: src, scoreEntity: scoreEntity, refusal: &key}
	text, ok := protocol.RawTextOf(r.resolve(tag, 0))
	if !ok {
		return protocol.Text{}, key
	}
	return text, key
}

type resolver struct {
	view        Source
	scoreEntity Entity
	refusal     *string
}

func ResolveComponent(src Source, tag nbt.Tag) nbt.Tag {
	var key string
	r := resolver{view: src, scoreEntity: src.SelfEntity(), refusal: &key}
	resolved := r.resolve(tag, 0)
	if key != "" || !protocol.RawTextFits(resolved) {
		return tag
	}
	return resolved
}

func (r resolver) scoreChildren(c nbt.Compound) []nbt.Tag {
	score, _ := nbt.CompoundView(c["score"])
	name := stringField(score, "name")
	objective := stringField(score, "objective")
	holder := name
	if sel, end, err := parseSelectorWord(name, 0, true); err == nil && end >= len(name) {
		switch found := sel.findEntities(r.view); {
		case len(found) > 1:
			*r.refusal = keyTooManyEntities
			return nil
		case len(found) == 1:
			holder = scoreHolderName(found[0])
		}
	}
	if holder == "*" && r.scoreEntity != nil {
		holder = scoreHolderName(r.scoreEntity)
	}
	board := r.view.Scoreboard()
	s, ok := board.Score(holder, objective)
	if !ok {
		return nil
	}
	f := s.Format
	if f == nil {
		if o, ok := board.Objective(objective); ok {
			f = o.Format
		}
	}
	number := nbt.Compound{"text": nbt.String(strconv.Itoa(int(s.Value)))}
	switch {
	case f == nil:
	case f.Kind == scoreboard.FormatBlank:
		return nil
	case f.Kind == scoreboard.FormatStyled:
		maps.Copy(number, f.Style)
	case f.Kind == scoreboard.FormatFixed:
		return []nbt.Tag{f.Fixed}
	}
	return []nbt.Tag{number}
}

func (r resolver) resolve(tag nbt.Tag, depth int) nbt.Tag {
	if depth > resolveDepthLimit {
		return tag
	}
	switch v := tag.(type) {
	case *nbt.OrderedCompound:
		return r.resolveCompound(v.Entries(), depth)
	case nbt.List:
		items := make([]nbt.Tag, len(v.Items))
		for i, item := range v.Items {
			items[i] = r.resolve(nbt.ListElement(item), depth+1)
		}
		return nbt.NewList(items)
	case nbt.CompoundTag:
		compoundFields := v.Entries()
		return r.resolveCompound(compoundFields, depth)
	}
	return tag
}

func staticComponent(tag nbt.Tag, depth int) bool {
	if depth > resolveDepthLimit {
		return false
	}
	switch v := tag.(type) {
	case *nbt.OrderedCompound:
		return staticCompound(v.Entries(), depth)
	case nbt.CompoundTag:
		return staticCompound(v.Entries(), depth)
	case nbt.List:
		for _, item := range v.Items {
			if !staticComponent(nbt.ListElement(item), depth+1) {
				return false
			}
		}
	}
	return true
}

func staticCompound(c nbt.Compound, depth int) bool {
	switch protocol.ComponentContent(c) {
	case "score", "selector", "nbt":
		return false
	}
	for _, field := range []string{"with", "extra"} {
		if list, ok := c[field].(nbt.List); ok && !staticComponent(list, depth+1) {
			return false
		}
	}
	if fallback, ok := c["fallback"]; ok && !staticComponent(fallback, depth+1) {
		return false
	}
	if hover, ok := nbt.CompoundView(c["hover_event"]); ok && stringField(hover, "action") == "show_text" {
		return staticComponent(hover["value"], depth+1)
	}
	return true
}

var dynamicFields = []string{"type", "score", "selector", "nbt", "separator", "source", "block", "entity", "storage", "interpret", "plain"}

var styleFields = []string{"color", "shadow_color", "font", "bold", "italic", "underlined", "strikethrough", "obfuscated", "insertion", "click_event", "hover_event"}

func singlePart(part nbt.Tag) (nbt.Compound, bool) {
	switch v := part.(type) {
	case nbt.String:
		return nbt.Compound{"text": v}, true
	}
	if view, ok := nbt.CompoundView(part); ok {
		base := nbt.Compound{}
		maps.Copy(base, view)
		return base, true
	}
	return nil, false
}

func (r resolver) resolveCompound(c nbt.Compound, depth int) nbt.Tag {
	kind := protocol.ComponentContent(c)
	out := nbt.Compound{}
	maps.Copy(out, c)
	var children []nbt.Tag
	switch kind {
	case "translate":
		if with, ok := c["with"].(nbt.List); ok {
			items := make([]nbt.Tag, len(with.Items))
			for i, item := range with.Items {
				items[i] = r.resolve(nbt.ListElement(item), depth+1)
			}
			out["with"] = nbt.NewList(items)
		}
	case "score":
		children = r.scoreChildren(c)
	case "selector":
		children = r.selectorChildren(c, depth)
	case "nbt":
		children = r.nbtChildren(c, depth)
	}
	var extra []nbt.Tag
	single := false
	if kind == "score" || kind == "selector" || kind == "nbt" {
		for _, field := range dynamicFields {
			delete(out, field)
		}
		out["text"] = nbt.String("")
		if len(children) == 1 {
			if base, ok := singlePart(children[0]); ok {
				for _, field := range styleFields {
					if v, has := c[field]; has {
						base[field] = v
					}
				}
				out, single = base, true
				if own, ok := base["extra"].(nbt.List); ok {
					for _, item := range own.Items {
						extra = append(extra, nbt.ListElement(item))
					}
				}
				children = nil
			}
		}
	}
	extra = append(extra, children...)
	if siblings, ok := c["extra"].(nbt.List); ok {
		for _, item := range siblings.Items {
			extra = append(extra, r.resolve(nbt.ListElement(item), depth+1))
		}
	}
	if len(extra) > 0 {
		out["extra"] = nbt.NewList(extra)
	} else {
		delete(out, "extra")
	}
	if text, ok := out["text"].(nbt.String); ok && single && len(out) == 1 {
		return text
	}
	if fallback, ok := c["fallback"]; ok {
		out["fallback"] = r.resolve(fallback, depth+1)
	}
	if hover, ok := nbt.CompoundView(c["hover_event"]); ok && stringField(hover, "action") == "show_text" {
		resolved := nbt.Compound{}
		maps.Copy(resolved, hover)
		resolved["value"] = r.resolve(hover["value"], depth+1)
		out["hover_event"] = resolved
	}
	return out
}

func stringField(c nbt.Compound, name string) string {
	s, _ := c[name].(nbt.String)
	return string(s)
}

func joined(parts []nbt.Tag, separator nbt.Tag) []nbt.Tag {
	if len(parts) < 2 {
		return parts
	}
	out := make([]nbt.Tag, 0, 2*len(parts)-1)
	for i, part := range parts {
		if i > 0 {
			out = append(out, separator)
		}
		out = append(out, part)
	}
	return out
}

func (r resolver) selectorChildren(c nbt.Compound, depth int) []nbt.Tag {
	sel, _, err := parseSelectorWord(stringField(c, "selector"), 0, true)
	if err != nil {
		return nil
	}
	separator := nbt.Tag(nbt.Compound{"text": nbt.String(", "), "color": nbt.String("gray")})
	if custom, ok := c["separator"]; ok {
		separator = r.resolve(custom, depth+1)
	}
	var names []nbt.Tag
	for _, entity := range sel.findEntities(r.view) {
		names = append(names, protocol.TextTag(entity.DisplayName()))
	}
	return joined(names, separator)
}

func (r resolver) nbtChildren(c nbt.Compound, depth int) []nbt.Tag {
	source, _ := registry.TextComponentNBTSource(c)
	if source == "" {
		return nil
	}
	path, err := parseNBTPath(stringField(c, "nbt"))
	if err != nil {
		return nil
	}
	var tagLists [][]nbt.Tag
	add := func(data nbt.CompoundTag, live bool) {
		tags, perr := path.get(data)
		if perr != nil {
			return
		}
		if live {
			tags = slices.Clone(tags)
			for i, tag := range tags {
				tags[i] = nbt.Snapshot(tag)
			}
		}
		tagLists = append(tagLists, tags)
	}
	switch source {
	case "block":
		words := strings.Fields(stringField(c, "block"))
		if len(words) != 3 {
			return nil
		}
		x, y, z, ok := resolveBlockPos(r.view, words)
		if !ok || !r.view.BlockLoaded(x, y, z) {
			return nil
		}
		if data, has := r.view.BlockEntityTagAt(x, y, z); has {
			add(data, false)
		}
	case "entity":
		sel, _, err := parseSelectorWord(stringField(c, "entity"), 0, true)
		if err != nil {
			return nil
		}
		for _, entity := range sel.findEntities(r.view) {
			if tagged, ok := entity.(DataTarget); ok {
				if data, ok := tagged.DataTag(); ok {
					add(data, false)
				}
			}
		}
	case "storage":
		name, _, _ := readIdentifier(stringField(c, "storage"))
		r.view.ReadCommandStorage(name, func(storage nbt.CompoundTag) { add(storage, true) })
	}
	interpret := protocol.FlagOn(c["interpret"])
	plain := protocol.FlagOn(c["plain"])
	var found []nbt.Tag
	for _, tags := range tagLists {
		for _, tag := range tags {
			switch {
			case interpret:
				if _, ok := componentText(tag); ok {
					found = append(found, r.resolve(tag, depth+1))
				}
			default:
				found = append(found, protocol.TextTag(PrettyNBTText(tag, !plain)))
			}
		}
	}
	separator := nbt.Tag(nbt.String(", "))
	if custom, ok := c["separator"]; ok {
		separator = r.resolve(custom, depth+1)
	}
	return joined(found, separator)
}
