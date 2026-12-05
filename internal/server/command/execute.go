package command

import (
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/scoreboard"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

var Execute = Command{
	Name:  "execute",
	Level: PermLevelGamemasters,
	Build: executeNode,
	Run:   runExecute,
}

const (
	conditionalPassKey      = "commands.execute.conditional.pass"
	conditionalPassCountKey = "commands.execute.conditional.pass_count"
	conditionalFailKey      = "commands.execute.conditional.fail"
	conditionalFailCountKey = "commands.execute.conditional.fail_count"
	blocksTooBigKey         = "commands.execute.blocks.toobig"
	forkLimitKey            = "command.forkLimit"
	objectiveNotFoundKey    = "arguments.objective.notFound"
	predicateNotFoundKey    = "argument.resource_or_id.no_such_element"
	dataBlockInvalidKey     = "commands.data.block.invalid"
	bossbarUnknownKey       = "commands.bossbar.unknown"
	posUnloadedKey          = "argument.pos.unloaded"
	posOutOfWorldKey        = "argument.pos.outofworld"
	dimensionInvalidKey     = "argument.dimension.invalid"
	anchorInvalidKey        = "argument.anchor.invalid"
	heightmapInvalidKey     = "argument.enum.invalid"
	swizzleInvalidKey       = "arguments.swizzle.invalid"
	resourceNotFoundKey     = "argument.resource.not_found"
	resourceTagNotFoundKey  = "argument.resource_tag.not_found"
)

const biomeRegistry = "minecraft:worldgen/biome"

var heightmapNames = map[string]bool{
	"motion_blocking":           true,
	"motion_blocking_no_leaves": true,
	"ocean_floor":               true,
	"world_surface":             true,
}

const maxIfBlocksArea = 32768

func executeNode() *Node {
	execute := &Node{Type: NodeLiteral, Name: "execute", Required: PermLevelGamemasters}
	execute.Children = []*Node{
		{Type: NodeLiteral, Name: "run", RedirectRoot: true},
		conditionalNode(execute, "if", true),
		conditionalNode(execute, "unless", false),
		{Type: NodeLiteral, Name: "as", Children: []*Node{forkTargets(execute)}},
		{Type: NodeLiteral, Name: "at", Children: []*Node{forkTargets(execute)}},
		storeNode(execute),
		{Type: NodeLiteral, Name: "positioned", Children: []*Node{
			redirectTo(execute, &Node{Type: NodeArgument, Name: "pos", Parser: ParserVec3}),
			{Type: NodeLiteral, Name: "as", Children: []*Node{forkTargets(execute)}},
			{Type: NodeLiteral, Name: "over", Children: []*Node{redirectTo(execute, heightmapArg("heightmap"))}},
		}},
		{Type: NodeLiteral, Name: "rotated", Children: []*Node{
			redirectTo(execute, &Node{Type: NodeArgument, Name: "rot", Parser: ParserRotation}),
			{Type: NodeLiteral, Name: "as", Children: []*Node{forkTargets(execute)}},
		}},
		{Type: NodeLiteral, Name: "facing", Children: []*Node{
			{Type: NodeLiteral, Name: "entity", Children: []*Node{
				{Type: NodeArgument, Name: "targets", Parser: ParserEntity, EntityArg: &EntityArg{},
					Children: []*Node{forkAnchor(execute)}},
			}},
			redirectTo(execute, &Node{Type: NodeArgument, Name: "pos", Parser: ParserVec3}),
		}},
		{Type: NodeLiteral, Name: "align", Children: []*Node{redirectTo(execute, swizzleArg("axes"))}},
		{Type: NodeLiteral, Name: "anchored", Children: []*Node{redirectTo(execute, anchorArg("anchor"))}},
		{Type: NodeLiteral, Name: "in", Children: []*Node{redirectTo(execute, dimensionArg("dimension"))}},
		{Type: NodeLiteral, Name: "summon", Children: []*Node{redirectTo(execute, &Node{
			Type:     NodeArgument,
			Name:     "entity",
			Parser:   ParserResource,
			Resource: &ResourceArg{Registry: entityTypeRegistry},
			Suggests: summonSuggestionType,
		})}},
		relationNode(execute),
	}
	return execute
}

func redirectTo(execute *Node, n *Node) *Node {
	n.Redirect = execute
	return n
}

func forkTargets(execute *Node) *Node {
	return redirectTo(execute, &Node{
		Type:      NodeArgument,
		Name:      "targets",
		Parser:    ParserEntity,
		EntityArg: &EntityArg{},
	})
}

func forkAnchor(execute *Node) *Node {
	return redirectTo(execute, anchorArg("anchor"))
}

func anchorArg(name string) *Node {
	return &Node{Type: NodeArgument, Name: name, Parser: ParserEntityAnch, Check: checkAnchorArg}
}

func dimensionArg(name string) *Node {
	return &Node{Type: NodeArgument, Name: name, Parser: ParserDimension}
}

func heightmapArg(name string) *Node {
	return &Node{Type: NodeArgument, Name: name, Parser: ParserHeightmap, Check: checkHeightmapArg}
}

func swizzleArg(name string) *Node {
	return &Node{Type: NodeArgument, Name: name, Parser: ParserSwizzle, Check: checkSwizzleArg}
}

func scoreHolderArg(name string, multiple bool) *Node {
	n := &Node{Type: NodeArgument, Name: name, Parser: ParserScoreHolder, Selector: &SelectorArg{Single: !multiple}}
	if multiple {
		n.Properties = func(b *protocol.Buffer) { b.PutU8(1) }
	} else {
		n.Properties = func(b *protocol.Buffer) { b.PutU8(0) }
	}
	return n
}

func storeNode(execute *Node) *Node {
	return &Node{Type: NodeLiteral, Name: "store", Children: []*Node{
		storeKind(execute, "result"),
		storeKind(execute, "success"),
	}}
}

func storeKind(execute *Node, kind string) *Node {
	objective := redirectTo(execute, &Node{Type: NodeArgument, Name: "objective", Parser: ParserObjective})
	targets := scoreHolderArg("targets", true)
	targets.Children = []*Node{objective}
	path := func() *Node {
		node := pathArg("path")
		node.Children = nbtStoreTypes(execute)
		return node
	}
	return &Node{Type: NodeLiteral, Name: kind, Children: []*Node{
		{Type: NodeLiteral, Name: "score", Children: []*Node{
			targets,
		}},
		{Type: NodeLiteral, Name: "bossbar", Children: []*Node{
			{Type: NodeArgument, Name: "id", Parser: ParserResourceLoc,
				Children: []*Node{
					redirectTo(execute, &Node{Type: NodeLiteral, Name: "value"}),
					redirectTo(execute, &Node{Type: NodeLiteral, Name: "max"}),
				}},
		}},
		{Type: NodeLiteral, Name: "entity", Children: []*Node{
			{Type: NodeArgument, Name: "target", Parser: ParserEntity,
				EntityArg: &EntityArg{Single: true},
				Children:  []*Node{path()}},
		}},
		{Type: NodeLiteral, Name: "block", Children: []*Node{
			{Type: NodeArgument, Name: "target", Parser: ParserBlockPos,
				Children: []*Node{path()}},
		}},
		{Type: NodeLiteral, Name: "storage", Children: []*Node{
			{Type: NodeArgument, Name: "target", Parser: ParserResourceLoc,
				Children: []*Node{path()}},
		}},
	}}
}

func nbtStoreTypes(execute *Node) []*Node {
	scale := redirectTo(execute, &Node{Type: NodeArgument, Name: "scale", Parser: ParserDouble,
		Check: checkDoubleArg})
	types := []string{"int", "float", "short", "long", "double", "byte"}
	nodes := make([]*Node, len(types))
	for i, name := range types {
		nodes[i] = &Node{Type: NodeLiteral, Name: name, Children: []*Node{scale}}
	}
	return nodes
}

func conditionalNode(execute *Node, name string, expected bool) *Node {
	return &Node{Type: NodeLiteral, Name: name, Children: []*Node{
		{Type: NodeLiteral, Name: "block", Children: []*Node{
			{Type: NodeArgument, Name: "pos", Parser: ParserBlockPos,
				Children: []*Node{redirectTo(execute, &Node{
					Type: NodeArgument, Name: "block", Parser: ParserBlockPredicate, Executable: true,
					Suggests: AskServerSuggestion,
				})}},
		}},
		{Type: NodeLiteral, Name: "biome", Children: []*Node{
			{Type: NodeArgument, Name: "pos", Parser: ParserBlockPos,
				Children: []*Node{redirectTo(execute, &Node{
					Type: NodeArgument, Name: "biome", Parser: ParserResourceOrTag, Executable: true,
					Properties: func(b *protocol.Buffer) { b.PutString(biomeRegistry) },
					Check:      checkBiomeArg,
				})}},
		}},
		{Type: NodeLiteral, Name: "loaded", Children: []*Node{
			redirectTo(execute, &Node{Type: NodeArgument, Name: "pos", Parser: ParserBlockPos, Executable: true}),
		}},
		{Type: NodeLiteral, Name: "dimension", Children: []*Node{
			redirectTo(execute, &Node{Type: NodeArgument, Name: "dimension", Parser: ParserDimension, Executable: true}),
		}},
		{Type: NodeLiteral, Name: "score", Children: scoreConditional(execute)},
		{Type: NodeLiteral, Name: "blocks", Children: []*Node{
			{Type: NodeArgument, Name: "start", Parser: ParserBlockPos,
				Children: []*Node{{Type: NodeArgument, Name: "end", Parser: ParserBlockPos,
					Children: []*Node{{Type: NodeArgument, Name: "destination", Parser: ParserBlockPos,
						Children: []*Node{
							redirectTo(execute, &Node{Type: NodeLiteral, Name: "all", Executable: true}),
							redirectTo(execute, &Node{Type: NodeLiteral, Name: "masked", Executable: true}),
						}}}}}},
		}},
		{Type: NodeLiteral, Name: "entity", Children: []*Node{
			redirectTo(execute, &Node{Type: NodeArgument, Name: "entities", Parser: ParserEntity, Executable: true,
				EntityArg: &EntityArg{}}),
		}},
		{Type: NodeLiteral, Name: "predicate", Children: []*Node{
			redirectTo(execute, &Node{Type: NodeArgument, Name: "predicate", Parser: ParserLootPredicate, Executable: true, Check: predicateArgumentCheck(nil)}),
		}},
		{Type: NodeLiteral, Name: "function", Children: []*Node{
			redirectTo(execute, &Node{Type: NodeArgument, Name: "name", Parser: ParserFunction,
				Check: checkFunctionSyntax}),
		}},
		{Type: NodeLiteral, Name: "stopwatch", Children: []*Node{stopwatchTestNode(execute)}},
		{Type: NodeLiteral, Name: "data", Children: []*Node{
			dataConditional(execute, "entity", &Node{Type: NodeArgument, Name: "source", Parser: ParserEntity,
				EntityArg: &EntityArg{Single: true}}),
			dataConditional(execute, "block", &Node{Type: NodeArgument, Name: "source", Parser: ParserBlockPos}),
			dataConditional(execute, "storage", &Node{Type: NodeArgument, Name: "source", Parser: ParserResourceLoc}),
		}},
		itemsConditional("items", func() *Node {
			return itemSlotsNode("slots", false, redirectTo(execute, &Node{
				Type: NodeArgument, Name: "item_predicate", Parser: ParserItemPred, Executable: true,
			}))
		}),
		itemsConditional("slots", func() *Node { return redirectTo(execute, itemSlotsNode("slots", true)) }),
	}}
}

func dataConditional(execute *Node, name string, source *Node) *Node {
	return &Node{Type: NodeLiteral, Name: name, Children: []*Node{
		{Type: NodeArgument, Name: source.Name, Parser: source.Parser,
			Check: source.Check, EntityArg: source.EntityArg,
			Children: []*Node{redirectTo(execute, &Node{
				Type: NodeArgument, Name: "path", Parser: ParserNbtPath, Executable: true,
				Check: checkNbtPathArg,
			})}},
	}}
}

func stopwatchTestNode(execute *Node) *Node {
	id := stopwatchIDArg()
	id.Children = []*Node{redirectTo(execute, &Node{
		Type: NodeArgument, Name: "range", Parser: ParserFloatRange, Executable: true,
		Check: checkFloatRangeArg,
	})}
	return id
}

func itemsConditional(name string, tail func() *Node) *Node {
	return &Node{Type: NodeLiteral, Name: name, Children: []*Node{
		{Type: NodeLiteral, Name: "entity", Children: []*Node{
			itemEntityArg("source", []*Node{tail()}),
		}},
		{Type: NodeLiteral, Name: "block", Children: []*Node{
			{Type: NodeArgument, Name: "source", Parser: ParserBlockPos, Children: []*Node{tail()}},
		}},
	}}
}

func scoreConditional(execute *Node) []*Node {
	target := scoreHolderArg("target", false)
	targetObjective := &Node{Type: NodeArgument, Name: "targetObjective", Parser: ParserObjective}
	targetObjective.Children = scoreComparisons(execute)
	target.Children = []*Node{targetObjective}
	return []*Node{target}
}

func scoreComparisons(execute *Node) []*Node {
	return []*Node{
		scoreComparison(execute, "="),
		scoreComparison(execute, "<"),
		scoreComparison(execute, "<="),
		scoreComparison(execute, ">"),
		scoreComparison(execute, ">="),
		{Type: NodeLiteral, Name: "matches", Children: []*Node{redirectTo(execute, &Node{
			Type: NodeArgument, Name: "range", Parser: ParserIntRange, Executable: true, Check: checkIntRangeArg,
		})}},
	}
}

func scoreComparison(execute *Node, name string) *Node {
	source := scoreHolderArg("source", false)
	sourceObj := redirectTo(execute, &Node{Type: NodeArgument, Name: "sourceObjective", Parser: ParserObjective, Executable: true})
	source.Children = []*Node{sourceObj}
	return &Node{Type: NodeLiteral, Name: name, Children: []*Node{source}}
}

func relationNode(execute *Node) *Node {
	relations := []string{"owner", "leasher", "target", "attacker", "vehicle", "controller", "origin", "passengers"}
	nodes := make([]*Node, len(relations))
	for i, name := range relations {
		nodes[i] = &Node{Type: NodeLiteral, Name: name, Redirect: execute}
	}
	return &Node{Type: NodeLiteral, Name: "on", Children: nodes}
}

func dimensionKnown(src Source, word string) bool {
	return src.DimensionKnown(registry.Qualify(word))
}

func checkAnchorArg(word string) *ParseError {
	if word == "feet" || word == "eyes" {
		return nil
	}
	return &ParseError{Key: anchorInvalidKey, With: []string{word}}
}

func checkHeightmapArg(word string) *ParseError {
	if heightmapNames[word] {
		return nil
	}
	return &ParseError{Key: heightmapInvalidKey, With: []string{word}, Cursor: len(word)}
}

func checkSwizzleArg(word string) *ParseError {
	seen := map[byte]bool{}
	for i := 0; i < len(word); i++ {
		c := word[i]
		if c != 'x' && c != 'y' && c != 'z' || seen[c] {
			return &ParseError{Key: swizzleInvalidKey, Cursor: len(word)}
		}
		seen[c] = true
	}
	if len(word) == 0 {
		return &ParseError{Key: swizzleInvalidKey, Cursor: len(word)}
	}
	return nil
}

func checkFloatRangeArg(word string) *ParseError {
	r := &selReader{input: word}
	if _, err := r.parseRange(parseFloatEnd, keyDoubleInvalid, false); err != nil {
		return err
	}
	if r.canRead() {
		return &ParseError{Key: keyExpectedSeparator, Cursor: r.pos}
	}
	return nil
}

func parseFloatRange(word string) (*bounds, *ParseError) {
	r := &selReader{input: word}
	return r.parseRange(parseFloatEnd, keyDoubleInvalid, false)
}

func checkFunctionSyntax(word string) *ParseError {
	offset := 0
	tag := word
	if strings.HasPrefix(word, "#") {
		tag, offset = word[1:], 1
	}
	_, n, ok := readIdentifier(tag)
	if !ok {
		return &ParseError{Key: keyIDInvalid, Cursor: offset}
	}
	if n < len(tag) {
		return &ParseError{Key: keyExpectedSeparator, Cursor: offset + n}
	}
	return nil
}

func checkBiomeArg(word string) *ParseError {
	if strings.HasPrefix(word, "#") {
		tag := registry.Qualify(word[1:])
		if !registry.BiomeTagExists(tag) {
			return &ParseError{Key: resourceTagNotFoundKey, With: []string{tag, biomeRegistry}, Cursor: len(word)}
		}
		return nil
	}
	r, ok := registry.Get(biomeRegistry)
	if ok && r.ID(registry.Qualify(word)) >= 0 {
		return nil
	}
	return &ParseError{Key: resourceNotFoundKey, With: []string{registry.Qualify(word), biomeRegistry}, Cursor: len(word)}
}

type execContext struct {
	pos      player.Position
	dim      string
	executor Entity
	hasExec  bool
	eyes     bool
	stores   []storeFn
}

type storeFn func(success bool, result int32) error

var errStoreThrew = errors.New("execute store threw")

func (ctx *execContext) report(success bool, result int32) error {
	for _, store := range ctx.stores {
		if err := store(success, result); err != nil {
			return err
		}
	}
	return nil
}

func newExecContext(src Source, stores []storeFn) execContext {
	ctx := execContext{
		pos:    src.Position(),
		dim:    src.DimensionName(),
		stores: stores,
	}
	if e := src.SelfEntity(); e != nil {
		ctx.executor = e
		ctx.hasExec = true
	}
	return ctx
}

func (ctx *execContext) commandContext(forked bool) Context {
	return Context{
		Pos:      ctx.pos,
		HasPos:   true,
		Dim:      ctx.dim,
		HasDim:   true,
		Executor: ctx.executor,
		Eyes:     ctx.eyes,
		Quiet:    forked,
	}
}

func (ctx *execContext) view(src Source) (Source, bool) {
	return src.InContext(ctx.commandContext(false))
}

func (ctx *execContext) anchorPoint() player.Position {
	if ctx.eyes && ctx.hasExec {
		p := ctx.pos
		p.Y += ctx.executor.EyePosition().Y - ctx.executor.Position().Y
		return p
	}
	return ctx.pos
}

func resolveOptionalEntities(src Source, word string) []Entity {
	sel, err := parsedSelector(word, src.PermLevel() >= PermLevelGamemasters)
	if err != nil {
		return nil
	}
	return sel.findEntities(src)
}

func selectorArgAt(tokens []Token, at int) (string, int) {
	if at >= len(tokens) {
		return "", 1
	}
	span, _ := scanSelector(tokens[at:], tokenText)
	return joinSelector(tokens[at : at+span]).text, span
}

func resolveRequiredEntities(src Source, word string) ([]Entity, string) {
	sel, err := parsedSelector(word, src.PermLevel() >= PermLevelGamemasters)
	if err != nil {
		return nil, argumentEntityNotFoundKey
	}
	found := sel.findEntities(src)
	if len(found) == 0 {
		return nil, argumentEntityNotFoundKey
	}
	return found, ""
}

func scaleBetween(from, to string) float64 {
	scaleOf := func(name string) float64 {
		if name == world.NetherName {
			return 8
		}
		return 1
	}
	return scaleOf(from) / scaleOf(to)
}

func refuseStep(view Source, forked bool, key string, with ...protocol.Text) error {
	if forked {
		return nil
	}
	return refuse(view, key, with...)
}

func expectOver(src Source, ctxs []execContext, want condWant, used int, numeric bool, test func(view Source) condAnswer) ([]execContext, *condAsk) {
	record := used >= want.words
	ask := &condAsk{expected: want.expected, numeric: numeric}
	next := ask.nextBuf[:0]
	if len(ctxs) <= 1 {
		ask.asked, ask.answers = ask.askedBuf[:0], ask.answersBuf[:0]
	} else {
		next = make([]execContext, 0, len(ctxs))
	}
	for _, ctx := range ctxs {
		view, ok := ctx.view(src)
		if !ok {
			continue
		}
		ans := test(view)
		if record {
			ask.asked = append(ask.asked, ctx)
			ask.answers = append(ask.answers, ans)
		}
		if ans.throwKey == "" && ans.passed == want.expected {
			next = append(next, ctx)
		}
	}
	return next, ask
}

func stepFork(src Source, ctxs []execContext, word string, settle func(*execContext, Entity)) ([]execContext, int, error) {
	limit := forkLimit(src)
	var next []execContext
	for _, ctx := range ctxs {
		view, ok := ctx.view(src)
		if !ok {
			continue
		}
		found := resolveOptionalEntities(view, word)
		if len(next)+len(found) >= limit {
			return nil, 0, errForkLimit
		}
		next = slices.Grow(next, max(len(found), len(ctxs)-len(next)))
		for _, entity := range found {
			next = append(next, ctx)
			settle(&next[len(next)-1], entity)
		}
	}
	return next, 0, nil
}

var errForkLimit = errors.New("execute fork limit reached")

func forkLimit(src Source) int {
	return int(src.IntRule(world.RuleMaxCommandForks))
}

func forkLimitReached(src Source, forked bool, limit int) error {
	src.Debug("execute chain stopped: fork limit reached", "limit", limit)
	if forked {
		return nil
	}
	n := int64(limit)
	return refuse(src, forkLimitKey, protocol.Text{Number: &n})
}

func runExecute(src Source, input string, args []string) error {
	f := topFrame(src)
	err := f.finish(runExecuteIn(src, input, args, nil, f, false))
	if errors.Is(err, errStoreThrew) {
		return refuse(src, "command.failed")
	}
	return err
}

func runExecuteIn(src Source, input string, args []string, stores []storeFn, f *frame, ret bool) error {
	return walkExecute(src, input, args, Tokenize(input), f, ret, []execContext{newExecContext(src, stores)}, false, 0)
}

func walkExecute(src Source, input string, args []string, tokens []Token, f *frame, ret bool, ctxs []execContext, forked bool, i int) error {
	limit := forkLimit(src)
	var (
		last       *condAsk
		lastForked bool
	)
	for i < len(args) {
		if !f.run.spend() {
			return nil
		}
		rest := args[i:]
		at := 1 + i
		var (
			next  []execContext
			used  int
			split bool
			ask   *condAsk
			err   error
		)
		switch rest[0] {
		case "run":
			return executeRun(src, ctxs, forked, rest[1:], input, tokens, at+1, f, ret)
		case "as":
			next, used, err = stepAs(src, ctxs, rest, tokens, at)
			split = true
		case "at":
			next, used, err = stepAt(src, ctxs, rest, tokens, at)
			split = true
		case "positioned":
			next, used, split, err = stepPositioned(src, ctxs, forked, rest, tokens, at)
		case "rotated":
			next, used, split, err = stepRotated(src, ctxs, forked, rest, tokens, at)
		case "facing":
			next, used, split, err = stepFacing(src, ctxs, forked, rest, tokens, at)
		case "align":
			next, used, err = stepAlign(src, ctxs, forked, rest)
		case "anchored":
			next, used, err = stepAnchored(src, ctxs, forked, rest)
		case "in":
			next, used, err = stepIn(src, ctxs, forked, rest)
		case "summon":
			next, used, err = stepSummon(src, ctxs, forked, rest)
		case "on":
			next, used, err = stepOn(src, ctxs, forked, rest)
			split = true
		case "if", "unless":
			if len(rest) > 2 && rest[1] == "function" {
				return scheduleFunctionTest(src, ctxs, rest[0] == "if", rest[2], f, func(passed []execContext) error {
					if len(passed) == 0 {
						if ret {
							return f.returnValue(false, 0)
						}
						return nil
					}
					return walkExecute(src, input, args, tokens, f, ret, passed, true, i+3)
				})
			}
			next, used, ask, err = stepConditional(src, ctxs, forked, rest[0] == "if", rest, tokens, at)
			split = true
		case "store":
			next, used, err = stepStore(src, ctxs, forked, rest, tokens, at)
		default:
			src.Debug("execute walk left its tree", "step", rest[0])
			return nil
		}
		if errors.Is(err, errForkLimit) {
			return forkLimitReached(src, forked || split, limit)
		}
		if err != nil {
			return err
		}
		terminal := i+used >= len(args)
		if ask != nil && terminal {
			last = ask
			lastForked = forked
		}
		if !terminal && len(next) >= limit {
			return forkLimitReached(src, forked || split, limit)
		}
		if len(next) == 0 {
			if last != nil {
				return answerConditional(src, returningAsk(last, f, ret), lastForked)
			}
			if ret {
				return f.returnValue(false, 0)
			}
			return nil
		}
		ctxs = next
		forked = forked || split
		i += used
	}
	if last == nil {
		src.Debug("execute chain ended without a conditional to answer")
		return nil
	}
	return answerConditional(src, returningAsk(last, f, ret), lastForked)
}

func executeRun(src Source, ctxs []execContext, forked bool, tail []string, input string, tokens []Token, tailAt int, f *frame, ret bool) error {
	if len(tail) == 0 {
		src.Debug("execute run without a command")
		return nil
	}
	cmd, ok := LookupSource(src, tail[0])
	if !ok || cmd.Run == nil {
		src.Debug("execute run names nothing runnable", "word", tail[0])
		return nil
	}
	tailInput := input
	if tailAt < len(tokens) {
		tailInput = input[tokens[tailAt].Start:]
	}
	plain := cmd.Name != "execute" && cmd.Name != "function" && cmd.Name != "return"
	if ret && plain {
		ctxs = ctxs[:1]
		ctxs[0].stores = append(slices.Clip(ctxs[0].stores), f.returnValue)
	}
	for _, ctx := range ctxs {
		view, ok := src.InContext(ctx.commandContext(forked))
		if !ok {
			continue
		}
		if !plain {
			if cmd.Name == "execute" && !f.run.spend() {
				return nil
			}
			ctx := ctx
			cb := func(success bool, result int32) error {
				reportResult(src, success, result)
				return ctx.report(success, result)
			}
			var err error
			switch cmd.Name {
			case "execute":
				err = runExecuteIn(view, tailInput, tail[1:], ctx.stores, f, ret)
			case "function":
				err = runFunctionIn(view, tailInput, tail[1:], f, cb, ret)
			case "return":
				err = runReturnIn(view, tailInput, tail[1:], f, cb)
			}
			if err != nil && !errors.Is(err, ErrRefused) {
				return err
			}
			continue
		}
		if !f.run.spend() {
			return nil
		}
		result, err := cmd.Exec(view, tailInput, tail[1:])
		reportResult(src, err == nil, result)
		if serr := ctx.report(err == nil, result); serr != nil {
			return serr
		}
		if err != nil && !errors.Is(err, ErrRefused) {
			return err
		}
	}
	return nil
}

func returningAsk(ask *condAsk, f *frame, ret bool) *condAsk {
	if !ret || len(ask.asked) == 0 {
		return ask
	}
	first := ask.asked[0]
	first.stores = append(slices.Clip(first.stores), f.returnValue)
	return &condAsk{expected: ask.expected, numeric: ask.numeric,
		asked: []execContext{first}, answers: ask.answers[:1]}
}

type ResultSink interface {
	Result(success bool, result int32)
}

func reportResult(src Source, success bool, result int32) {
	if sink, ok := src.(ResultSink); ok {
		sink.Result(success, result)
	}
}

func answerConditional(src Source, ask *condAsk, forked bool) error {
	var last error
	for i := range ask.asked {
		view, ok := ask.asked[i].view(src)
		if !ok {
			continue
		}
		result, ok, err := answerOne(view, ask, ask.answers[i], forked)
		reportResult(src, ok && err == nil, result)
		if serr := ask.asked[i].report(result > 0, result); serr != nil {
			return serr
		}
		if err != nil || result > 0 {
			last = err
		}
	}
	return last
}

func answerOne(view Source, ask *condAsk, ans condAnswer, forked bool) (int32, bool, error) {
	if ans.throwKey != "" {
		if forked {
			return 0, false, nil
		}
		return 0, false, refuse(view, ans.throwKey, ans.throwWith...)
	}
	if ask.numeric {
		if ask.expected {
			if ans.passed {
				count := int64(ans.count)
				return int32(ans.count), true, view.Feedback(conditionalPassCountKey, protocol.Text{Number: &count})
			}
			if forked {
				return 0, false, nil
			}
			return 0, false, refuse(view, conditionalFailKey)
		}
		if !ans.passed {
			return 1, true, view.Feedback(conditionalPassKey)
		}
		if forked {
			return 0, false, nil
		}
		count := int64(ans.count)
		return 0, false, refuse(view, conditionalFailCountKey, protocol.Text{Number: &count})
	}
	if ans.passed == ask.expected {
		return 1, true, view.Feedback(conditionalPassKey)
	}
	if forked {
		return 0, false, nil
	}
	return 0, false, refuse(view, conditionalFailKey)
}

func stepAs(src Source, ctxs []execContext, rest []string, tokens []Token, at int) ([]execContext, int, error) {
	word, span := selectorArgAt(tokens, at+1)
	next, _, err := stepFork(src, ctxs, word, func(c *execContext, e Entity) {
		c.executor = e
		c.hasExec = true
	})
	return next, 1 + span, err
}

func stepAt(src Source, ctxs []execContext, rest []string, tokens []Token, at int) ([]execContext, int, error) {
	word, span := selectorArgAt(tokens, at+1)
	next, _, err := stepFork(src, ctxs, word, func(c *execContext, e Entity) {
		c.pos = e.Position()
		c.dim = e.DimensionName()
	})
	return next, 1 + span, err
}

func stepPositioned(src Source, ctxs []execContext, forked bool, rest []string, tokens []Token, at int) ([]execContext, int, bool, error) {
	switch rest[1] {
	case "as":
		word, span := selectorArgAt(tokens, at+2)
		next, _, err := stepFork(src, ctxs, word, func(c *execContext, e Entity) {
			p := e.Position()
			c.pos.X, c.pos.Y, c.pos.Z = p.X, p.Y, p.Z
		})
		return next, 2 + span, true, err
	case "over":
		next := make([]execContext, 0, len(ctxs))
		for _, ctx := range ctxs {
			view, ok := ctx.view(src)
			if !ok {
				continue
			}
			x, z := rules.BlockOf(ctx.pos.X), rules.BlockOf(ctx.pos.Z)
			if !view.BlockLoaded(x, 0, z) {
				if err := refuseStep(view, forked, posUnloadedKey); err != nil {
					return nil, 0, false, err
				}
				continue
			}
			copied := ctx
			copied.pos.Y = float64(view.HeightmapHeight(rest[2], x, z))
			next = append(next, copied)
		}
		return next, 3, false, nil
	default:
		next := make([]execContext, 0, len(ctxs))
		for _, ctx := range ctxs {
			view, ok := ctx.view(src)
			if !ok {
				continue
			}
			x, y, z, ok := resolveVec3(view, rest[1:4])
			if !ok {
				src.Debug("execute positioned arguments did not parse", "args", rest[1:4])
				continue
			}
			copied := ctx
			copied.pos = player.Position{X: x, Y: y, Z: z, Yaw: copied.pos.Yaw, Pitch: copied.pos.Pitch}
			copied.eyes = false
			next = append(next, copied)
		}
		return next, 4, false, nil
	}
}

func stepRotated(src Source, ctxs []execContext, forked bool, rest []string, tokens []Token, at int) ([]execContext, int, bool, error) {
	switch rest[1] {
	case "as":
		word, span := selectorArgAt(tokens, at+2)
		next, _, err := stepFork(src, ctxs, word, func(c *execContext, e Entity) {
			c.pos.Yaw = e.Position().Yaw
			c.pos.Pitch = e.Position().Pitch
		})
		return next, 2 + span, true, err
	default:
		next := make([]execContext, 0, len(ctxs))
		for _, ctx := range ctxs {
			yaw, pitch, ok := parseRotation(rest[1:3])
			if !ok {
				src.Debug("execute rotated arguments did not parse", "args", rest[1:3])
				continue
			}
			copied := ctx
			copied.pos.Yaw = float32(yaw.resolve(float64(ctx.pos.Yaw)))
			copied.pos.Pitch = float32(pitch.resolve(float64(ctx.pos.Pitch)))
			next = append(next, copied)
		}
		return next, 3, false, nil
	}
}

func stepFacing(src Source, ctxs []execContext, forked bool, rest []string, tokens []Token, at int) ([]execContext, int, bool, error) {
	if rest[1] != "entity" {
		next := make([]execContext, 0, len(ctxs))
		for _, ctx := range ctxs {
			view, ok := ctx.view(src)
			if !ok {
				continue
			}
			x, y, z, ok := resolveVec3(view, rest[1:4])
			if !ok {
				src.Debug("execute facing arguments did not parse", "args", rest[1:4])
				continue
			}
			yaw, pitch := lookAnglesFrom(ctx.anchorPoint(), player.Position{X: x, Y: y, Z: z})
			copied := ctx
			copied.pos.Yaw, copied.pos.Pitch = yaw, pitch
			next = append(next, copied)
		}
		return next, 4, false, nil
	}
	word, span := selectorArgAt(tokens, at+2)
	anchor := rest[2+span]
	limit := forkLimit(src)
	next := make([]execContext, 0, len(ctxs))
	for _, ctx := range ctxs {
		view, ok := ctx.view(src)
		if !ok {
			continue
		}
		bodies, notFound := resolveRequiredEntities(view, word)
		if len(next)+len(bodies) >= limit {
			return nil, 3 + span, true, errForkLimit
		}
		if notFound != "" {
			continue
		}
		for _, entity := range bodies {
			to := entity.Position()
			if anchor == "eyes" {
				to = entity.EyePosition()
			}
			yaw, pitch := lookAnglesFrom(ctx.anchorPoint(), to)
			copied := ctx
			copied.pos.Yaw, copied.pos.Pitch = yaw, pitch
			next = append(next, copied)
		}
	}
	return next, 3 + span, true, nil
}

func stepAlign(src Source, ctxs []execContext, forked bool, rest []string) ([]execContext, int, error) {
	next := make([]execContext, 0, len(ctxs))
	for _, ctx := range ctxs {
		copied := ctx
		for _, axis := range rest[1] {
			switch axis {
			case 'x':
				copied.pos.X = float64(rules.BlockOf(copied.pos.X))
			case 'y':
				copied.pos.Y = float64(rules.BlockOf(copied.pos.Y))
			case 'z':
				copied.pos.Z = float64(rules.BlockOf(copied.pos.Z))
			}
		}
		next = append(next, copied)
	}
	return next, 2, nil
}

func stepAnchored(src Source, ctxs []execContext, forked bool, rest []string) ([]execContext, int, error) {
	next := make([]execContext, 0, len(ctxs))
	for _, ctx := range ctxs {
		copied := ctx
		copied.eyes = rest[1] == "eyes"
		next = append(next, copied)
	}
	return next, 2, nil
}

func stepIn(src Source, ctxs []execContext, forked bool, rest []string) ([]execContext, int, error) {
	dim := registry.Qualify(rest[1])
	if !dimensionKnown(src, dim) {
		for _, ctx := range ctxs {
			view, ok := ctx.view(src)
			if !ok {
				continue
			}
			if err := refuseStep(view, forked, dimensionInvalidKey, protocol.Text{Text: dim}); err != nil {
				return nil, 0, err
			}
		}
		return nil, 2, nil
	}
	next := make([]execContext, 0, len(ctxs))
	for _, ctx := range ctxs {
		copied := ctx
		if copied.dim != dim {
			scale := scaleBetween(copied.dim, dim)
			copied.pos.X *= scale
			copied.pos.Z *= scale
		}
		copied.dim = dim
		next = append(next, copied)
	}
	return next, 2, nil
}

func stepSummon(src Source, ctxs []execContext, forked bool, rest []string) ([]execContext, int, error) {
	name, ok := parseResourceLocation(rest[1])
	next := make([]execContext, 0, len(ctxs))
	if !ok || !entityTypeExists(name) || !entityTypeSummonable(name) {
		for _, ctx := range ctxs {
			view, ok := ctx.view(src)
			if !ok {
				continue
			}
			if err := refuseStep(view, forked, summonNotSummonableKey, protocol.Text{Text: registry.Qualify(rest[1])}); err != nil {
				return nil, 0, err
			}
		}
		return nil, 2, nil
	}
	kind := summonKindOf(name)
	if kind == summonNone {
		for _, ctx := range ctxs {
			view, ok := ctx.view(src)
			if !ok {
				continue
			}
			if err := refuseStep(view, forked, summonFailedKey); err != nil {
				return nil, 0, err
			}
		}
		return nil, 2, nil
	}
	for _, ctx := range ctxs {
		view, ok := ctx.view(src)
		if !ok {
			continue
		}
		copied := ctx
		var body Entity
		var id uuid.UUID
		var made bool
		var err error
		if kind == summonItem {
			_, id, err = view.SummonItem(ctx.pos.X, ctx.pos.Y, ctx.pos.Z, protocol.ItemStack{}, 10, false, nil)
			made = true
		} else {
			_, id, _, made, err = summonBody(view, name, kind, ctx.pos.X, ctx.pos.Y, ctx.pos.Z, nil, nil, nil, false)
		}
		if made && err == nil {
			if found := view.Entities(EntityQuery{UUID: &id}); len(found) > 0 {
				body = found[0]
			}
		}
		if body != nil {
			copied.executor = body
			copied.hasExec = true
		} else {
			if err := refuseStep(view, forked, summonFailedKey); err != nil {
				return nil, 0, err
			}
			continue
		}
		next = append(next, copied)
	}
	return next, 2, nil
}

func stepOn(src Source, ctxs []execContext, forked bool, rest []string) ([]execContext, int, error) {
	limit := forkLimit(src)
	next := make([]execContext, 0, len(ctxs))
	for _, ctx := range ctxs {
		if !ctx.hasExec {
			continue
		}
		rel, ok := ctx.executor.(Related)
		if !ok {
			continue
		}
		found := rel.Relation(rest[1])
		if len(next)+len(found) >= limit {
			return nil, 0, errForkLimit
		}
		for _, e := range found {
			copied := ctx
			copied.executor = e
			next = append(next, copied)
		}
	}
	return next, 2, nil
}

type condAnswer struct {
	passed    bool
	count     int
	throwKey  string
	throwWith []protocol.Text
}

type condAsk struct {
	expected   bool
	numeric    bool
	asked      []execContext
	answers    []condAnswer
	askedBuf   [1]execContext
	answersBuf [1]condAnswer
	nextBuf    [1]execContext
}

type condWant struct {
	expected bool
	words    int
}

func stepConditional(src Source, ctxs []execContext, forked bool, expected bool, rest []string, tokens []Token, at int) ([]execContext, int, *condAsk, error) {
	want := condWant{expected: expected, words: len(rest)}
	switch rest[1] {
	case "entity":
		word, span := selectorArgAt(tokens, at+2)
		next, ask := expectOver(src, ctxs, want, 2+span, true, func(view Source) condAnswer {
			found := resolveOptionalEntities(view, word)
			return condAnswer{passed: len(found) > 0, count: len(found)}
		})
		return next, 2 + span, ask, nil
	case "block":
		coords := rest[2:5]
		span := blockSpanCount(rest[5:])
		pred := wordsInTokens(tokens, rest, 5, span)
		pos, posOK := parseBlockPos(coords)
		predicate, predOK := parseBlockPredicate(pred)
		next, ask := expectOver(src, ctxs, want, 5+span, false, func(view Source) condAnswer {
			if !posOK {
				src.Debug("execute if block position did not parse", "args", coords)
				return condAnswer{}
			}
			x, y, z := pos.block(view)
			if !view.BlockLoaded(x, y, z) {
				return condAnswer{throwKey: posUnloadedKey}
			}
			state := view.BlockAt(x, y, z)
			if !predOK {
				src.Debug("execute if block predicate did not parse", "predicate", pred)
				return condAnswer{}
			}
			return condAnswer{passed: predicate.matches(view, x, y, z, state)}
		})
		return next, 5 + span, ask, nil
	case "blocks":
		startW, endW, destW := rest[2:5], rest[5:8], rest[8:11]
		skipAir := rest[11] == "masked"
		start, startOK := parseBlockPos(startW)
		end, endOK := parseBlockPos(endW)
		dest, destOK := parseBlockPos(destW)
		next, ask := expectOver(src, ctxs, want, 12, true, func(view Source) condAnswer {
			if !startOK {
				src.Debug("execute if blocks start did not parse", "args", startW)
				return condAnswer{}
			}
			sx, sy, sz := start.block(view)
			if !view.BlockLoaded(sx, sy, sz) {
				return condAnswer{throwKey: posUnloadedKey}
			}
			if !endOK {
				src.Debug("execute if blocks end did not parse", "args", endW)
				return condAnswer{}
			}
			ex, ey, ez := end.block(view)
			if !view.BlockLoaded(ex, ey, ez) {
				return condAnswer{throwKey: posUnloadedKey}
			}
			if !destOK {
				src.Debug("execute if blocks destination did not parse", "args", destW)
				return condAnswer{}
			}
			dx0, dy0, dz0 := dest.block(view)
			if !view.BlockLoaded(dx0, dy0, dz0) {
				return condAnswer{throwKey: posUnloadedKey}
			}
			loX, hiX := min(sx, ex), max(sx, ex)
			loY, hiY := min(sy, ey), max(sy, ey)
			loZ, hiZ := min(sz, ez), max(sz, ez)
			area := int64(hiX-loX+1) * int64(hiY-loY+1) * int64(hiZ-loZ+1)
			if area > maxIfBlocksArea {
				capN, areaN := int64(maxIfBlocksArea), area
				return condAnswer{
					throwKey:  blocksTooBigKey,
					throwWith: []protocol.Text{{Number: &capN}, {Number: &areaN}},
				}
			}
			offX, offY, offZ := dx0-loX, dy0-loY, dz0-loZ
			count := 0
			for z := loZ; z <= hiZ; z++ {
				for y := loY; y <= hiY; y++ {
					for x := loX; x <= hiX; x++ {
						source := view.BlockAt(x, y, z)
						if skipAir && source == airState {
							continue
						}
						if source != view.BlockAt(x+offX, y+offY, z+offZ) {
							return condAnswer{}
						}
						if !sameBlockEntity(view, x, y, z, x+offX, y+offY, z+offZ) {
							return condAnswer{}
						}
						count++
					}
				}
			}
			return condAnswer{passed: true, count: count}
		})
		return next, 12, ask, nil
	case "data":
		return stepDataConditional(src, ctxs, want, rest, tokens, at)
	case "predicate":
		text, span := itemPredicateText(tokens, at+2)
		cond, err := parsePredicate(text, nil)
		next, ask := expectOver(src, ctxs, want, 2+span, false, func(view Source) condAnswer {
			if err != nil {
				return condAnswer{}
			}
			ctx := rules.LootContext{}
			if self := view.SelfEntity(); self != nil {
				ctx.This = lootEntityOf(self)
			}
			fillLootWorld(&ctx, view, view.Position())
			return condAnswer{passed: rules.TestLootCondition(cond, &ctx, view.Random())}
		})
		return next, 2 + span, ask, nil
	case "dimension":
		dim := registry.Qualify(rest[2])
		next, ask := expectOver(src, ctxs, want, 3, false, func(view Source) condAnswer {
			if !dimensionKnown(src, dim) {
				return condAnswer{throwKey: dimensionInvalidKey, throwWith: []protocol.Text{{Text: dim}}}
			}
			return condAnswer{passed: view.DimensionName() == dim}
		})
		return next, 3, ask, nil
	case "loaded":
		next, ask := expectOver(src, ctxs, want, 5, false, func(view Source) condAnswer {
			x, y, z, ok := resolveBlockPos(view, rest[2:5])
			if !ok {
				src.Debug("execute if loaded position did not parse", "args", rest[2:5])
				return condAnswer{}
			}
			return condAnswer{passed: view.BlockLoaded(x, y, z)}
		})
		return next, 5, ask, nil
	case "biome":
		coords, biomeWord := rest[2:5], rest[5]
		next, ask := expectOver(src, ctxs, want, 6, false, func(view Source) condAnswer {
			x, y, z, ok := resolveBlockPos(view, coords)
			if !ok {
				src.Debug("execute if biome position did not parse", "args", coords)
				return condAnswer{}
			}
			if !view.BlockLoaded(x, y, z) {
				return condAnswer{throwKey: posUnloadedKey}
			}
			biome := view.BiomeAt(x, y, z)
			if strings.HasPrefix(biomeWord, "#") {
				return condAnswer{passed: registry.BiomeInTag(biome, registry.Qualify(biomeWord[1:]))}
			}
			return condAnswer{passed: biome == registry.Qualify(biomeWord)}
		})
		return next, 6, ask, nil
	case "score":
		return stepScoreConditional(src, ctxs, want, rest, tokens, at)
	case "stopwatch":
		id, ok := parseResourceLocation(rest[2])
		if !ok {
			src.Debug("execute if stopwatch id is not a resource location", "id", rest[2])
			return nil, 4, nil, nil
		}
		secondsRange, err := parseFloatRange(rest[3])
		if err != nil {
			src.Debug("execute if stopwatch range did not parse", "range", rest[3])
			return nil, 4, nil, nil
		}
		next, ask := expectOver(src, ctxs, want, 4, false, func(view Source) condAnswer {
			seconds, ok := view.StopwatchSeconds(id)
			if !ok {
				return condAnswer{throwKey: stopwatchDoesNotExistKey, throwWith: []protocol.Text{{Text: id}}}
			}
			return condAnswer{passed: secondsRange.Matches(seconds)}
		})
		return next, 4, ask, nil
	case "items", "slots":
		return stepItemsConditional(src, ctxs, want, rest, tokens, at)
	}
	src.Debug("execute conditional names a test this server does not answer", "test", rest[1])
	return nil, 2, nil, nil
}

func stepDataConditional(src Source, ctxs []execContext, want condWant, rest []string, tokens []Token, at int) ([]execContext, int, *condAsk, error) {
	switch rest[2] {
	case "block":
		coords := rest[3:6]
		pos, posOK := parseBlockPos(coords)
		return dataConditionalOverPath(src, ctxs, want, rest[6:], tokens, ownedData(func(view Source) (nbt.CompoundTag, condAnswer) {
			if !posOK {
				src.Debug("execute if data position did not parse", "args", coords)
				return nil, condAnswer{}
			}
			x, y, z := pos.block(view)
			if !view.BlockLoaded(x, y, z) {
				return nil, condAnswer{throwKey: posUnloadedKey}
			}
			if !view.InWorldBounds(x, y, z) {
				return nil, condAnswer{throwKey: posOutOfWorldKey}
			}
			tag, has := view.BlockEntityTagAt(x, y, z)
			if !has {
				return nil, condAnswer{throwKey: dataBlockInvalidKey}
			}
			return tag, condAnswer{}
		}), 6)
	case "entity":
		word, span := selectorArgAt(tokens, at+3)
		return dataConditionalOverPath(src, ctxs, want, rest[3+span:], tokens, ownedData(func(view Source) (nbt.CompoundTag, condAnswer) {
			bodies, notFound := resolveRequiredEntities(view, word)
			if notFound != "" {
				return nil, condAnswer{throwKey: notFound}
			}
			if len(bodies) == 0 {
				return nil, condAnswer{throwKey: argumentEntityNotFoundKey}
			}
			tagged, ok := bodies[0].(DataTarget)
			if !ok {
				return nil, condAnswer{}
			}
			tag, has := tagged.DataTag()
			if !has {
				return nil, condAnswer{}
			}
			return tag, condAnswer{}
		}), 3+span)
	default:
		id := rest[3]
		return dataConditionalOverPath(src, ctxs, want, rest[4:], tokens, func(view Source, count func(nbt.CompoundTag) int) (int, condAnswer) {
			n := 0
			view.ReadCommandStorage(id, func(storage nbt.CompoundTag) { n = count(storage) })
			return n, condAnswer{}
		}, 4)
	}
}

func ownedData(read func(Source) (nbt.CompoundTag, condAnswer)) func(Source, func(nbt.CompoundTag) int) (int, condAnswer) {
	return func(view Source, count func(nbt.CompoundTag) int) (int, condAnswer) {
		data, answer := read(view)
		if answer.throwKey != "" {
			return 0, answer
		}
		return count(data), condAnswer{}
	}
}

func dataConditionalOverPath(src Source, ctxs []execContext, want condWant, rest []string, tokens []Token, read func(src Source, count func(nbt.CompoundTag) int) (int, condAnswer), base int) ([]execContext, int, *condAsk, error) {
	span := pathSpanOf(rest)
	path, err := parseNBTPath(wordsInTokens(tokens, rest, 0, span))
	if err != nil {
		src.Debug("execute if data path did not parse", "path", rest[:span])
		next, ask := expectOver(src, ctxs, want, base+span, true, func(Source) condAnswer {
			return condAnswer{}
		})
		return next, base + span, ask, nil
	}
	next, ask := expectOver(src, ctxs, want, base+span, true, func(view Source) condAnswer {
		count, answer := read(view, func(data nbt.CompoundTag) int { return path.countMatching(data) })
		if answer.throwKey != "" {
			return answer
		}
		return condAnswer{passed: count > 0, count: count}
	})
	return next, base + span, ask, nil
}

func stepScoreConditional(src Source, ctxs []execContext, want condWant, rest []string, tokens []Token, at int) ([]execContext, int, *condAsk, error) {
	targetWord, s1 := selectorArgAt(tokens, at+2)
	targetObj := rest[2+s1]
	cmp := rest[3+s1]
	if cmp == "matches" {
		scoreRange := readIntRange(rest[4+s1])
		if scoreRange == nil {
			src.Debug("execute if score range did not parse", "range", rest[4+s1])
			return nil, 5 + s1, nil, nil
		}
		next, ask := expectOver(src, ctxs, want, 5+s1, false, func(view Source) condAnswer {
			target, ans, ok := scoreRef(view, targetWord, targetObj)
			if !ok {
				return ans
			}
			score, has := view.Scoreboard().Score(target, targetObj)
			return condAnswer{passed: has && scoreRange.Matches(float64(score.Value))}
		})
		return next, 5 + s1, ask, nil
	}
	sourceWord, s2 := selectorArgAt(tokens, at+4+s1)
	sourceObj := rest[4+s1+s2]
	compare := scoreOperator(cmp)
	next, ask := expectOver(src, ctxs, want, 5+s1+s2, false, func(view Source) condAnswer {
		target, ans, ok := scoreRef(view, targetWord, targetObj)
		if !ok {
			return ans
		}
		source, ans, ok := scoreRef(view, sourceWord, sourceObj)
		if !ok {
			return ans
		}
		a, okA := view.Scoreboard().Score(target, targetObj)
		b, okB := view.Scoreboard().Score(source, sourceObj)
		return condAnswer{passed: okA && okB && compare(a.Value, b.Value)}
	})
	return next, 5 + s1 + s2, ask, nil
}

func scoreRef(view Source, word, objective string) (holder string, ans condAnswer, ok bool) {
	board := view.Scoreboard()
	if strings.HasPrefix(word, "#") {
		if _, found := board.Objective(objective); !found {
			return "", condAnswer{throwKey: objectiveNotFoundKey, throwWith: []protocol.Text{{Text: objective}}}, false
		}
		return word, condAnswer{}, true
	}
	holders, key := scoreHolders(view, board, word, false)
	if key != "" {
		return "", condAnswer{throwKey: key}, false
	}
	if _, found := board.Objective(objective); !found {
		return "", condAnswer{throwKey: objectiveNotFoundKey, throwWith: []protocol.Text{{Text: objective}}}, false
	}
	if len(holders) == 0 {
		return "", condAnswer{}, false
	}
	return holders[0].Name, condAnswer{}, true
}

func scoreOperator(op string) func(a, b int32) bool {
	switch op {
	case "=":
		return func(a, b int32) bool { return a == b }
	case "<":
		return func(a, b int32) bool { return a < b }
	case "<=":
		return func(a, b int32) bool { return a <= b }
	case ">":
		return func(a, b int32) bool { return a > b }
	default:
		return func(a, b int32) bool { return a >= b }
	}
}

func stepItemsConditional(src Source, ctxs []execContext, want condWant, rest []string, tokens []Token, at int) ([]execContext, int, *condAsk, error) {
	countSlots := rest[1] == "slots"
	block := rest[2] == "block"
	var word string
	slotsAt := 6
	if !block {
		var span int
		word, span = selectorArgAt(tokens, at+3)
		slotsAt = 3 + span
	}
	sourceSpan := min(spanCount(tokens[at+slotsAt:], tokenText, true, false), len(tokens)-at-slotsAt)
	source, _, perr := parseSlotSource(joinSelector(tokens[at+slotsAt : at+slotsAt+sourceSpan]).text)
	test, predSpan := itemsConditionalTest(countSlots, tokens, at+slotsAt+sourceSpan)
	arity := slotsAt + sourceSpan + predSpan
	if !block {
		next, ask := expectOver(src, ctxs, want, arity, true, func(view Source) condAnswer {
			found, notFound := resolveRequiredEntities(view, word)
			if notFound != "" {
				return condAnswer{throwKey: notFound}
			}
			if perr != nil {
				return condAnswer{}
			}
			count := 0
			for _, entity := range found {
				for _, stack := range slotSourceStacks(view, source, func(name string) []rules.SlotAccess { return entitySlotAccess(entity, name) }) {
					count += test(stack)
				}
			}
			return condAnswer{passed: count > 0, count: count}
		})
		return next, arity, ask, nil
	}
	coords := rest[3:6]
	next, ask := expectOver(src, ctxs, want, arity, true, func(view Source) condAnswer {
		x, y, z, ok := resolveBlockPos(view, coords)
		if !ok {
			src.Debug("execute items or slots position did not parse", "args", coords)
			return condAnswer{}
		}
		if !view.BlockLoaded(x, y, z) {
			return condAnswer{throwKey: posUnloadedKey}
		}
		size := view.ContainerSizeAt(x, y, z)
		if size == 0 {
			return condAnswer{throwKey: itemSourceNoContainerKey, throwWith: []protocol.Text{
				entityCount(int(x)), entityCount(int(y)), entityCount(int(z)),
			}}
		}
		if perr != nil {
			return condAnswer{}
		}
		count := 0
		for _, stack := range slotSourceStacks(view, source, func(name string) []rules.SlotAccess {
			return blockSlotAccess(view, x, y, z, size, name)
		}) {
			count += test(stack)
		}
		return condAnswer{passed: count > 0, count: count}
	})
	return next, arity, ask, nil
}

func itemsConditionalTest(countSlots bool, tokens []Token, at int) (func(protocol.ItemStack) int, int) {
	if countSlots {
		return func(protocol.ItemStack) int { return 1 }, 0
	}
	span := max(itemStackSpanCount(tokens[at:]), 1)
	if at+span > len(tokens) {
		span = len(tokens) - at
	}
	match, perr := compileItemPredicate(joinSelector(tokens[at : at+span]))
	if perr != nil {
		match = neverClear
	}
	return func(stack protocol.ItemStack) int {
		if match(stack) {
			return int(stack.Count)
		}
		return 0
	}, span
}

func itemPredicateText(tokens []Token, at int) (string, int) {
	span := max(itemStackSpanCount(tokens[at:]), 1)
	if at+span > len(tokens) {
		span = len(tokens) - at
	}
	return joinSelector(tokens[at : at+span]).text, span
}

func stepStore(src Source, ctxs []execContext, forked bool, rest []string, tokens []Token, at int) ([]execContext, int, error) {
	kind := rest[2]
	switch kind {
	case "score":
		word, span := selectorArgAt(tokens, at+3)
		objective := rest[3+span]
		storeResult := rest[1] == "result"
		next := make([]execContext, 0, len(ctxs))
		for _, ctx := range ctxs {
			view, ok := ctx.view(src)
			if !ok {
				continue
			}
			board := view.Scoreboard()
			holders, key := scoreHolders(view, board, word, true)
			if key != "" {
				if err := refuseStep(view, forked, key); err != nil {
					return nil, 0, err
				}
				continue
			}
			if _, ok := board.Objective(objective); !ok {
				if err := refuseStep(view, forked, objectiveNotFoundKey, protocol.Text{Text: objective}); err != nil {
					return nil, 0, err
				}
				continue
			}
			ctx.stores = append(slices.Clip(ctx.stores), func(success bool, result int32) error {
				if errors.Is(board.Store(boardHolders(holders), objective, storedValue(storeResult, success, result)), scoreboard.ErrReadOnlyScore) {
					return errStoreThrew
				}
				return nil
			})
			next = append(next, ctx)
		}
		return next, 4 + span, nil
	case "bossbar":
		id, ok := parseResourceLocation(rest[3])
		if !ok {
			src.Debug("execute store bossbar id did not parse", "id", rest[3])
			return nil, 5, nil
		}
		intoValue := len(rest) > 4 && rest[4] == "value"
		next := make([]execContext, 0, len(ctxs))
		for _, ctx := range ctxs {
			view, ok := ctx.view(src)
			if !ok {
				continue
			}
			if !slices.Contains(view.BossBarIDs(), id) {
				if err := refuseStep(view, forked, bossbarUnknownKey, protocol.Text{Text: id}); err != nil {
					return nil, 0, err
				}
				continue
			}
			storeResult := rest[1] == "result"
			ctx.stores = append(slices.Clip(ctx.stores), func(success bool, result int32) error {
				value := storedValue(storeResult, success, result)
				if intoValue {
					view.SetBossBarValue(id, value)
				} else {
					view.SetBossBarMax(id, value)
				}
				return nil
			})
			next = append(next, ctx)
		}
		return next, 5, nil
	case "block":
		coords := rest[3:6]
		pathSpan := pathSpanOf(rest[6:])
		store := parseNBTStore(rest, tokens, 6, pathSpan)
		next := make([]execContext, 0, len(ctxs))
		for _, ctx := range ctxs {
			view, ok := ctx.view(src)
			if !ok {
				continue
			}
			x, y, z, ok := resolveBlockPos(view, coords)
			if !ok {
				src.Debug("execute store position did not parse", "args", coords)
				continue
			}
			key := ""
			switch {
			case !view.BlockLoaded(x, y, z):
				key = posUnloadedKey
			case !view.InWorldBounds(x, y, z):
				key = posOutOfWorldKey
			default:
				if _, has := view.BlockEntityTagAt(x, y, z); !has {
					key = dataBlockInvalidKey
				}
			}
			if key != "" {
				if err := refuseStep(view, forked, key); err != nil {
					return nil, 0, err
				}
				continue
			}
			target := dataTarget{src: view, kind: dataTargetBlock, x: x, y: y, z: z}
			next = store.attach(next, ctx, target)
		}
		return next, 8 + pathSpan, nil
	case "entity":
		word, span := selectorArgAt(tokens, at+3)
		pathSpan := pathSpanOf(rest[3+span:])
		store := parseNBTStore(rest, tokens, 3+span, pathSpan)
		next := make([]execContext, 0, len(ctxs))
		for _, ctx := range ctxs {
			view, ok := ctx.view(src)
			if !ok {
				continue
			}
			bodies, notFound := resolveRequiredEntities(view, word)
			if notFound != "" {
				if err := refuseStep(view, forked, notFound); err != nil {
					return nil, 0, err
				}
				continue
			}
			target := dataTarget{src: view, kind: dataTargetEntity, entity: bodies[0]}
			if writer, ok := bodies[0].(DataWriter); ok {
				target.writeEntity = writer.SetDataTag
			}
			next = store.attach(next, ctx, target)
		}
		return next, 5 + span + pathSpan, nil
	default:
		pathSpan := pathSpanOf(rest[4:])
		id, _, _ := readIdentifier(rest[3])
		store := parseNBTStore(rest, tokens, 4, pathSpan)
		next := make([]execContext, 0, len(ctxs))
		for _, ctx := range ctxs {
			view, ok := ctx.view(src)
			if !ok {
				continue
			}
			target := dataTarget{src: view, kind: dataTargetStorage, id: id}
			next = store.attach(next, ctx, target)
		}
		return next, 6 + pathSpan, nil
	}
}

type nbtStore struct {
	path        nbtPath
	typeWord    string
	scale       float64
	storeResult bool
	ok          bool
}

func parseNBTStore(rest []string, tokens []Token, at, pathSpan int) nbtStore {
	if at+pathSpan+2 > len(rest) {
		return nbtStore{}
	}
	path, err := parseNBTPath(wordsInTokens(tokens, rest, at, pathSpan))
	if err != nil {
		return nbtStore{}
	}
	scale, perr := readDoubleWord(rest[at+pathSpan+1])
	if perr != nil {
		return nbtStore{}
	}
	return nbtStore{path: path, typeWord: rest[at+pathSpan], scale: scale, storeResult: rest[1] == "result", ok: true}
}

func (s nbtStore) attach(next []execContext, ctx execContext, target dataTarget) []execContext {
	if !s.ok {
		return next
	}
	ctx.stores = append(slices.Clip(ctx.stores), func(success bool, result int32) error {
		value := storedValue(s.storeResult, success, result)
		target.storeData(s.path, scaledTag(s.typeWord, float64(value)*s.scale))
		return nil
	})
	return append(next, ctx)
}

func (t dataTarget) storeData(path nbtPath, tag nbt.Tag) {
	if t.kind == dataTargetStorage {
		_ = t.modifyData(path, path.canSetLive, func(path nbtPath, data nbt.CompoundTag) bool {
			changed, refusal := path.set(data, tag)
			return changed > 0 && refusal == nil
		})
		return
	}

	if t.kind == dataTargetEntity {
		if _, ok := t.entity.(DataTarget); !ok || t.writeEntity == nil {
			return
		}
	}
	data := t.getData()
	if data == nil {
		return
	}
	if _, refusal := path.set(data, tag); refusal != nil {
		return
	}
	if t.kind == dataTargetEntity {
		t.writeEntity(data)
		return
	}
	_ = t.setData(data)
}

func scaledTag(typeWord string, v float64) nbt.Tag {
	switch typeWord {
	case "byte":
		return nbt.Byte(int8(javaDoubleToInt(v)))
	case "short":
		return nbt.Short(int16(javaDoubleToInt(v)))
	case "long":
		return nbt.Long(world.JavaLong(v))
	case "float":
		return nbt.Float(float32(v))
	case "double":
		return nbt.Double(v)
	}
	return nbt.Int(javaDoubleToInt(v))
}

func javaDoubleToInt(v float64) int32 {
	switch {
	case math.IsNaN(v):
		return 0
	case v >= math.MaxInt32:
		return math.MaxInt32
	case v <= math.MinInt32:
		return math.MinInt32
	}
	return int32(v)
}

func storedValue(storeResult, success bool, result int32) int32 {
	if storeResult {
		return result
	}
	if success {
		return 1
	}
	return 0
}

func sameBlockEntity(view Source, x, y, z, dx, dy, dz int32) bool {
	src, has := view.BlockEntityTagAt(x, y, z)
	if !has {
		return true
	}
	dst, dstHas := view.BlockEntityTagAt(dx, dy, dz)
	if !dstHas {
		return false
	}
	return reflect.DeepEqual(withoutPosition(src.Entries()), withoutPosition(dst.Entries()))
}

func withoutPosition(c nbt.Compound) nbt.Compound {
	out := make(nbt.Compound, len(c))
	for k, v := range c {
		if k != "x" && k != "y" && k != "z" {
			out[k] = v
		}
	}
	return out
}
