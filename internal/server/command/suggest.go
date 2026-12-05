package command

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func Suggest(tree *Node, text string, ctx any) (start int, matches []string) {
	base := 0
	if strings.HasPrefix(text, "/") {
		base = 1
	}
	lastSpace := strings.LastIndex(text, " ")
	wordStart := base
	if lastSpace >= 0 {
		wordStart = lastSpace + 1
	}

	state := ctx
	filled := map[string]string{}
	if src, ok := ctx.(Source); ok {
		state = &suggestState{Source: src, args: filled}
	}

	node := tree
	partialStart := wordStart
	if lastSpace >= base {
		words := Tokenize(text[base:wordStart])
		for i := 0; i < len(words); {
			for node.Redirect != nil {
				node = node.Redirect
			}
			child := FindLiteralChild(node, words[i].Text)
			if child == nil {
				arg := argumentChild(node, words[i].Text)
				if arg == nil {
					return wordStart, nil
				}
				if arg.EntityArg != nil || arg.Selector != nil {
					if _, open := scanSelector(words[i:], tokenText); open {
						partialStart = words[i].Start + base
						break
					}
				}
				if arg.Greedy && arg.InputCompletions != nil {
					partialStart = words[i].Start + base
					break
				}
				if arg.Quotable && arg.InputCompletions != nil {
					if _, _, err := readStringValue(text[words[i].Start+base : wordStart]); err != nil {
						partialStart = words[i].Start + base
						break
					}
				}
				arity := ArgumentArity(arg, words[i:])
				if arg.Parser == ParserBlockPredicate {
					arity = blockStateSpanCount(words[i:])
				}
				if i+arity > len(words) {
					if arg.InputCompletions == nil {
						return wordStart, nil
					}
					partialStart = words[i].Start + base
					break
				}
				if i+arity == len(words) && (arg.Parser == ParserBlockState || arg.Parser == ParserBlockPredicate) &&
					strings.Count(text[words[i].Start+base:], "[") > strings.Count(text[words[i].Start+base:], "]") {
					partialStart = words[i].Start + base
					break
				}
				if i+arity == len(words) && arg.InputCompletions != nil {
					prefix := text[words[i].Start+base : wordStart]
					var incomplete bool
					switch arg.Parser {
					case ParserItemStack:
						incomplete = parseItemStackArgument(Tokenize(prefix)) != nil
					case ParserComponent:
						end, err := nbt.ParseValue(prefix)
						incomplete = err != nil || strings.TrimSpace(prefix[end:]) != "" || checkComponentArg(prefix) != nil
					}
					if incomplete {
						partialStart = words[i].Start + base
						break
					}
				}
				filled[arg.Name] = words[i].Text
				node = arg
				i += arity
				continue
			}
			node = child
			i++
		}
	}
	for node.Redirect != nil {
		node = node.Redirect
	}
	partial := text[partialStart:]

	at := 0
	var ints []string
	for _, child := range node.Children {
		switch child.Type {
		case NodeLiteral:
			if strings.HasPrefix(child.Name, partial) {
				matches = append(matches, child.Name)
			}
		case NodeArgument:
			if child.Suggests != "" && (child.Completions != nil || child.InputCompletions != nil) {
				var offset int
				var argMatches []string
				if child.InputCompletions != nil {
					if src, ok := ctx.(Source); ok {
						offset, argMatches = child.InputCompletions(src, text[base:], partial, ArgumentValues(tree, text[base:partialStart], src.PermLevel() >= PermLevelGamemasters))
					}
				} else {
					offset, argMatches = child.Completions(state, partial)
				}
				matches = append(matches, argMatches...)
				if child.IntegerMatches != nil {
					ints = append(ints, child.IntegerMatches(partial)...)
				}
				if offset != 0 {
					at = offset
				}
			}
		}
	}
	slices.SortStableFunc(matches, func(a, b string) int {
		if slices.Contains(ints, a) && slices.Contains(ints, b) {
			x, _ := strconv.Atoi(a)
			y, _ := strconv.Atoi(b)
			return cmp.Compare(x, y)
		}
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	matches = slices.Compact(matches)
	return partialStart + at, matches
}

func SuggestionRange(text string, start int) (from, length int) {
	return utf16Length(text[:start]), utf16Length(text[start:])
}

func argumentChild(node *Node, word string) *Node {
	var first *Node
	for _, child := range node.Children {
		if child.Type != NodeArgument {
			continue
		}
		if first == nil {
			first = child
		}
		if word != "" && word[0] == '@' && (child.EntityArg != nil || child.Selector != nil) {
			return child
		}
	}
	return first
}

func wordTexts(tokens []Token) []string {
	words := make([]string, len(tokens))
	for i, token := range tokens {
		words[i] = token.Text
	}
	return words
}

type suggestState struct {
	Source
	args map[string]string
}

func (s *suggestState) arg(name string) (string, bool) {
	word, ok := s.args[name]
	return word, ok
}

func ResourceCompletions(registryName string) func(any, string) (int, []string) {
	return func(_ any, partial string) (int, []string) {
		r, ok := registry.Get(registryName)
		if !ok {
			return 0, nil
		}
		return 0, ResourceSuggestions(partial, r.Entries...)
	}
}

func entityTargets() *EntityArg  { return &EntityArg{} }
func profileTargets() *EntityArg { return &EntityArg{PlayersOnly: true, Profile: true} }

func EntityCompletions(ctx any, partial string) (int, []string) {
	src, ok := ctx.(Source)
	if !ok {
		return 0, nil
	}
	return SuggestSelector(src, partial)
}

func Suggestions(partial string, candidates ...string) []string {
	var matches []string
	for _, candidate := range candidates {
		if strings.HasPrefix(candidate, partial) {
			matches = append(matches, candidate)
		}
	}
	return slices.Clip(matches)
}

func ResourceSuggestions(partial string, candidates ...string) []string {
	var matches []string
	for _, candidate := range candidates {
		if matchesSubStr(partial, candidate) || matchesSubStr(partial, resourcePath(candidate)) {
			matches = append(matches, candidate)
		}
	}
	slices.Sort(matches)
	return slices.Clip(matches)
}

func resourcePath(name string) string {
	if _, after, ok := strings.Cut(name, ":"); ok {
		return after
	}
	return name
}

func prefixedResourceSuggestions(prefix, partial string, candidates ...string) []string {
	common := commonPrefix(partial, prefix)
	if partial != "" && common == "" {
		return nil
	}
	matches := ResourceSuggestions(partial[len(common):], candidates...)
	for i := range matches {
		matches[i] = prefix + matches[i]
	}
	return matches
}

func entityArg(name string, arg *EntityArg, children ...*Node) *Node {
	return &Node{
		Type:        NodeArgument,
		Name:        name,
		Parser:      ParserEntity,
		EntityArg:   arg,
		Suggests:    AskServerSuggestion,
		Completions: EntityCompletions,
		Children:    children,
	}
}

func runnable(n *Node) *Node {
	n.Executable = true
	return n
}
