package command

import (
	"sync"

	"github.com/golem-mc/golem/internal/commandsyntax"
	"github.com/golem-mc/golem/nbt"
)

const (
	pathNodeInvalidKey  = "arguments.nbtpath.node.invalid"
	pathNothingFoundKey = "arguments.nbtpath.nothing_found"
	pathTooDeepKey      = "arguments.nbtpath.too_deep"
	dataExpectedListKey = "commands.data.modify.expected_list"
	dataInvalidIndexKey = "commands.data.modify.invalid_index"
)

type nbtPath struct {
	original string
	nodes    []nbtPathNode
	ends     []int
}

var parsedPaths struct {
	sync.Mutex
	byText map[string]nbtPath
}

const parsedPathsMax = 256

func parseNBTPath(text string) (nbtPath, *ParseError) {
	parsedPaths.Lock()
	path, ok := parsedPaths.byText[text]
	parsedPaths.Unlock()
	if ok {
		return path, nil
	}
	path, err := parseNBTPathUncached(text)
	if err != nil {
		return path, err
	}
	parsedPaths.Lock()
	if len(parsedPaths.byText) >= parsedPathsMax || parsedPaths.byText == nil {
		parsedPaths.byText = make(map[string]nbtPath, parsedPathsMax)
	}
	parsedPaths.byText[text] = path
	parsedPaths.Unlock()
	return path, nil
}

func parseNBTPathUncached(text string) (nbtPath, *ParseError) {
	parsed, err := commandsyntax.ParseNBTPath(text)
	path := nbtPath{original: parsed.Original, ends: parsed.Ends}
	for _, node := range parsed.Nodes {
		var op nbtPathNode
		switch n := node.(type) {
		case commandsyntax.CompoundChildNode:
			op = compoundChildNode{name: n.Name}
		case commandsyntax.IndexedElementNode:
			op = indexedElementNode{index: n.Index}
		case commandsyntax.AllElementsNode:
			op = allElementsNode{}
		case commandsyntax.MatchElementNode:
			op = matchElementNode{pattern: n.Pattern}
		case commandsyntax.MatchObjectNode:
			op = matchObjectNode{name: n.Name, pattern: n.Pattern}
		case commandsyntax.MatchRootObjectNode:
			op = matchRootObjectNode{pattern: n.Pattern}
		}
		path.nodes = append(path.nodes, op)
	}
	return path, syntaxError(err)
}

type pathError struct {
	key  string
	with []string
}

func pathRefusal(key string, with ...string) *pathError {
	return &pathError{key: key, with: with}
}

func collectionElements(tag nbt.Tag) ([]nbt.Tag, bool) {
	switch v := tag.(type) {
	case nbt.List:
		return v.Items, true
	case nbt.ByteArray:
		out := make([]nbt.Tag, len(v))
		for i, b := range v {
			out[i] = nbt.Byte(b)
		}
		return out, true
	case nbt.IntArray:
		out := make([]nbt.Tag, len(v))
		for i, number := range v {
			out[i] = nbt.Int(number)
		}
		return out, true
	case nbt.LongArray:
		out := make([]nbt.Tag, len(v))
		for i, number := range v {
			out[i] = nbt.Long(number)
		}
		return out, true
	}
	return nil, false
}

func arrayElements(tag nbt.Tag) (elements []nbt.Tag, kind nbt.Type, ok bool) {
	switch v := tag.(type) {
	case nbt.ByteArray:
		out := make([]nbt.Tag, len(v))
		for i, b := range v {
			out[i] = nbt.Byte(b)
		}
		return out, nbt.TypeByte, true
	case nbt.IntArray:
		out := make([]nbt.Tag, len(v))
		for i, number := range v {
			out[i] = nbt.Int(number)
		}
		return out, nbt.TypeInt, true
	case nbt.LongArray:
		out := make([]nbt.Tag, len(v))
		for i, number := range v {
			out[i] = nbt.Long(number)
		}
		return out, nbt.TypeLong, true
	}
	return nil, nbt.TypeEnd, false
}

func arrayNarrow(kind nbt.Type, tag nbt.Tag) (nbt.Tag, bool) {
	switch kind {
	case nbt.TypeByte:
		if v, ok := nbt.ByteValue(tag); ok {
			return nbt.Byte(v), true
		}
	case nbt.TypeInt:
		if v, ok := nbt.IntValue(tag); ok {
			return nbt.Int(v), true
		}
	case nbt.TypeLong:
		if v, ok := nbt.LongValue(tag); ok {
			return nbt.Long(v), true
		}
	}
	return nil, false
}

func arrayOfKind(kind nbt.Type, elements []nbt.Tag) (nbt.Tag, bool) {
	switch kind {
	case nbt.TypeByte:
		out := make(nbt.ByteArray, len(elements))
		for i, t := range elements {
			v, ok := nbt.ByteValue(t)
			if !ok {
				return nil, false
			}
			out[i] = byte(v)
		}
		return out, true
	case nbt.TypeInt:
		out := make(nbt.IntArray, len(elements))
		for i, t := range elements {
			v, ok := nbt.IntValue(t)
			if !ok {
				return nil, false
			}
			out[i] = v
		}
		return out, true
	case nbt.TypeLong:
		out := make(nbt.LongArray, len(elements))
		for i, t := range elements {
			v, ok := nbt.LongValue(t)
			if !ok {
				return nil, false
			}
			out[i] = v
		}
		return out, true
	}
	return nil, false
}

func tagsMatchPattern(pattern, tag nbt.Tag) bool {
	return nbt.Matches(pattern, tag)
}

func pathArg(name string) *Node {
	return &Node{Type: NodeArgument, Name: name, Parser: ParserNbtPath, Check: checkNbtPathArg}
}

func checkNbtPathArg(word string) *ParseError {
	if _, err := parseNBTPath(word); err != nil {
		return err
	}
	return nil
}

func pathSpanOf(words []string) int {
	return pathSpan(words, plainText)
}

func pathSpan[W any](words []W, textOf func(W) string) int {
	depth, quote := 0, byte(0)
	for count, word := range words {
		text := textOf(word)
		for i := 0; i < len(text); i++ {
			c := text[i]
			switch {
			case quote != 0:
				switch c {
				case quote:
					quote = 0
				case '\\':
					i++
				}
			case c == '"' || c == '\'':
				quote = c
			case c == '{' || c == '[':
				depth++
			case c == '}' || c == ']':
				depth--
			}
		}
		if depth <= 0 && quote == 0 {
			return count + 1
		}
	}
	return len(words)
}
