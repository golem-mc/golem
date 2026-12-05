package command

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/datapack"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

var FunctionCommand = Command{
	Name:  "function",
	Level: PermLevelGamemasters,
	Build: functionNode,
	Run:   runFunction,
}

const (
	functionScheduledKey     = "commands.function.scheduled.single"
	functionScheduledManyKey = "commands.function.scheduled.multiple"
	functionResultKey        = "commands.function.result"
	functionNoFunctionsKey   = "commands.function.scheduled.no_functions"
	functionUnknownKey       = "arguments.function.unknown"
)

const maxFunctionLine = 2000000

func functionNode() *Node {
	path := func() *Node {
		node := pathArg("path")
		node.Executable = true
		return node
	}
	name := &Node{Type: NodeArgument, Name: "name", Parser: ParserFunction, Executable: true,
		Check: checkFunctionSyntax, Suggests: AskServerSuggestion, Completions: functionCompletions}
	name.Children = []*Node{
		{Type: NodeArgument, Name: "arguments", Parser: ParserNbtCompound,
			Nbt: true, Executable: true},
		{Type: NodeLiteral, Name: "with", Children: []*Node{
			{Type: NodeLiteral, Name: "entity", Children: []*Node{
				{Type: NodeArgument, Name: "source", Parser: ParserEntity,
					EntityArg: &EntityArg{Single: true}, Executable: true, Children: []*Node{path()}},
			}},
			{Type: NodeLiteral, Name: "block", Children: []*Node{
				{Type: NodeArgument, Name: "source", Parser: ParserBlockPos,
					Executable: true, Children: []*Node{path()}},
			}},
			{Type: NodeLiteral, Name: "storage", Children: []*Node{
				{Type: NodeArgument, Name: "source", Parser: ParserResourceLoc,
					Executable: true, Children: []*Node{path()}},
			}},
		}},
	}
	return &Node{Type: NodeLiteral, Name: "function", Required: PermLevelGamemasters, Children: []*Node{name}}
}

func functionCompletions(ctx any, partial string) (int, []string) {
	src, ok := ctx.(Source)
	if !ok {
		return 0, nil
	}
	return 0, ResourceSuggestions(partial, src.Functions().IDs()...)
}

type Function struct {
	ID    string
	lines []functionLine
	macro *macroFunction
	level int
}

type functionLine struct {
	input string
	words []string
}

type Functions struct {
	byID map[string]*Function
	ids  []string
	tags map[string][]*Function
}

func (l *Functions) Get(id string) (*Function, bool) {
	if l == nil {
		return nil, false
	}
	fn, ok := l.byID[id]
	return fn, ok
}

func (l *Functions) Tag(id string) []*Function {
	if l == nil {
		return nil
	}
	return l.tags[id]
}

func (l *Functions) LoadTags(tags datapack.FunctionTags, fail func(id string, err error)) {
	l.tags = make(map[string][]*Function, len(tags))
	const building, failed = 1, 2
	state := make(map[string]int, len(tags))
	var build func(id string) bool
	build = func(id string) bool {
		switch state[id] {
		case building, failed:
			return false
		}
		if _, ok := l.tags[id]; ok {
			return true
		}
		state[id] = building
		var out []*Function
		seen := map[*Function]bool{}
		add := func(fn *Function) {
			if !seen[fn] {
				seen[fn] = true
				out = append(out, fn)
			}
		}
		var missing []string
		for _, e := range tags[id] {
			switch {
			case e.Tag:
				_, known := tags[e.ID]
				if known && build(e.ID) {
					for _, fn := range l.tags[e.ID] {
						add(fn)
					}
				} else if e.Required {
					missing = append(missing, "#"+e.ID)
				}
			default:
				if fn, ok := l.byID[e.ID]; ok {
					add(fn)
				} else if e.Required {
					missing = append(missing, e.ID)
				}
			}
		}
		if len(missing) > 0 {
			state[id] = failed
			fail(id, fmt.Errorf("missing references: %s", strings.Join(missing, ", ")))
			return false
		}
		state[id] = 0
		l.tags[id] = out
		return true
	}
	for _, id := range slices.Sorted(maps.Keys(tags)) {
		build(id)
	}
}

func (l *Functions) IDs() []string {
	if l == nil {
		return nil
	}
	return l.ids
}

