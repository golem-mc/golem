package command

import (
	"github.com/golem-mc/golem/internal/protocol"
)

const (
	PermLevelModerators  = 1
	PermLevelGamemasters = 2
	PermLevelAdmins      = 3
	PermLevelOwners      = 4
)

type NodeType uint8

const (
	NodeRoot     NodeType = 0
	NodeLiteral  NodeType = 1
	NodeArgument NodeType = 2
)

const (
	flagExecutable  = 0x04
	flagHasRedirect = 0x08
	flagHasSuggests = 0x10
	flagRestricted  = 0x20
)

const (
	ParserBool                 = 0
	ParserFloat                = 1
	ParserDouble               = 2
	ParserInteger              = 3
	ParserString               = 5
	ParserEntity               = 6
	ParserGameProfile          = 7
	ParserBlockPos             = 8
	ParserVec3                 = 10
	ParserVec2                 = 11
	ParserColumnPos            = 9
	ParserBlockState           = 12
	ParserBlockPredicate       = 13
	ParserItemStack            = 14
	ParserItemPred             = 15
	ParserMessage              = 20
	ParserComponent            = 18
	ParserStyle                = 19
	ParserNbtPath              = 23
	ParserObjective            = 24
	ParserObjectiveCriteria    = 25
	ParserOperation            = 26
	ParserParticle             = 27
	ParserRotation             = 29
	ParserScoreboardSlot       = 30
	ParserScoreHolder          = 31
	ParserSwizzle              = 32
	ParserTeam                 = 33
	ParserItemSlot             = 34
	ParserItemSlots            = 35
	ParserResourceLoc          = 36
	ParserFunction             = 37
	ParserEntityAnch           = 38
	ParserIntRange             = 39
	ParserFloatRange           = 40
	ParserDimension            = 41
	ParserGamemode             = 42
	ParserTime                 = 43
	ParserResourceOrTag        = 44
	ParserResourceOrTagKey     = 45
	ParserResource             = 46
	ParserResourceKey          = 47
	ParserResourceSelector     = 48
	ParserTemplateMirror       = 49
	ParserTemplateRotation     = 50
	ParserHeightmap            = 51
	ParserLootTable            = 52
	ParserLootPredicate        = 53
	ParserLootModifier         = 54
	ParserContextFloatProvider = 55
	ParserContextIntProvider   = 56
	ParserSlotSource           = 57
	ParserSwingAnimation       = 60
	ParserUUID                 = 61
	ParserDialog               = 58
	ParserFeature              = 59
	ParserNbtCompound          = 21
	ParserNbtTag               = 22
)

const AskServerSuggestion = "minecraft:ask_server"

type Node struct {
	Handler          func(Source, string, map[string]ArgumentValue) (int32, error)
	Permission       string
	Plugin, Override bool
	Dispatch         string
	Type             NodeType
	Name             string
	Executable       bool
	Children         []*Node
	literals         map[string]*Node
	dispatch         *Command
	dispatched       bool

	Required int

	Redirect     *Node
	RedirectName string
	RedirectRoot bool

	Check            func(word string) *ParseError
	Parser           int32
	Properties       func(*protocol.Buffer)
	Greedy           bool
	Quotable         bool
	EntityArg        *EntityArg
	Selector         *SelectorArg
	Resource         *ResourceArg
	Int              *IntArg
	Float            *FloatArg
	Nbt              bool
	NbtValue         bool
	Suggests         string
	Completions      func(ctx any, partial string) (int, []string)
	InputCompletions func(Source, string, string, map[string]ArgumentValue) (int, []string)
	IntegerMatches   func(partial string) []string
}

type SelectorArg struct {
	Single bool
}

type IntArg struct {
	Min, Max       int32
	HasMin, HasMax bool
}

type FloatArg struct {
	Min, Max       float32
	HasMin, HasMax bool
}

type ResourceArg struct {
	Registry string
	Taggable bool
}

func FindLiteralChild(node *Node, name string) *Node {
	if node.literals != nil {
		return node.literals[name]
	}
	for _, child := range node.Children {
		if child.Type == NodeLiteral && child.Name == name {
			return child
		}
	}
	return nil
}

func indexLiterals(root *Node) {
	root.literals = make(map[string]*Node, len(root.Children))
	for _, child := range root.Children {
		if child.Type != NodeLiteral {
			continue
		}
		if _, dup := root.literals[child.Name]; !dup {
			root.literals[child.Name] = child
			child.dispatch, child.dispatched = nil, true
			if !child.Plugin {
				if cmd, ok := dispatchRegistry(child, child.Name); ok {
					child.dispatch = &cmd
				}
			}
		}
	}
}
