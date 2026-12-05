package command

import (
	"slices"
	"strconv"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

var Setblock = Command{
	Name:  "setblock",
	Level: PermLevelGamemasters,
	Build: setblockNode,
	Run:   runSetblock,
}

const (
	setblockSuccessKey = "commands.setblock.success"
	setblockFailedKey  = "commands.setblock.failed"
)

const airState uint16 = 0

func setblockNode() *Node {
	posArg := &Node{
		Type:   NodeArgument,
		Name:   "pos",
		Parser: ParserBlockPos,
	}
	blockArg := &Node{
		Type:       NodeArgument,
		Name:       "block",
		Executable: true,
		Parser:     ParserBlockState,
		Suggests:   AskServerSuggestion,
		Completions: func(ctx any, partial string) (int, []string) {
			return blockNameCompletions(partial)
		},
		IntegerMatches: blockNameIntegers,
	}
	for _, mode := range []string{"destroy", "keep", "replace", "strict"} {
		blockArg.Children = append(blockArg.Children, &Node{
			Type:       NodeLiteral,
			Name:       mode,
			Executable: true,
		})
	}
	posArg.Children = []*Node{blockArg}
	return &Node{
		Type:     NodeLiteral,
		Name:     "setblock",
		Required: PermLevelGamemasters,
		Children: []*Node{posArg},
	}
}

func blockNameIntegers(partial string) []string {
	if strings.Contains(partial, "[") {
		return blockPropertyIntegers(partial, false)
	}
	return nil
}

func blockPredicateIntegers(partial string) []string {
	if strings.Contains(partial, "[") {
		return blockPropertyIntegers(partial, true)
	}
	return nil
}

func blockNameCompletions(partial string) (int, []string) {
	if strings.Contains(partial, "[") {
		return blockPropertyCompletions(partial, false)
	}
	if next, complete := afterBlockID(partial); complete {
		return len(partial), next
	}
	return 0, ResourceSuggestions(partial, registry.BlockNames...)
}

func afterBlockID(partial string) (next []string, complete bool) {
	name := withMinecraftNamespace(partial)
	if !slices.Contains(registry.BlockNames, name) {
		return nil, false
	}
	return openingsFor(name), true
}

func afterBlockTag(partial string) (next []string, complete bool) {
	id, ok := strings.CutPrefix(partial, "#")
	if !ok {
		return nil, false
	}
	members, ok := registry.BlockTagMembers(withMinecraftNamespace(id))
	if !ok {
		return nil, false
	}
	var props, nbt bool
	for _, m := range members {
		props = props || len(registry.BlockPropertyNames(m)) > 0
		_, entity := registry.BlockEntityTypes[m]
		nbt = nbt || entity
	}
	if props {
		next = append(next, "[")
	}
	if nbt {
		next = append(next, "{")
	}
	return next, true
}

func openingsFor(name string) []string {
	var next []string
	if len(registry.BlockPropertyNames(name)) > 0 {
		next = append(next, "[")
	}
	if _, ok := registry.BlockEntityTypes[name]; ok {
		next = append(next, "{")
	}
	return next
}

func blockPredicateCompletions(partial string) (int, []string) {
	if strings.Contains(partial, "[") {
		return blockPropertyCompletions(partial, true)
	}
	tags := registry.BlockTagNames()
	if next, complete := afterBlockID(partial); complete {
		return len(partial), next
	}
	if next, complete := afterBlockTag(partial); complete {
		return len(partial), next
	}
	options := ResourceSuggestions(partial, registry.BlockNames...)
	return 0, append(options, prefixedResourceSuggestions("#", partial, tags...)...)
}

func runSetblock(src Source, input string, args []string) error {
	if len(args) < 4 {
		src.Debug("incomplete setblock command")
		return nil
	}
	px, py, pz, ok := resolveBlockPos(src, args[:3])
	if !ok {
		src.Debug("setblock position did not parse", "args", args[:3])
		return nil
	}

	span := blockSpanCount(args[3:])
	block := wordsIn(input, args, 3, span)
	state, defined, tag, fail := parseBlockStateDefined(block)
	if fail != nil {
		src.Debug("setblock block did not parse", "block", block)
		return blockParseError(input, args[3], fail)
	}
	dropInvalidBlockStates(tag, world.BlockStateNBTKeys, false)
	// Deliberately unlike vanilla, an unloaded chunk inside the world is loaded and set.
	if !src.InWorldBounds(px, py, pz) {
		return refuse(src, loadedBlockPosRefusal(src, px, py, pz))
	}

	var strict, destroy bool
	if mode := 3 + span; len(args) > mode {
		switch args[mode] {
		case "keep":
			if src.BlockAt(px, py, pz) != airState {
				return refuse(src, setblockFailedKey)
			}
		case "destroy":
			destroy = true
		case "strict":
			strict = true
		}
	}

	if !src.SetBlockTagged(px, py, pz, state, defined, tag, strict, destroy) {
		return refuse(src, setblockFailedKey)
	}
	src.Debug("block set", "x", px, "y", py, "z", pz, "by", src.Name())
	return feedbackToAdmins(src, setblockSuccessKey,
		blockCoord(px), blockCoord(py), blockCoord(pz))
}

func readBlockStateWord(word string) (name string, overrides map[string]string, tag nbt.Compound, err *ParseError) {
	n := identifierPrefix(word)
	id, ok := parseIdentifier(word[:n])
	if !ok {
		return "", nil, nil, &ParseError{Key: keyIDInvalid, Cursor: 0}
	}
	if _, known := registry.FindState(id, nil); !known {
		return "", nil, nil, &ParseError{Key: keyBlockIDInvalid, With: []string{id}, Cursor: 0}
	}
	pos := n
	if pos < len(word) && word[pos] == '[' {
		overrides, pos, err = readBlockProperties(word, pos, id)
		if err != nil {
			return "", nil, nil, err
		}
	}
	tag, err = readBlockEntityTagSuffix(word, pos)
	if err != nil {
		return "", nil, nil, err
	}
	return id, overrides, tag, nil
}

func readBlockEntityTagSuffix(word string, pos int) (nbt.Compound, *ParseError) {
	if pos >= len(word) {
		return nil, nil
	}
	if word[pos] != '{' {
		return nil, &ParseError{Key: keyExpectedSeparator, Cursor: pos}
	}
	parsed, perr := nbt.ParseOrderedSNBT(word[pos:])
	if perr != nil {
		return nil, nbtParseError(perr.(*nbt.ParseError), pos)
	}
	if parsed.Entries() == nil {
		return nbt.Compound{}, nil
	}
	return parsed.Entries(), nil
}

func readBlockProperties(text string, open int, block string) (map[string]string, int, *ParseError) {
	overrides := map[string]string{}
	pos := skipSpace(text, open+1)
	for {
		if pos >= len(text) {
			return nil, 0, &ParseError{Key: keyBlockPropertyUnclosed, Cursor: len(text)}
		}
		if text[pos] == ']' {
			return overrides, pos + 1, nil
		}
		pos = skipSpace(text, pos)
		nameStart := pos
		prop, n, err := readStringValue(text[pos:])
		if err != nil {
			err.Cursor += pos
			return nil, 0, err
		}
		pos = skipSpace(text, pos+n)
		values, known := registry.BlockPropertyValues(block, prop)
		if !known {
			return nil, 0, &ParseError{
				Key:    keyBlockPropertyUnknown,
				With:   []string{block, prop},
				Cursor: nameStart,
			}
		}
		if _, duplicate := overrides[prop]; duplicate {
			return nil, 0, &ParseError{
				Key:    keyBlockPropertyDuplicate,
				With:   []string{prop, block},
				Cursor: nameStart,
			}
		}
		if pos >= len(text) || text[pos] != '=' {
			return nil, 0, &ParseError{
				Key:    keyBlockPropertyNoValue,
				With:   []string{prop, block},
				Cursor: pos,
			}
		}
		valueStart := skipSpace(text, pos+1)
		value, valueLen, err := readStringValue(text[valueStart:])
		if err != nil {
			err.Cursor += valueStart
			return nil, 0, err
		}
		pos = skipSpace(text, valueStart+valueLen)
		if !values[value] {
			if parsed, convErr := strconv.Atoi(value); convErr == nil && values[strconv.Itoa(parsed)] {
				value = strconv.Itoa(parsed)
			}
		}
		if !values[value] {
			return nil, 0, &ParseError{
				Key:    keyBlockPropertyInvalid,
				With:   []string{block, value, prop},
				Cursor: valueStart,
			}
		}
		overrides[prop] = value
		if pos >= len(text) {
			return nil, 0, &ParseError{Key: keyBlockPropertyUnclosed, Cursor: len(text)}
		}
		if text[pos] == ',' {
			pos++
			continue
		}
		if text[pos] == ']' {
			return overrides, pos + 1, nil
		}
		return nil, 0, &ParseError{Key: keyBlockPropertyUnclosed, Cursor: pos}
	}
}

const tagPredicateBlock = "minecraft:"

func readVagueBlockProperties(text string, open int) (map[string]string, int, *ParseError) {
	overrides := map[string]string{}
	pos := skipSpace(text, open+1)
	for {
		if pos >= len(text) {
			return nil, 0, &ParseError{Key: keyBlockPropertyUnclosed, Cursor: len(text)}
		}
		if text[pos] == ']' {
			return overrides, pos + 1, nil
		}
		pos = skipSpace(text, pos)
		nameStart := pos
		prop, n, err := readStringValue(text[pos:])
		if err != nil {
			err.Cursor += pos
			return nil, 0, err
		}
		pos = skipSpace(text, pos+n)
		if _, duplicate := overrides[prop]; duplicate {
			return nil, 0, &ParseError{
				Key:    keyBlockPropertyDuplicate,
				With:   []string{prop, tagPredicateBlock},
				Cursor: nameStart,
			}
		}
		if pos >= len(text) || text[pos] != '=' {
			return nil, 0, &ParseError{
				Key:    keyBlockPropertyNoValue,
				With:   []string{prop, tagPredicateBlock},
				Cursor: nameStart,
			}
		}
		valueStart := skipSpace(text, pos+1)
		value, valueLen, err := readStringValue(text[valueStart:])
		if err != nil {
			err.Cursor += valueStart
			return nil, 0, err
		}
		pos = skipSpace(text, valueStart+valueLen)
		overrides[prop] = value
		if pos >= len(text) {
			return nil, 0, &ParseError{Key: keyBlockPropertyUnclosed, Cursor: valueStart}
		}
		if text[pos] == ',' {
			pos++
			continue
		}
		if text[pos] == ']' {
			return overrides, pos + 1, nil
		}
		return nil, 0, &ParseError{Key: keyBlockPropertyUnclosed, Cursor: pos}
	}
}

func parseBlockState(word string) (uint16, nbt.Compound, *ParseError) {
	state, _, tag, fail := parseBlockStateDefined(word)
	return state, tag, fail
}

func parseBlockStateDefined(word string) (uint16, map[string]string, nbt.Compound, *ParseError) {
	name, overrides, tag, fail := readBlockStateWord(word)
	if fail != nil {
		return 0, nil, nil, fail
	}
	state, _ := registry.FindState(name, overrides)
	return state, overrides, tag, nil
}

func nbtParseError(pe *nbt.ParseError, base int) *ParseError {
	key := pe.Key
	if key == nbt.ErrTrailing {
		key = keyExpectedSeparator
	}
	return &ParseError{Key: key, With: pe.With, Cursor: base + pe.Offset}
}

func blockParseError(input, firstWord string, fail *ParseError) *ParseError {
	if start := blockWordStart(input, firstWord); start >= 0 {
		fail.Cursor += start
	}
	return fail
}

func parseBlockStateArgument(tokens []Token) *ParseError {
	span := joinSelector(tokens)
	if strings.HasPrefix(span.text, "#") {
		return &ParseError{Key: keyBlockTagDisallowed, Cursor: span.absolute(0)}
	}
	_, _, _, err := readBlockStateWord(span.text)
	if err != nil {
		err.Cursor = span.absolute(err.Cursor)
	}
	return err
}

type blockPredicate struct {
	name  string
	isTag bool
	props map[string]string
	nbt   nbt.Compound
}

func parseBlockPredicate(word string) (blockPredicate, bool) {
	if strings.HasPrefix(word, "#") {
		rest := word[1:]
		id, n, idOK := readIdentifier(rest)
		if !idOK {
			return blockPredicate{}, false
		}
		overrides := map[string]string{}
		if n < len(rest) && rest[n] == '[' {
			parsed, end, err := readVagueBlockProperties(rest, n)
			if err != nil {
				return blockPredicate{}, false
			}
			overrides, n = parsed, end
		}
		tag, err := readBlockEntityTagSuffix(rest, n)
		if err != nil {
			return blockPredicate{}, false
		}
		return blockPredicate{name: id, isTag: true, props: overrides, nbt: tag}, true
	}
	name, overrides, blockEntity, err := readBlockStateWord(word)
	if err != nil {
		return blockPredicate{}, false
	}
	return blockPredicate{name: name, props: overrides, nbt: blockEntity}, true
}

func (p blockPredicate) matches(src Source, x, y, z int32, state uint16) bool {
	if p.isTag {
		if !blockFilterTagMatches(p.name, p.props, state) {
			return false
		}
	} else if !blockFilterMatches(p.name, p.props, state) {
		return false
	}
	if p.nbt == nil {
		return true
	}
	actual, has := src.BlockEntityTagAt(x, y, z)
	return has && nbt.Matches(p.nbt, actual)
}

func parseBlockPredicateArgument(tokens []Token) *ParseError {
	span := joinSelector(tokens)
	if strings.HasPrefix(span.text, "#") {
		id, n, ok := readIdentifier(span.text[1:])
		if !ok {
			return nil
		}
		if _, known := registry.BlockTagMembers(id); !known {
			return &ParseError{Key: keyBlockTagUnknown, With: []string{id}, Cursor: span.absolute(0)}
		}
		pos := 1 + n
		if pos < len(span.text) && span.text[pos] == '[' {
			_, end, err := readVagueBlockProperties(span.text, pos)
			if err != nil {
				err.Cursor = span.absolute(err.Cursor)
				return err
			}
			pos = end
		}
		if pos < len(span.text) && span.text[pos] == '{' {
			if _, err := readBlockEntityTagSuffix(span.text, pos); err != nil {
				err.Cursor = span.absolute(err.Cursor)
				return err
			}
		}
		return nil
	}
	_, _, _, err := readBlockStateWord(span.text)
	if err != nil {
		err.Cursor = span.absolute(err.Cursor)
	}
	return err
}

func blockCoord(v int32) protocol.Text {
	n := int64(v)
	return protocol.Text{Number: &n}
}
