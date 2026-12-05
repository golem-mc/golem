package command

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

var Fill = Command{
	Name:   "fill",
	Level:  PermLevelGamemasters,
	Build:  fillNode,
	Run:    discardResult(runFill),
	Result: runFill,
}

const (
	fillSuccessKey = "commands.fill.success"
	fillFailedKey  = "commands.fill.failed"
	fillToobigKey  = "commands.fill.toobig"
)

const maxFillRule = world.RuleMaxBlockMods

const (
	fillReplace fillMode = iota
	fillOutline
	fillHollow
	fillDestroy
	fillStrict
	fillKeep
)

type fillMode int

func fillNode() *Node {
	fromArg := &Node{
		Type:   NodeArgument,
		Name:   "from",
		Parser: ParserBlockPos,
	}
	toArg := &Node{
		Type:   NodeArgument,
		Name:   "to",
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
	filterArg := &Node{
		Type:       NodeArgument,
		Name:       "filter",
		Executable: true,
		Parser:     ParserBlockPredicate,
		Suggests:   AskServerSuggestion,
		Completions: func(ctx any, partial string) (int, []string) {
			return blockPredicateCompletions(partial)
		},
		IntegerMatches: blockPredicateIntegers,
	}
	for _, mode := range []string{"outline", "hollow", "destroy", "strict"} {
		filterArg.Children = append(filterArg.Children, &Node{
			Type:       NodeLiteral,
			Name:       mode,
			Executable: true,
		})
	}
	blockArg.Children = []*Node{
		{Type: NodeLiteral, Name: "outline", Executable: true},
		{Type: NodeLiteral, Name: "hollow", Executable: true},
		{Type: NodeLiteral, Name: "destroy", Executable: true},
		{Type: NodeLiteral, Name: "strict", Executable: true},
		{Type: NodeLiteral, Name: "replace", Executable: true, Children: []*Node{filterArg}},
		{Type: NodeLiteral, Name: "keep", Executable: true},
	}
	toArg.Children = []*Node{blockArg}
	fromArg.Children = []*Node{toArg}
	return &Node{
		Type:     NodeLiteral,
		Name:     "fill",
		Required: PermLevelGamemasters,
		Children: []*Node{fromArg},
	}
}

func runFill(src Source, input string, args []string) (int32, error) {
	if len(args) < 7 {
		src.Debug("incomplete fill command")
		return 0, nil
	}
	x0, y0, z0, ok := resolveBlockPos(src, args[:3])
	if !ok {
		src.Debug("fill from position did not parse", "args", args[:3])
		return 0, nil
	}
	if key := loadedBlockPosRefusal(src, x0, y0, z0); key != "" {
		return 0, refuse(src, key)
	}
	x1, y1, z1, ok := resolveBlockPos(src, args[3:6])
	if !ok {
		src.Debug("fill to position did not parse", "args", args[3:6])
		return 0, nil
	}
	if key := loadedBlockPosRefusal(src, x1, y1, z1); key != "" {
		return 0, refuse(src, key)
	}

	loX, hiX := min(x0, x1), max(x0, x1)
	loY, hiY := min(y0, y1), max(y0, y1)
	loZ, hiZ := min(z0, z1), max(z0, z1)
	area := int64(hiX-loX+1) * int64(hiY-loY+1) * int64(hiZ-loZ+1)
	limit := int64(src.IntRule(maxFillRule))
	if area > limit {
		return 0, refuse(src, fillToobigKey,
			protocol.Text{Number: &limit},
			protocol.Text{Long: &area})
	}

	state, defined, tag, fail := parseBlockStateDefined(args[6])
	if fail != nil {
		src.Debug("fill block did not parse", "block", args[6])
		return 0, blockParseError(input, args[6], fail)
	}
	dropInvalidBlockStates(tag, world.BlockStateNBTKeys, false)

	mode := fillReplace
	if len(args) > 7 {
		if mode, ok = fillModeWord(args[7]); !ok {
			src.Debug("fill mode is not one the tree offers", "mode", args[7])
			return 0, nil
		}
	}

	var filter blockPredicate
	filtered := len(args) > 8
	if filtered {
		if args[7] != "replace" {
			src.Debug("fill filter outside replace", "args", args[8:])
			return 0, nil
		}
		span := blockSpanCount(args[8:])
		word := wordsIn(input, args, 8, span)
		filter, ok = parseBlockPredicate(word)
		if !ok {
			src.Debug("fill filter did not parse", "filter", word)
			return 0, nil
		}
		if modeAt := 8 + span; len(args) > modeAt {
			if mode, ok = fillModeWord(args[modeAt]); !ok {
				src.Debug("fill filter mode is not one the tree offers", "args", args[modeAt:])
				return 0, nil
			}
		}
	}

	var changes []world.BlockChange
	for z := loZ; z <= hiZ; z++ {
		for y := loY; y <= hiY; y++ {
			for x := loX; x <= hiX; x++ {
				old := src.BlockAt(x, y, z)
				if filtered && !filter.matches(src, x, y, z, old) {
					continue
				}
				target := state
				switch mode {
				case fillOutline:
					if !fillShell(x, y, z, loX, hiX, loY, hiY, loZ, hiZ) {
						continue
					}
				case fillHollow:
					if !fillShell(x, y, z, loX, hiX, loY, hiY, loZ, hiZ) {
						target = airState
					}
				case fillKeep:
					if !world.IsKnownAirState(old) {
						continue
					}
				}
				changes = append(changes, world.BlockChange{X: x, Y: y, Z: z, State: target})
			}
		}
	}
	var accept func(x, y, z int32, old uint16) bool
	if filtered || mode == fillKeep {
		accept = func(x, y, z int32, old uint16) bool {
			if filtered && !filter.matches(src, x, y, z, old) {
				return false
			}
			return mode != fillKeep || world.IsKnownAirState(old)
		}
	}
	count := src.FillCells(changes, accept, defined, tag, mode == fillStrict, mode == fillDestroy, true)
	if count == 0 {
		return 0, refuse(src, fillFailedKey)
	}
	src.Debug("region filled", "count", count,
		"from", []int32{x0, y0, z0}, "to", []int32{x1, y1, z1}, "by", src.Name())
	changed := int64(count)
	return resultOf(int32(count), feedbackToAdmins(src, fillSuccessKey, protocol.Text{Number: &changed}))
}

func fillModeWord(word string) (fillMode, bool) {
	switch word {
	case "outline":
		return fillOutline, true
	case "hollow":
		return fillHollow, true
	case "destroy":
		return fillDestroy, true
	case "strict":
		return fillStrict, true
	case "keep":
		return fillKeep, true
	case "replace":
		return fillReplace, true
	}
	return fillReplace, false
}

func fillShell(x, y, z, loX, hiX, loY, hiY, loZ, hiZ int32) bool {
	return x == loX || x == hiX || y == loY || y == hiY || z == loZ || z == hiZ
}

func blockFilterMatches(name string, overrides map[string]string, old uint16) bool {
	oldName, props, ok := registry.BlockStateName(old)
	if !ok || oldName != name {
		return false
	}
	return blockFilterPropsMatch(props, overrides)
}

func blockFilterTagMatches(tag string, overrides map[string]string, old uint16) bool {
	name, props, ok := registry.BlockStateName(old)
	if !ok || !registry.BlockInTag(name, tag) {
		return false
	}
	return blockFilterPropsMatch(props, overrides)
}

func blockFilterPropsMatch(props string, overrides map[string]string) bool {
	if len(overrides) == 0 {
		return true
	}
	values := registry.ParseStateProps(props)
	for key, want := range overrides {
		if values[key] != want {
			return false
		}
	}
	return true
}
