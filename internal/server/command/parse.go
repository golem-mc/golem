package command

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/golem-mc/golem/internal/commandsyntax"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type Token struct {
	Text  string
	Start int
	Gap   string
}

var lineTokens sync.Map

func Tokenize(input string) []Token {
	if t, ok := lineTokens.Load(input); ok {
		return t.([]Token)
	}
	if t, ok := cachedTokens.Load(input); ok {
		return t.([]Token)
	}
	return tokenize(input)
}

const maxCachedTokenLines = 4096

var (
	cachedTokens     sync.Map
	cachedTokenCount atomic.Int32
)

func CacheLineTokens(line string) {
	if _, ok := cachedTokens.Load(line); ok {
		return
	}
	if cachedTokenCount.Load() > maxCachedTokenLines {
		cachedTokens.Clear()
		cachedTokenCount.Store(0)
	}
	walkRunTails(line, tokenize(line), func(l string, t []Token) {
		if _, loaded := cachedTokens.LoadOrStore(l, slices.Clip(t)); !loaded {
			cachedTokenCount.Add(1)
		}
	})
}

func walkRunTails(line string, tokens []Token, store func(string, []Token)) {
	store(line, tokens)
	for i, t := range tokens[:max(len(tokens)-1, 0)] {
		if t.Text == "run" {
			tail := line[tokens[i+1].Start:]
			walkRunTails(tail, tokenize(tail), store)
		}
	}
}

func tokenize(input string) []Token {
	var tokens []Token
	start, prevEnd := -1, 0
	add := func(end int) {
		tokens = append(tokens, Token{Text: input[start:end], Start: start, Gap: input[prevEnd:start]})
		prevEnd = end
		start = -1
	}
	for i, r := range input {
		if unicode.IsSpace(r) {
			if start >= 0 {
				add(i)
			}
		} else if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		add(len(input))
	}
	return tokens
}

func TokenEnd(tokens []Token) int {
	last := tokens[len(tokens)-1]
	return last.Start + len(last.Text)
}

func TrailingCursor(input string, tokens []Token) int {
	end := TokenEnd(tokens)
	if len(input) > end+1 {
		return end + 1
	}
	return end
}

type Failure struct {
	At             int
	UnknownCommand bool
	Trailing       bool
	Err            *ParseError
}

func Match(node *Node, input string, tokens []Token, allowSelectors bool) (*Node, *Failure) {
	path, fail := MatchPath(node, input, tokens, allowSelectors)
	if path != nil {
		return path[len(path)-1], fail
	}
	return nil, fail
}

func MatchPath(node *Node, input string, tokens []Token, allowSelectors bool) ([]*Node, *Failure) {
	path, _, fail := matchPath(node, input, tokens, allowSelectors)
	return path, fail
}

type MessageArgumentRange struct {
	Name       string
	Start, End int
}

func MatchPathArguments(node *Node, input string, tokens []Token, allowSelectors bool) ([]*Node, []MessageArgumentRange, *Failure) {
	path, steps, fail := matchPath(node, input, tokens, allowSelectors)
	return path, steps.messageArguments(nil), fail
}

func SignableArguments(node *Node, input string, tokens []Token, allowSelectors bool) ([]MessageArgumentRange, *Failure) {
	_, steps, fail := matchPath(node, input, tokens, allowSelectors)
	return steps.messageArguments(node), fail
}

