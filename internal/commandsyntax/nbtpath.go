package commandsyntax

import (
	"strconv"

	"github.com/golem-mc/golem/nbt"
)

const pathNodeInvalidKey = "arguments.nbtpath.node.invalid"

type NBTPath struct {
	Original string
	Nodes    []PathNode
	Ends     []int
}

type PathNode interface{ pathNode() }

type CompoundChildNode struct{ Name string }

type IndexedElementNode struct{ Index int }

type AllElementsNode struct{}

type MatchElementNode struct{ Pattern nbt.CompoundTag }

type MatchObjectNode struct {
	Name    string
	Pattern nbt.CompoundTag
}

type MatchRootObjectNode struct{ Pattern nbt.CompoundTag }

func (CompoundChildNode) pathNode()   {}
func (IndexedElementNode) pathNode()  {}
func (AllElementsNode) pathNode()     {}
func (MatchElementNode) pathNode()    {}
func (MatchObjectNode) pathNode()     {}
func (MatchRootObjectNode) pathNode() {}

func ParseNBTPath(text string) (NBTPath, *Error) {
	p := &nbtPathParser{src: text}
	var path NBTPath
	for first := true; p.canRead(); first = false {
		node, err := p.parseNode(first)
		if err != nil {
			return path, err
		}
		path.Nodes = append(path.Nodes, node)
		path.Original, path.Ends = text, append(path.Ends, p.pos)
		switch {
		case !p.canRead():
		case p.peek() == '[' || p.peek() == '{':
		case p.peek() == '.':
			p.pos++
		default:
			return path, &Error{Text: "expected .", Cursor: p.pos}
		}
	}
	if len(path.Nodes) == 0 {
		return path, &Error{Key: pathNodeInvalidKey, Cursor: 0}
	}
	return path, nil
}

type nbtPathParser struct {
	src string
	pos int
}

func (p *nbtPathParser) canRead() bool { return p.pos < len(p.src) }

func (p *nbtPathParser) peek() byte { return p.src[p.pos] }

func (p *nbtPathParser) at(c byte) bool { return p.canRead() && p.src[p.pos] == c }

func (p *nbtPathParser) invalidNode() *Error {
	return &Error{Key: pathNodeInvalidKey, Cursor: p.pos}
}

func (p *nbtPathParser) parseNode(first bool) (PathNode, *Error) {
	switch c := p.peek(); c {
	case '"', '\'':
		name, err := p.readQuotedName()
		if err != nil {
			return nil, err
		}
		return p.readObjectNode(name)
	case '[':
		p.pos++
		if p.at(']') {
			p.pos++
			return AllElementsNode{}, nil
		}
		return p.parseSelectorNode()
	case '{':
		if !first {
			return nil, p.invalidNode()
		}
		pattern, err := p.readMatcherCompound()
		if err != nil {
			return nil, err
		}
		return MatchRootObjectNode{Pattern: pattern}, nil
	default:
		name := p.readUnquotedName()
		return p.readObjectNode(name)
	}
}

func (p *nbtPathParser) parseSelectorNode() (PathNode, *Error) {
	if p.at('{') {
		pattern, err := p.readMatcherCompound()
		if err != nil {
			return nil, err
		}
		if !p.at(']') {
			return nil, &Error{Text: "expected ]", Cursor: p.pos}
		}
		p.pos++
		return MatchElementNode{Pattern: pattern}, nil
	}
	index, err := p.readIndex()
	if err != nil {
		return nil, err
	}
	if !p.at(']') {
		return nil, &Error{Text: "expected ]", Cursor: p.pos}
	}
	p.pos++
	return IndexedElementNode{Index: index}, nil
}

func (p *nbtPathParser) readObjectNode(name string) (PathNode, *Error) {
	if name == "" {
		return nil, p.invalidNode()
	}
	if !p.at('{') {
		return CompoundChildNode{Name: name}, nil
	}
	pattern, err := p.readMatcherCompound()
	if err != nil {
		return nil, err
	}
	return MatchObjectNode{Name: name, Pattern: pattern}, nil
}

func (p *nbtPathParser) readMatcherCompound() (nbt.CompoundTag, *Error) {
	value, n, err := nbt.ParseOrderedValueTag(p.src[p.pos:])
	if err != nil {
		return nil, &Error{Key: pathNodeInvalidKey, Cursor: p.pos + n}
	}
	compound, ok := value.(nbt.CompoundTag)
	if !ok {
		return nil, &Error{Key: pathNodeInvalidKey, Cursor: p.pos + n}
	}
	p.pos += n
	return compound, nil
}

func (p *nbtPathParser) readQuotedName() (string, *Error) {
	value, n, err := nbt.ParseValueTag(p.src[p.pos:])
	text, ok := value.(nbt.String)
	if err != nil || !ok {
		return "", p.invalidNode()
	}
	p.pos += n
	return string(text), nil
}

func (p *nbtPathParser) readUnquotedName() string {
	start := p.pos
	for p.canRead() {
		switch p.src[p.pos] {
		case ' ', '"', '\'', '[', ']', '.', '{', '}':
			return p.src[start:p.pos]
		}
		p.pos++
	}
	return p.src[start:p.pos]
}

func (p *nbtPathParser) readIndex() (int, *Error) {
	start := p.pos
	for p.canRead() {
		c := p.peek()
		if (c < '0' || c > '9') && c != '.' && c != '-' {
			break
		}
		p.pos++
	}
	number := p.src[start:p.pos]
	if number == "" {
		return 0, &Error{Key: "parsing.int.expected", Cursor: start}
	}
	v, err := strconv.ParseInt(number, 10, 32)
	if err != nil {
		p.pos = start
		return 0, &Error{Key: "parsing.int.invalid", With: []string{number}, Cursor: start}
	}
	return int(v), nil
}
