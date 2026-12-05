package command

import (
	"math"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

var ScheduleCommand = Command{
	Name:   "schedule",
	Level:  PermLevelGamemasters,
	Build:  scheduleNode,
	Run:    discardResult(runSchedule),
	Result: runSchedule,
}

const (
	scheduleSameTickKey        = "commands.schedule.same_tick"
	scheduleCreatedFunctionKey = "commands.schedule.created.function"
	scheduleCreatedTagKey      = "commands.schedule.created.tag"
	scheduleMacroKey           = "commands.schedule.macro"
	scheduleClearedKey         = "commands.schedule.cleared.success"
	scheduleClearFailureKey    = "commands.schedule.cleared.failure"
)

func scheduleNode() *Node {
	timeArg := &Node{Type: NodeArgument, Name: "time", Parser: ParserTime, Executable: true,
		Check:      checkTimeMin(0),
		Properties: func(b *protocol.Buffer) { b.PutI32(0) },
		Children: []*Node{
			{Type: NodeLiteral, Name: "append", Executable: true},
			{Type: NodeLiteral, Name: "replace", Executable: true},
		}}
	function := &Node{Type: NodeArgument, Name: "function", Parser: ParserFunction,
		Check: checkFunctionSyntax, Suggests: AskServerSuggestion, Completions: functionCompletions,
		Children: []*Node{timeArg}}
	clearArg := &Node{Type: NodeArgument, Name: "function", Parser: ParserResourceLoc, Executable: true,
		Suggests:    AskServerSuggestion,
		Completions: scheduledCompletions}
	return &Node{Type: NodeLiteral, Name: "schedule", Required: PermLevelGamemasters, Children: []*Node{
		{Type: NodeLiteral, Name: "function", Children: []*Node{function}},
		{Type: NodeLiteral, Name: "clear", Children: []*Node{clearArg}},
	}}
}

func scheduledCompletions(ctx any, partial string) (int, []string) {
	src, ok := ctx.(Source)
	if !ok {
		return 0, nil
	}
	return 0, Suggestions(partial, src.ScheduledEvents().IDs()...)
}

func runSchedule(src Source, _ string, args []string) (int32, error) {
	if len(args) < 2 {
		src.Debug("incomplete schedule command")
		return 0, nil
	}
	switch args[0] {
	case "function":
		if len(args) < 3 {
			src.Debug("incomplete schedule command")
			return 0, nil
		}
		replace := len(args) < 4 || args[3] != "append"
		return scheduleFunction(src, args[1], args[2], replace)
	case "clear":
		return scheduleClear(src, registry.Qualify(args[1]))
	}
	src.Debug("unknown schedule subcommand", "sub", args[0])
	return 0, nil
}

func scheduleFunction(src Source, word, timeWord string, replace bool) (int32, error) {
	ticks, ok := ParseTimeArg(timeWord)
	if !ok {
		src.Debug("invalid schedule time", "time", timeWord)
		return 0, nil
	}
	tag := strings.HasPrefix(word, "#")
	id := registry.Qualify(strings.TrimPrefix(word, "#"))
	fn, known := src.Functions().Get(id)
	if !tag && !known {
		return 0, refuse(src, functionUnknownKey, protocol.Text{Text: id})
	}
	if ticks == 0 {
		return 0, refuse(src, scheduleSameTickKey)
	}
	if !tag && fn.macro != nil {
		return 0, refuse(src, scheduleMacroKey)
	}
	gameTime, _, _ := src.ClockTime(world.OverworldClock)
	at := gameTime + ticks
	scheduleID, key := id, scheduleCreatedFunctionKey
	if tag {
		scheduleID, key = "#"+id, scheduleCreatedTagKey
	}
	queue := src.ScheduledEvents()
	if replace {
		queue.Remove(scheduleID)
	}
	queue.Schedule(scheduleID, at, world.TimerCallback{Tag: tag, ID: id})
	if err := feedbackToAdmins(src, key, protocol.Text{Text: id}, protocol.Text{Number: &ticks}, longFeedback(at)); err != nil {
		return 0, err
	}
	return int32(((at % math.MaxInt32) + math.MaxInt32) % math.MaxInt32), nil
}

func scheduleClear(src Source, id string) (int32, error) {
	count := src.ScheduledEvents().Remove(id)
	if count == 0 {
		return 0, refuse(src, scheduleClearFailureKey, protocol.Text{Text: id})
	}
	n := int64(count)
	if err := feedbackToAdmins(src, scheduleClearedKey, protocol.Text{Number: &n}, protocol.Text{Text: id}); err != nil {
		return 0, err
	}
	return int32(count), nil
}