func matchPath(node *Node, input string, tokens []Token, allowSelectors bool) ([]*Node, *pathStep, *Failure) {
	won := walkNode(node, input, tokens, 0, allowSelectors, nil)
	finish := func(path []*Node, fail *Failure) ([]*Node, *pathStep, *Failure) {
		return path, won.path, fail
	}
	if won.idx == len(tokens) {
		if len(won.errs) == 1 {
			return finish(nil, &Failure{At: won.idx, Err: won.errs[0]})
		}
		path := won.path.nodes()
		hopped := won.node.Redirect != nil
		for !won.node.Executable && won.node.Redirect != nil && won.node.RedirectName == "" {
			won.node = won.node.Redirect
			hopped = true
			path[len(path)-1] = won.node
		}
		trailing := len(tokens) > 0 && TokenEnd(tokens) < len(input)
		if won.node.Executable && (!trailing || won.readsRest) {
			return finish(path, &Failure{})
		}
		if !trailing || (hopped && len(input)-TokenEnd(tokens) == 1) {
			return finish(nil, &Failure{At: won.idx, UnknownCommand: true})
		}
		return finish(nil, &Failure{At: won.idx, Trailing: true})
	}
	if len(won.errs) == 1 {
		return finish(nil, &Failure{At: won.idx, Err: won.errs[0]})
	}
	if won.idx == 0 {
		return finish(nil, &Failure{At: 0, UnknownCommand: true})
	}
	if token, cursor := tokens[won.idx], argumentStart(tokens[won.idx]); cursor < token.Start {
		return finish(nil, &Failure{At: won.idx, Err: &ParseError{
			Key: keyUnknownArgument, Cursor: cursor,
		}})
	}
	return finish(nil, &Failure{At: won.idx})
}

type attempt struct {
	node      *Node
	idx       int
	errs      []*ParseError
	path      *pathStep
	readsRest bool
}

type pathStep struct {
	node         *Node
	readNode     *Node
	prev         *pathStep
	message      MessageArgumentRange
	redirectFrom *Node
}

func (s *pathStep) messageArguments(stopAt *Node) []MessageArgumentRange {
	var arguments []MessageArgumentRange
	for at := s; at != nil; at = at.prev {
		if at.node == stopAt {
			arguments = nil
		}
		if at.message.Name != "" {
			arguments = append(arguments, at.message)
		}
	}
	slices.Reverse(arguments)
	return arguments
}

func (s *pathStep) nodes() []*Node {
	n := 0
	for at := s; at != nil; at = at.prev {
		n++
	}
	if n == 0 {
		return nil
	}
	path := make([]*Node, n)
	for at := s; at != nil; at = at.prev {
		n--
		path[n] = at.node
	}
	return path
}

func (s *pathStep) argumentNodes() []*Node {
	path := s.nodes()
	i := len(path) - 1
	for at := s; at != nil; at = at.prev {
		if at.readNode != nil {
			path[i] = at.readNode
		}
		i--
	}
	return path
}