func CompileFunctions(files map[string][]string, level int, layers *registry.PackLayers, fail func(id string, err error)) *Functions {
	lineTokens.Clear()
	argCompounds.Clear()
	argCompoundCount.Store(0)
	lib := &Functions{byID: make(map[string]*Function, len(files))}
	if len(files) == 0 {
		return lib
	}
	tree := functionCompileTree(level, layers)
	for id, lines := range files {
		fn, err := compileFunction(tree, level, id, lines)
		if err != nil {
			fail(id, err)
			continue
		}
		lib.byID[id] = fn
		lib.ids = append(lib.ids, id)
	}
	slices.Sort(lib.ids)
	return lib
}

func functionCompileTree(level int, layers *registry.PackLayers) *Node {
	tree := buildForLevel(level)
	check := predicateArgumentCheck(layers)
	var bind func(*Node)
	bind = func(node *Node) {
		if node.Parser == ParserLootPredicate {
			node.Check = check
		}
		for _, child := range node.Children {
			bind(child)
		}
	}
	bind(tree)
	return tree
}

func compileFunction(tree *Node, level int, id string, lines []string) (*Function, error) {
	fn := &Function{ID: id, level: level}
	for i := 0; i < len(lines); i++ {
		lineNumber := i + 1
		line := trimJava(lines[i])
		for strings.HasSuffix(line, `\`) {
			i++
			if i == len(lines) {
				return nil, errors.New("line continuation at end of file")
			}
			line = line[:len(line)-1] + trimJava(lines[i])
			if len(line) > maxFunctionLine {
				return nil, fmt.Errorf("command too long: %d characters", len(line))
			}
		}
		if len(line) > maxFunctionLine {
			return nil, fmt.Errorf("command too long: %d characters", len(line))
		}
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] == '/' {
			if strings.HasPrefix(line, "//") {
				return nil, fmt.Errorf("unknown or invalid command '%s' on line %d (if you intended to make a comment, use '#' not '//')", line, lineNumber)
			}
			return nil, fmt.Errorf("unknown or invalid command '%s' on line %d (did you mean '%s'? Do not use a preceding forwards slash.)", line, lineNumber, unquotedPrefix(line[1:]))
		}
		if line[0] == '$' {
			fn.beginMacro()
			template, err := parseMacroTemplate(line[1:], fn.macro.macroArgument)
			if err != nil {
				//nolint:staticcheck // ST1005: the message keeps its capital as the wire has it
				return nil, fmt.Errorf("Can't parse function line %d: '%s': %w", lineNumber, line[1:], err)
			}
			fn.macro.entries = append(fn.macro.entries, macroEntry{template: template})
			continue
		}
		tokens := Tokenize(line)
		node, failure := Match(tree, line, tokens, true)
		if node == nil {
			//nolint:staticcheck // ST1005: the load-failure message spells its W as the wire has it
			return nil, fmt.Errorf("Whilst parsing command on line %d: %s", lineNumber, describeFailure(line, tokens, failure))
		}
		words := make([]string, len(tokens))
		for i, t := range tokens {
			words[i] = t.Text
		}
		storeLineTokens(line, tokens)
		fn.addLine(functionLine{input: line, words: words})
	}
	return fn, nil
}

func describeFailure(input string, tokens []Token, f *Failure) string {
	switch {
	case f.Err != nil:
		if f.Err.NoContext {
			return f.Err.Error()
		}
		return atPosition(input, f.Err.Cursor, f.Err.Error())
	case f.UnknownCommand && f.At == 0:
		return atPosition(input, 0, messageOf(keyUnknownCommand))
	case f.UnknownCommand:
		return atPosition(input, len(input), messageOf(keyUnknownCommand))
	case f.Trailing:
		return atPosition(input, TrailingCursor(input, tokens), messageOf(keyUnknownArgument))
	case f.At < len(tokens):
		return atPosition(input, tokens[f.At].Start, messageOf(keyUnknownArgument))
	}
	return messageOf(keyUnknownArgument)
}

func atPosition(input string, cursor int, message string) string {
	if cursor > len(input) {
		cursor = len(input)
	}
	ellipsis := ""
	if cursor > 10 {
		ellipsis = "..."
	}
	return fmt.Sprintf("%s at position %d: %s%s<--[HERE]", message, cursor, ellipsis, input[max(0, cursor-10):cursor])
}

func trimJava(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
}

const maxQueueDepth = 10000000

type execRun struct {
	quota      int
	limit      int
	stopped    bool
	overflowed bool
	maxQueue   int
	src        Source
	pushed     []func(*execRun)
	stack      []func(*execRun)
	err        error
	tracer     *functionTracer
}

func (r *execRun) spend() bool {
	if r.quota <= 0 {
		r.stop()
		return false
	}
	r.quota--
	return true
}

func (r *execRun) stop() {
	if !r.stopped {
		r.stopped = true
		r.src.Info(fmt.Sprintf("Command execution stopped due to limit (executed %d commands)", r.limit))
	}
}

func (r *execRun) later(step func(*execRun)) {
	if len(r.pushed)+len(r.stack) > r.maxQueue {
		r.overflowed = true
		r.pushed = nil
		r.stack = nil
	}
	if r.overflowed {
		return
	}
	r.pushed = append(r.pushed, step)
}

func (r *execRun) flush() {
	for _, v := range slices.Backward(r.pushed) {
		r.stack = append(r.stack, v)
	}
	clear(r.pushed)
	r.pushed = r.pushed[:0]
}

func (r *execRun) drain() error {
	r.flush()
	for {
		if r.quota <= 0 {
			r.stop()
			break
		}
		if len(r.stack) == 0 {
			break
		}
		step := r.stack[len(r.stack)-1]
		r.stack[len(r.stack)-1] = nil
		r.stack = r.stack[:len(r.stack)-1]
		step(r)
		if r.overflowed {
			r.src.Info(fmt.Sprintf("Command execution stopped due to command queue overflow (max %d)", r.maxQueue))
			break
		}
		r.flush()
	}
	return r.err
}

func (r *execRun) fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

type frame struct {
	run       *execRun
	ret       storeFn
	discarded *bool
	depth     int
}

func topFrame(src Source) *frame {
	limit := max(1, int(src.IntRule(world.RuleMaxCommandSequence)))
	return &frame{run: &execRun{quota: limit, limit: limit, src: src, maxQueue: maxQueueDepth}, discarded: new(bool)}
}

func (f *frame) finish(err error) error {
	if derr := f.run.drain(); err == nil {
		err = derr
	}
	return err
}

func (f *frame) done() bool {
	return f.run.stopped || *f.discarded
}

func (f *frame) discard() {
	*f.discarded = true
}

func (f *frame) returnValue(success bool, result int32) error {
	if f.ret == nil {
		return nil
	}
	return f.ret(success, result)
}

func chainStores(a, b storeFn) storeFn {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	return func(success bool, result int32) error {
		if err := a(success, result); err != nil {
			return err
		}
		return b(success, result)
	}
}

func sinkStore(src Source) storeFn {
	return func(success bool, result int32) error {
		reportResult(src, success, result)
		return nil
	}
}

func RunFunction(src Source, fn *Function) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("Failed to execute function", "function", fn.ID, "panic", p, "stack", string(debug.Stack()))
		}
	}()
	fsrc, ok := src.InContext(Context{Silent: true})
	if !ok {
		return
	}
	inst, failure := fn.instantiate(nil)
	if failure != nil {
		return
	}
	f := topFrame(src)
	callFunction(fsrc, inst, f, nil, false)
	_ = f.finish(nil)
}

func runFunction(src Source, input string, args []string) error {
	f := topFrame(src)
	return f.finish(runFunctionIn(src, input, args, f, sinkStore(src), false))
}

func runFunctionIn(src Source, input string, args []string, f *frame, cb storeFn, ret bool) error {
	if len(args) == 0 {
		src.Debug("function without a name")
		return nil
	}
	fns, err := namedFunctions(src, args[0])
	if err != nil {
		return err
	}
	arguments, err := functionArguments(src, input, args)
	if err != nil {
		return err
	}
	if wantsFeedback(src) {
		if len(fns) == 1 {
			if err := feedbackToAdmins(src, functionScheduledKey, protocol.Text{Text: fns[0].ID}); err != nil {
				return err
			}
		} else if err := feedbackToAdmins(src, functionScheduledManyKey, functionList(fns)); err != nil {
			return err
		}
	}
	fsrc, ok := src.InContext(Context{Silent: true})
	if !ok {
		return nil
	}
	inner := cb
	var flush func(r *execRun)
	if !ret && len(fns) > 1 && cb != nil {
		inner, flush = sumResults(cb)
	}
	if ret {
		inner = chainStores(cb, f.returnValue)
	}
	for _, fn := range fns {
		inst, failure := fn.instantiate(arguments)
		if failure != nil {
			return refuse(src, functionInstantiationKey, protocol.Text{Text: fn.ID}, *failure)
		}
		callback := func(success bool, result int32) error {
			n := int64(result)
			if err := feedbackToAdmins(src, functionResultKey, protocol.Text{Text: fn.ID}, protocol.Text{Number: &n}); err != nil {
				return err
			}
			if inner == nil {
				return nil
			}
			return inner(success, result)
		}
		f.run.later(func(r *execRun) { callFunction(fsrc, inst, f, callback, ret) })
	}
	if flush != nil {
		f.run.later(flush)
	}
	if ret {
		f.run.later(func(r *execRun) {
			if f.done() {
				return
			}
			if err := f.returnValue(false, 0); err != nil {
				r.fail(err)
				return
			}
			f.discard()
		})
	}
	return nil
}

func namedFunctions(src Source, word string) ([]*Function, error) {
	if tag, ok := strings.CutPrefix(word, "#"); ok {
		id := registry.Qualify(tag)
		fns := src.Functions().Tag(id)
		if len(fns) == 0 {
			return nil, refuse(src, functionNoFunctionsKey, protocol.Text{Text: id})
		}
		return fns, nil
	}
	id := registry.Qualify(word)
	fn, ok := src.Functions().Get(id)
	if !ok {
		return nil, refuse(src, functionUnknownKey, protocol.Text{Text: id})
	}
	return []*Function{fn}, nil
}

func scheduleFunctionTest(src Source, ctxs []execContext, expected bool, word string, f *frame, resume func([]execContext) error) error {
	fns, err := namedFunctions(src, word)
	if err != nil {
		return err
	}
	insts := make([]*Function, len(fns))
	for k, fn := range fns {
		inst, failure := fn.instantiate(nil)
		if failure != nil {
			return refuse(src, functionInstantiationKey, protocol.Text{Text: fn.ID}, *failure)
		}
		insts[k] = inst
	}
	var passed []execContext
	for _, ctx := range ctxs {
		c := ctx.commandContext(false)
		c.Silent = true
		fsrc, ok := src.InContext(c)
		if !ok {
			continue
		}
		sub := &frame{run: f.run, discarded: new(bool)}
		sub.ret = func(success bool, result int32) error {
			if (result != 0) == expected {
				passed = append(passed, ctx)
			}
			return nil
		}
		f.run.later(func(r *execRun) {
			for _, inst := range insts {
				callFunction(fsrc, inst, sub, sub.returnValue, true)
			}
			r.later(func(r *execRun) {
				if sub.done() {
					return
				}
				_ = sub.returnValue(false, 0)
				sub.discard()
			})
		})
	}
	f.run.later(func(r *execRun) {
		if err := resume(passed); err != nil {
			r.fail(err)
		}
	})
	return nil
}

func functionList(fns []*Function) protocol.Text {
	var list protocol.Text
	for i, fn := range fns {
		if i > 0 {
			list.Extra = append(list.Extra, protocol.Text{Text: ", ", Color: protocol.ColorGray})
		}
		list.Extra = append(list.Extra, protocol.Text{Text: fn.ID})
	}
	return list
}

const maxArgCompounds = 4096

var (
	argCompounds     sync.Map
	argCompoundCount atomic.Int32
)

func functionArguments(src Source, input string, args []string) (nbt.Compound, error) {
	rest := args[1:]
	if len(rest) == 0 {
		return nil, nil
	}
	tokens := Tokenize(input)
	if rest[0] != "with" {
		if c, ok := argCompounds.Load(input); ok {
			return c.(nbt.Compound), nil
		}
		compound, perr := nbt.ParseSNBT(wordsInTokens(tokens, args, 1, len(rest)))
		if perr == nil {
			if argCompoundCount.Load() > maxArgCompounds {
				argCompounds.Clear()
				argCompoundCount.Store(0)
			}
			argCompounds.Store(input, compound)
			argCompoundCount.Add(1)
		}
		if perr != nil {
			src.Debug("function arguments did not read back", "args", rest)
			return nil, nil
		}
		return compound, nil
	}
	const at = 2
	target, span, err := resolveDataTarget(src, args, at, tokens, at+1)
	if err != nil {
		return nil, err
	}
	var arguments nbt.CompoundTag
	if pathAt := at + 1 + span; pathAt < len(args) {
		path, perr := parseNBTPath(wordsInTokens(tokens, args, pathAt, len(args)-pathAt))
		if perr != nil {
			src.Debug("function with path did not parse", "path", args[pathAt:])
			return nil, nil
		}
		tag, refusal := target.getTag(path)
		if refusal != nil {
			return nil, refuse(src, refusal.key, tagTexts(refusal)...)
		}
		compound, ok := tag.(nbt.CompoundTag)
		if !ok {
			return nil, refuse(src, functionNotCompoundKey, protocol.Text{Text: nbtTypeName(tag)})
		}
		arguments = compound
	} else {
		arguments = target.getData()
	}
	if arguments == nil {
		arguments = nbt.Compound{}
	}
	return nbt.PlainCopy(arguments).(nbt.Compound), nil
}

func sumResults(cb storeFn) (each storeFn, flush func(*execRun)) {
	var sum int32
	var anyResult bool
	each = func(success bool, result int32) error {
		anyResult = true
		sum += result
		return nil
	}
	flush = func(r *execRun) {
		if !anyResult {
			return
		}
		if err := cb(true, sum); err != nil {
			r.fail(err)
		}
	}
	return each, flush
}

func callFunction(src Source, fn *Function, f *frame, ret storeFn, returnParent bool) {
	if !f.run.spend() {
		return
	}
	callee := &frame{run: f.run, ret: ret, discarded: f.discarded, depth: f.depth + 1}
	f.run.tracer.onCall(f.depth, fn.ID, len(fn.lines))
	if !returnParent {
		callee.discarded = new(bool)
	}
	f.run.later(functionStep(src, fn, callee, 0))
}

func functionStep(src Source, fn *Function, callee *frame, i int) func(*execRun) {
	return func(r *execRun) {
		if callee.done() || i >= len(fn.lines) {
			return
		}
		line := fn.lines[i]
		var traced storeFn
		if t := callee.run.tracer; t != nil {
			t.onCommand(callee.depth, line.input)
			traced = func(success bool, result int32) error {
				t.onReturn(callee.depth, line.input, result)
				return nil
			}
		}
		err := runCommandIn(src, line.input, line.words, callee, traced, false)
		if err != nil {
			callee.run.tracer.onError(err)
		}
		if err != nil &&
			!errors.Is(err, ErrRefused) && !errors.Is(err, errStoreThrew) {
			if _, ok := errors.AsType[*ParseError](err); !ok {
				src.Debug("function command failed", "function", fn.ID, "command", line.input, "error", err)
			}
		}
		if i+1 < len(fn.lines) {
			r.later(functionStep(src, fn, callee, i+1))
		}
	}
}

func runCommandIn(src Source, input string, words []string, f *frame, cb storeFn, ret bool) error {
	cmd, ok := LookupSource(src, words[0])
	if !ok || cmd.Run == nil {
		src.Debug("function command names nothing runnable", "word", words[0])
		return nil
	}
	switch cmd.Name {
	case "execute":
		var stores []storeFn
		if cb != nil {
			stores = []storeFn{cb}
		}
		return runExecuteIn(src, input, words[1:], stores, f, ret)
	case "function":
		return runFunctionIn(src, input, words[1:], f, cb, ret)
	case "return":
		return runReturnIn(src, input, words[1:], f, cb)
	}
	if !f.run.spend() {
		return nil
	}
	result, err := cmd.Exec(src, input, words[1:])
	if ret {
		cb = chainStores(cb, f.returnValue)
	}
	if cb != nil {
		if serr := cb(err == nil, result); serr != nil {
			return serr
		}
	}
	return err
}

func storeLineTokens(line string, tokens []Token) {
	walkRunTails(line, tokens, func(l string, t []Token) { lineTokens.Store(l, slices.Clip(t)) })
}