func walkNode(node *Node, input string, tokens []Token, idx int, allowSelectors bool, path *pathStep) attempt {
	remaining := tokens[idx:]
	if len(remaining) == 0 {
		if idx == 0 {
			return attempt{node: node, idx: idx, path: path}
		}
		end := TokenEnd(tokens)
		if len(input)-end <= 1 || input[end] != ' ' {
			return attempt{node: node, idx: idx, path: path}
		}
		if node.Redirect == nil {
			for _, child := range node.Children {
				if child.Type != NodeArgument || child.Parser != ParserMessage || !child.Greedy {
					continue
				}
				start := end + 1
				if err := checkMessageLength(input[start:]); err != nil {
					return attempt{node: node, idx: idx, path: path, errs: []*ParseError{err}}
				}
				step := &pathStep{node: child, prev: path,
					message: MessageArgumentRange{Name: child.Name, Start: start, End: len(input)}}
				return attempt{node: child, idx: idx, path: step, readsRest: true}
			}
		}
		remaining = []Token{{Start: len(input), Gap: input[end:]}}
	}
	if node.Redirect != nil {
		redirectFrom := node
		for node.Redirect != nil {
			node = node.Redirect
		}
		if path != nil {
			readNode := path.node
			if path.readNode != nil {
				readNode = path.readNode
			}
			path = &pathStep{node: node, readNode: readNode, prev: path.prev, message: path.message, redirectFrom: redirectFrom}
		}
	}

	token := remaining[0]
	start := token.Start
	if idx > 0 {
		start = argumentStart(token)
	}
	wordEnd := token.Start + len(token.Text)
	if start == token.Start && (wordEnd == len(input) || input[wordEnd] == ' ') {
		if child := FindLiteralChild(node, token.Text); child != nil {
			return walkNode(child, input, tokens, idx+1, allowSelectors, &pathStep{node: child, prev: path})
		}
	}

	var pots []attempt
	var errs []*ParseError
	for _, child := range node.Children {
		if child.Type != NodeArgument {
			continue
		}
		args := remaining
		acceptsLeadingSpace := child.Greedy || child.Nbt || child.NbtValue
		gapOnly := start < token.Start && (idx == len(tokens) || !acceptsLeadingSpace)
		if gapOnly {
			gap := input[start:token.Start]
			switch child.Parser {
			case ParserString, ParserResourceLoc, ParserResourceKey, ParserGamemode, ParserObjective:
				if gap[0] == ' ' {
					gap = ""
				}
			}
			args = []Token{{Text: gap, Start: start}}
		}
		args = args[:min(ArgumentArity(child, args), len(args))]
		switch child.Parser {
		case ParserVec3, ParserVec2, ParserBlockPos, ParserRotation, ParserColumnPos:
			if err := parseCoordinateArgument(child.Parser, args); err != nil {
				errs = append(errs, err)
				continue
			}
		case ParserInteger:
			if err := parseIntegerArgument(args, child.Int); err != nil {
				errs = append(errs, err)
				continue
			}
		case ParserFloat:
			if err := parseFloatArgument(args, child.Float); err != nil {
				errs = append(errs, err)
				continue
			}
		case ParserBool:
			if err := parseBoolArgument(args); err != nil {
				errs = append(errs, err)
				continue
			}
		case ParserTime:
			if err := parseTimeArgument(args[0]); err != nil {
				errs = append(errs, err)
				continue
			}
		case ParserResourceLoc, ParserResourceKey:
			if err := parseResourceLocArgument(args[0]); err != nil {
				errs = append(errs, err)
				continue
			}
		case ParserItemStack:
			if err := parseItemStackArgument(args); err != nil {
				errs = append(errs, err)
				continue
			}
		case ParserItemPred:
			if _, err := parseItemPredicateArgument(args); err != nil {
				errs = append(errs, err)
				continue
			}
		case ParserBlockState:
			if err := parseBlockStateArgument(args); err != nil {
				errs = append(errs, err)
				continue
			}
		case ParserBlockPredicate:
			if err := parseBlockPredicateArgument(args); err != nil {
				errs = append(errs, err)
				continue
			}
		case ParserParticle:
			if err := parseParticleArgument(args); err != nil {
				errs = append(errs, err)
				continue
			}
		case ParserMessage:
			if err := parseMessageArgument(input, args, allowSelectors); err != nil {
				errs = append(errs, err)
				continue
			}
		case ParserGamemode:
			if err := parseGameModeArgument(args[0]); err != nil {
				errs = append(errs, err)
				continue
			}
		case ParserObjective:
			if err := parseWordArgument(args[0]); err != nil {
				errs = append(errs, err)
				continue
			}
		case ParserString:
			if child.Quotable {
				if err := parseQuotablePhraseArgument(args); err != nil {
					errs = append(errs, err)
					continue
				}
			} else if !child.Greedy {
				if err := parseWordArgument(args[0]); err != nil {
					errs = append(errs, err)
					continue
				}
			}
		}
		if child.EntityArg != nil {
			if err := parseEntityArgument(child, args, allowSelectors); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		if child.Selector != nil {
			if err := parseSelectorArgument(child, args, allowSelectors); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		if child.Check != nil {
			word := args[0].Text
			if child.Parser == ParserNbtPath || child.Parser == ParserComponent || child.Parser == ParserLootModifier || child.Parser == ParserSlotSource || child.Parser == ParserLootPredicate || child.Parser == ParserLootTable || child.Parser == ParserContextIntProvider || child.Parser == ParserContextFloatProvider || child.Parser == ParserDialog || child.Parser == ParserFeature {
				last := args[len(args)-1]
				word = input[args[0].Start : last.Start+len(last.Text)]
			}
			if err := child.Check(word); err != nil {
				err.Cursor += args[0].Start
				errs = append(errs, err)
				continue
			}
		}
		if child.Resource != nil {
			if err := parseResourceArgument(child, args[0]); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		if child.Nbt {
			if err := parseNbtArgument(args); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		if child.NbtValue {
			if err := parseNbtTagArgument(args, false); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		if gapOnly {
			pots = append(pots, attempt{node: node, idx: idx, path: path})
			continue
		}
		readEnd := TokenEnd(args)
		readsRest := child.Greedy && (child.Parser == ParserMessage || child.Parser == ParserString)
		if !readsRest && readEnd < len(input) && input[readEnd] != ' ' {
			errs = append(errs, &ParseError{Key: keyExpectedSeparator, Cursor: readEnd})
			continue
		}
		step := &pathStep{node: child, prev: path}
		if child.Parser == ParserMessage {
			argumentEnd := readEnd
			if readsRest {
				argumentEnd = len(input)
			}
			step.message = MessageArgumentRange{Name: child.Name, Start: start, End: argumentEnd}
		}
		end := idx + len(args)
		pot := walkNode(child, input, tokens, end, allowSelectors, step)
		if end == len(tokens) {
			pot.readsRest = readsRest
		}
		pots = append(pots, pot)
	}
	if len(pots) > 0 {
		sort.SliceStable(pots, func(i, j int) bool {
			a, b := pots[i].idx == len(tokens), pots[j].idx == len(tokens)
			if a != b {
				return a
			}
			return len(pots[i].errs) == 0 && len(pots[j].errs) != 0
		})
		return pots[0]
	}
	return attempt{node: node, idx: idx, errs: errs, path: path}
}

func parseEntityArgument(node *Node, tokens []Token, allowSelectors bool) *ParseError {
	arg := node.EntityArg
	if arg.Profile && !strings.HasPrefix(tokens[0].Text, "@") {
		return nil
	}
	span := joinSelector(tokens)
	sel, end, err := parseSelectorWord(span.text, tokens[0].Start, allowSelectors)
	if err != nil {
		return err
	}
	if arg.Single && sel.MaxResults > 1 {
		key := keyTooManyEntities
		if arg.PlayersOnly {
			key = keyTooManyPlayers
		}
		return &ParseError{Key: key, Cursor: 0}
	}
	if arg.PlayersOnly && sel.IncludesEntities {
		if !arg.Profile && sel.CurrentEntity {
			return nil
		}
		if arg.Profile {
			return &ParseError{Key: keyOnlyPlayers, Cursor: span.absolute(end - 1)}
		}
		return &ParseError{Key: keyOnlyPlayers, Cursor: 0}
	}
	return nil
}

func parseMessageArgument(input string, tokens []Token, allowSelectors bool) *ParseError {
	if err := checkMessageLength(input[argumentStart(tokens[0]):]); err != nil {
		return err
	}
	if !allowSelectors {
		return nil
	}
	span := joinSelector(tokens)
	for at := 0; at < len(span.text); {
		if span.text[at] != '@' {
			at++
			continue
		}
		_, n, err := parseSelectorWord(span.text[at:], span.absolute(at), true)
		if err != nil {
			if err.Key != keySelectorMissing && err.Key != keySelectorUnknown {
				return err
			}
			at++
			continue
		}
		at += n
	}
	return nil
}

func argumentStart(token Token) int {
	if len(token.Gap) > 0 {
		return token.Start - len(token.Gap) + 1
	}
	return token.Start
}

func checkMessageLength(message string) *ParseError {
	if remaining := utf16Length(message); remaining > maxMessageLength {
		return &ParseError{
			Key:       keyMessageTooLong,
			With:      []string{strconv.Itoa(remaining), strconv.Itoa(maxMessageLength)},
			NoContext: true,
		}
	}
	return nil
}

func utf16Length(s string) int {
	units := 0
	for _, r := range s {
		units++
		if r > 0xFFFF {
			units++
		}
	}
	return units
}

func parseSelectorArgument(node *Node, tokens []Token, allowSelectors bool) *ParseError {
	if !strings.HasPrefix(tokens[0].Text, "@") {
		return nil
	}
	span := joinSelector(tokens)
	sel, end, err := parseSelectorWord(span.text, tokens[0].Start, allowSelectors)
	if err != nil {
		return err
	}
	if node.Selector.Single && sel.MaxResults > 1 {
		return &ParseError{Key: keyTooManyEntities, Cursor: span.absolute(end-1) + 1}
	}
	return nil
}

func parseResourceArgument(node *Node, token Token) *ParseError {
	name, n, ok := readIdentifier(token.Text)
	if !ok {
		return &ParseError{Key: keyIDInvalid, Cursor: token.Start}
	}
	if !resourceExists(node.Resource.Registry, name) {
		return &ParseError{
			Key:    resourceNotFoundKey,
			With:   []string{name, node.Resource.Registry},
			Cursor: token.Start + n,
		}
	}
	if n < len(token.Text) {
		return &ParseError{Key: keyExpectedSeparator, Cursor: token.Start + n}
	}
	return nil
}

func resourceExists(registryName, entry string) bool {
	if registryName == entityTypeRegistry {
		_, ok := registry.EntityTypeID(entry)
		return ok
	}
	if registryName == attributeRegistry {
		_, ok := registry.AttributeByName(entry)
		return ok
	}
	if registryName == mobEffectRegistry {
		_, ok := registry.MobEffectID(entry)
		return ok
	}
	r, ok := registry.Get(registryName)
	return ok && r.ID(entry) >= 0
}

func parseBoolArgument(tokens []Token) *ParseError {
	span := joinSelector(tokens)
	value, n, err := readStringValue(span.text)
	if err != nil {
		err.Cursor = span.absolute(err.Cursor)
		return err
	}
	if value == "" {
		return &ParseError{Key: keyBoolExpected, Cursor: span.absolute(n)}
	}
	if value != "true" && value != "false" {
		return &ParseError{Key: keyBoolInvalid, With: []string{value}, Cursor: tokens[0].Start}
	}
	if n < len(span.text) {
		return &ParseError{Key: keyExpectedSeparator, Cursor: span.absolute(n)}
	}
	return nil
}

func readStringValue(word string) (value string, n int, err *ParseError) {
	if word == "" {
		return "", 0, nil
	}
	if q := word[0]; q == '"' || q == '\'' {
		n = 1
		var out []byte
		for n < len(word) {
			c := word[n]
			n++
			if c == '\\' {
				if n == len(word) {
					break
				}
				e := word[n]
				if e != q && e != '\\' {
					return "", n, &ParseError{Key: keyQuoteEscape, With: []string{string(e)}, Cursor: n}
				}
				out = append(out, e)
				n++
				continue
			}
			if c == q {
				return string(out), n, nil
			}
			out = append(out, c)
		}
		return "", n, &ParseError{Key: keyQuoteExpectedEnd, Cursor: n}
	}
	value = unquotedPrefix(word)
	return value, len(value), nil
}

func boolArgValue(words []string) (string, bool) {
	value, _, err := readStringValue(strings.Join(words, " "))
	if err != nil || value != "true" && value != "false" {
		return "", false
	}
	return value, true
}

func parseQuotablePhraseArgument(tokens []Token) *ParseError {
	span := joinSelector(tokens)
	_, n, err := readStringValue(span.text)
	if err != nil {
		err.Cursor = span.absolute(err.Cursor)
		return err
	}
	if n < len(span.text) {
		return &ParseError{Key: keyExpectedSeparator, Cursor: span.absolute(n)}
	}
	return nil
}

func parseWordArgument(token Token) *ParseError {
	n := len(unquotedPrefix(token.Text))
	if n < len(token.Text) {
		return &ParseError{Key: keyExpectedSeparator, Cursor: token.Start + n}
	}
	return nil
}

func unquotedPrefix(s string) string {
	n := 0
	for n < len(s) && isAllowedInUnquotedString(s[n]) {
		n++
	}
	return s[:n]
}

func parseGameModeArgument(token Token) *ParseError {
	word := unquotedPrefix(token.Text)
	cursor := token.Start + len(word)
	if _, ok := parseGameMode(word); !ok {
		return &ParseError{Key: "argument.gamemode.invalid", With: []string{word}, Cursor: cursor}
	}
	if len(word) < len(token.Text) {
		return &ParseError{Key: keyExpectedSeparator, Cursor: cursor}
	}
	return nil
}

func parseTimeArgument(token Token) *ParseError {
	r := &coordReader{s: token.Text}
	if _, err := r.readFloat(); err != nil {
		err.Cursor += token.Start
		return err
	}
	unit := unquotedPrefix(token.Text[r.cur:])
	n := r.cur + len(unit)
	if _, ok := timeUnits[unit]; !ok {
		return &ParseError{Key: keyTimeInvalidUnit, Cursor: token.Start + n}
	}
	if n < len(token.Text) {
		return &ParseError{Key: keyExpectedSeparator, Cursor: token.Start + n}
	}
	return nil
}

func parseResourceLocArgument(token Token) *ParseError {
	_, n, ok := readIdentifier(token.Text)
	if !ok {
		return &ParseError{Key: keyIDInvalid, Cursor: token.Start}
	}
	if n < len(token.Text) {
		return &ParseError{Key: keyExpectedSeparator, Cursor: token.Start + n}
	}
	return nil
}

func isCharValid(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' ||
		c == '_' || c == ':' || c == '/' || c == '.' || c == '-'
}

func identifierPrefix(word string) int {
	n := 0
	for n < len(word) && isCharValid(word[n]) {
		n++
	}
	return n
}

func readIdentifier(word string) (string, int, bool) { return commandsyntax.ReadIdentifier(word) }
func parseIdentifier(prefix string) (string, bool)   { return commandsyntax.ParseIdentifier(prefix) }

func parseNbtArgument(tokens []Token) *ParseError {
	return parseNbtTagArgument(tokens, true)
}

func parseNbtTagArgument(tokens []Token, compound bool) *ParseError {
	if len(tokens) == 0 {
		return nil
	}
	span := joinSelector(tokens)
	value, n, pe := nbt.ParseValueTag(span.text)
	if pe != nil {
		return snbtRefusal(pe, span, pe.Offset)
	}
	if _, ok := value.(nbt.CompoundTag); compound && !ok {
		return &ParseError{Key: summonBadNBTKey, Cursor: span.absolute(n)}
	}
	if n < len(span.text) {
		if !strings.ContainsRune(" \t\n\r", rune(span.text[n])) {
			return &ParseError{Key: keyExpectedSeparator, Cursor: span.absolute(n)}
		}
		return &ParseError{Key: keyUnknownArgument, Cursor: span.absolute(skipSpace(span.text, n))}
	}
	return nil
}

const keyLiteralIncorrect = "argument.literal.incorrect"

const keyMessageTooLong = "argument.message.too_long"

const maxMessageLength = 256

const (
	keyTimeInvalidUnit        = "argument.time.invalid_unit"
	keyTimeTooLow             = "argument.time.tick_count_too_low"
	keyIDInvalid              = "argument.id.invalid"
	keyBoolExpected           = "parsing.bool.expected"
	keyBoolInvalid            = "parsing.bool.invalid"
	keyQuoteEscape            = "parsing.quote.escape"
	keyQuoteExpectedEnd       = "parsing.quote.expected.end"
	keyIntegerLow             = "argument.integer.low"
	keyIntegerBig             = "argument.integer.big"
	keyFloatLow               = "argument.float.low"
	keyFloatBig               = "argument.float.big"
	keyDoubleLow              = "argument.double.low"
	keyDoubleBig              = "argument.double.big"
	keyItemIDInvalid          = "argument.item.id.invalid"
	keyBlockIDInvalid         = "argument.block.id.invalid"
	keyBlockTagDisallowed     = "argument.block.tag.disallowed"
	keyBlockTagUnknown        = "arguments.block.tag.unknown"
	keyBlockPropertyUnknown   = "argument.block.property.unknown"
	keyBlockPropertyInvalid   = "argument.block.property.invalid"
	keyBlockPropertyDuplicate = "argument.block.property.duplicate"
	keyBlockPropertyNoValue   = "argument.block.property.novalue"
	keyBlockPropertyUnclosed  = "argument.block.property.unclosed"
	keyExpectedSymbol         = "parsing.expected"
)

const (
	keyUnknownCommand  = "command.unknown.command"
	keyUnknownArgument = "command.unknown.argument"
)

func messageOf(key string, with ...string) string {
	args := make([]protocol.Text, len(with))
	for i, w := range with {
		args[i] = protocol.Text{Text: w}
	}
	return protocol.Text{Translate: key, With: args}.Plain()
}

type joinedSelector struct {
	text   string
	starts []int
	tokens []Token
}

func blockWordStart(input, firstWord string) int {
	for _, token := range Tokenize(input) {
		if token.Text == firstWord {
			return token.Start
		}
	}
	return -1
}

func joinSelector(tokens []Token) joinedSelector {
	var span joinedSelector
	span.tokens = tokens
	var b strings.Builder
	for i, token := range tokens {
		if i > 0 {
			b.WriteString(cmp.Or(token.Gap, " "))
		}
		span.starts = append(span.starts, b.Len())
		b.WriteString(token.Text)
	}
	span.text = b.String()
	return span
}

func (s joinedSelector) absolute(offset int) int {
	for i, v := range slices.Backward(s.starts) {
		if offset >= v {
			local := min(offset-v, len(s.tokens[i].Text))
			return s.tokens[i].Start + local
		}
	}
	return s.tokens[0].Start
}

func ArgumentArity(node *Node, tokens []Token) int {
	switch node.Parser {
	case ParserVec3, ParserBlockPos:
		return 3
	case ParserRotation, ParserVec2, ParserColumnPos:
		return 2
	case ParserItemStack:
		return itemStackSpanCount(tokens)
	case ParserItemPred:
		return itemPredicateSpanCount(tokens)
	case ParserBool:
		return itemStackSpanCount(tokens)
	case ParserBlockState, ParserBlockPredicate:
		return blockStateSpanCount(tokens)
	case ParserParticle:
		return blockStateSpanCount(tokens)
	case ParserComponent:
		return componentSpanCount(tokens)
	case ParserNbtPath:
		return pathSpan(tokens, tokenText)
	case ParserLootModifier, ParserSlotSource, ParserLootPredicate, ParserLootTable, ParserDialog, ParserFeature, ParserContextIntProvider, ParserContextFloatProvider:
		return spanCount(tokens, tokenText, true, false)
	case ParserNbtCompound, ParserNbtTag:
		return spanCount(tokens, tokenText, true, false)
	}
	if node.EntityArg != nil {
		return selectorSpanCount(tokens)
	}
	if node.Selector != nil {
		return selectorSpanCount(tokens)
	}
	if node.Quotable {
		return itemStackSpanCount(tokens)
	}
	if node.Greedy {
		return len(tokens)
	}
	return 1
}

func itemStackSpanCount(tokens []Token) int {
	return spanCount(tokens, tokenText, false, false)
}

func tokenText(t Token) string  { return t.Text }
func plainText(w string) string { return w }

func itemPredicateSpanCount(tokens []Token) int {
	return spanCount(tokens, tokenText, false, true)
}

func valueSpanCount(words []string) int {
	return spanCount(words, plainText, false, false)
}

func predicateSpanCount(words []string) int {
	return spanCount(words, plainText, false, true)
}

func blockStateSpanCount(tokens []Token) int {
	return spanCount(tokens, tokenText, true, false)
}

func blockSpanCount(words []string) int {
	return spanCount(words, plainText, true, false)
}

func spanCount[W any](words []W, textOf func(W) string, braces, leading bool) int {
	if len(words) == 0 {
		return 1
	}
	depth, quote, opened := 0, byte(0), false
	for count, word := range words {
		text := textOf(word)
		for i := 0; i < len(text); i++ {
			c := text[i]
			switch {
			case quote != 0:
				if c == '\\' {
					i++
					continue
				}
				if c == quote {
					quote = 0
				}
			case c == '"':
				quote = '"'
				opened = true
			case c == '\'':
				quote = '\''
				opened = true
			case c == '[':
				depth++
				opened = true
			case c == ']':
				if depth > 0 {
					depth--
				}
			case braces && c == '{':
				depth++
				opened = true
			case braces && c == '}':
				if depth > 0 {
					depth--
				}
			}
		}
		if opened && depth == 0 && quote == 0 {
			return count + 1
		}
		if !opened && (!leading || count > 0) {
			return 1
		}
	}
	if opened {
		return len(words)
	}
	return 1
}

func selectorSpanCount(tokens []Token) int {
	count, _ := scanSelector(tokens, tokenText)
	return count
}

func selectorScan(words []string) (count int, open bool) {
	return scanSelector(words, plainText)
}

func scanSelector[W any](words []W, textOf func(W) string) (count int, open bool) {
	if len(words) == 0 {
		return 1, false
	}
	first := textOf(words[0])
	if first == "" || first[0] != '@' {
		return 1, false
	}
	depth, quote, opened := 0, byte(0), false
	for count, w := range words {
		word := textOf(w)
		for i := 0; i < len(word); i++ {
			c := word[i]
			switch {
			case quote != 0:
				if c == '\\' {
					i++
					continue
				}
				if c == quote {
					quote = 0
				}
			case c == '"':
				quote = '"'
				opened = true
			case c == '\'':
				quote = '\''
				opened = true
			case c == '[':
				depth++
				opened = true
			case c == ']':
				if depth > 0 {
					depth--
				}
			}
		}
		if opened && depth == 0 && quote == 0 {
			return count + 1, false
		}
		if !opened {
			return 1, false
		}
	}
	return len(words), true
}

func wordsIn(input string, words []string, at, span int) string {
	if span < 2 {
		return strings.Join(words[at:at+span], " ")
	}
	return wordsInTokens(Tokenize(input), words, at, span)
}

func wordsInTokens(tokens []Token, words []string, at, span int) string {
	joined := strings.Join(words[at:at+span], " ")
	if span < 2 {
		return joined
	}
	first := len(tokens) - len(words) + at
	last := first + span - 1
	if first < 0 || last >= len(tokens) || tokens[first].Text != words[at] || tokens[last].Text != words[at+span-1] {
		return joined
	}
	var b strings.Builder
	b.WriteString(tokens[first].Text)
	for _, t := range tokens[first+1 : last+1] {
		b.WriteString(cmp.Or(t.Gap, " "))
		b.WriteString(t.Text)
	}
	return b.String()
}

func selectorWordIn(input string, words []string, at int) (word string, span int) {
	if at >= len(words) {
		return "", 1
	}
	span, _ = selectorScan(words[at:])
	return wordsIn(input, words, at, span), span
}

func CanonicalName(word string) string {
	switch word {
	case "tp":
		return "teleport"
	case "tell", "w":
		return "msg"
	case "xp":
		return "experience"
	case "tm":
		return "teammsg"
	}
	return word
}

func ParseTimeArg(s string) (int64, bool) {
	var numPart, unitPart string
	for i, r := range s {
		if r >= '0' && r <= '9' || r == '.' || r == '-' {
			continue
		}
		numPart, unitPart = s[:i], s[i:]
		break
	}
	if numPart == "" && unitPart == "" {
		numPart = s
	}

	f, err := strconv.ParseFloat(numPart, 32)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, false
	}

	factor, ok := timeUnits[unitPart]
	if !ok {
		return 0, false
	}

	product := float32(f) * float32(factor)
	ticks := math.Floor(float64(product) + 0.5)
	switch {
	case ticks >= float64(math.MaxInt32):
		return math.MaxInt32, true
	case ticks <= float64(math.MinInt32):
		return math.MinInt32, true
	}
	return int64(ticks), true
}

func checkTimeMin(floor int32) func(string) *ParseError {
	return func(word string) *ParseError {
		ticks, ok := ParseTimeArg(word)
		if !ok || ticks >= int64(floor) {
			return nil
		}
		return &ParseError{
			Key:    keyTimeTooLow,
			With:   []string{strconv.FormatInt(int64(floor), 10), strconv.FormatInt(ticks, 10)},
			Cursor: len(word),
		}
	}
}

var timeUnits = map[string]float64{
	"d": 24000,
	"s": 20,
	"t": 1,
	"":  1,
}
