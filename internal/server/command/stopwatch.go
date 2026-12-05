package command

import (
	"strconv"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

var Stopwatch = Command{
	Name:  "stopwatch",
	Level: PermLevelGamemasters,
	Build: stopwatchNode,
	Run:   runStopwatch,
}

const (
	stopwatchAlreadyExistsKey = "commands.stopwatch.already_exists"
	stopwatchCreateKey        = "commands.stopwatch.create.success"
	stopwatchDoesNotExistKey  = "commands.stopwatch.does_not_exist"
	stopwatchQueryKey         = "commands.stopwatch.query"
	stopwatchRemoveKey        = "commands.stopwatch.remove.success"
	stopwatchRestartKey       = "commands.stopwatch.restart.success"
)

func stopwatchNode() *Node {
	create := &Node{Type: NodeArgument, Name: "id", Parser: ParserResourceLoc, Executable: true}
	query := stopwatchIDArg()
	query.Executable = true
	query.Children = []*Node{{Type: NodeArgument, Name: "scale", Parser: ParserDouble, Executable: true,
		Check: checkDoubleArg}}
	restart := stopwatchIDArg()
	restart.Executable = true
	remove := stopwatchIDArg()
	remove.Executable = true
	return &Node{Type: NodeLiteral, Name: "stopwatch", Required: PermLevelGamemasters, Children: []*Node{
		{Type: NodeLiteral, Name: "create", Children: []*Node{create}},
		{Type: NodeLiteral, Name: "query", Children: []*Node{query}},
		{Type: NodeLiteral, Name: "restart", Children: []*Node{restart}},
		{Type: NodeLiteral, Name: "remove", Children: []*Node{remove}},
	}}
}

func stopwatchIDArg() *Node {
	return &Node{Type: NodeArgument, Name: "id", Parser: ParserResourceLoc,
		Suggests: AskServerSuggestion, Completions: stopwatchCompletions}
}

func stopwatchCompletions(ctx any, partial string) (int, []string) {
	src, ok := ctx.(Source)
	if !ok {
		return 0, nil
	}
	return 0, ResourceSuggestions(partial, src.StopwatchIDs()...)
}

func runStopwatch(src Source, input string, args []string) (int32, error) {
	if len(args) == 0 {
		return 0, nil
	}
	switch args[0] {
	case "create":
		return stopwatchEdit(src, args[1:], src.CreateStopwatch, stopwatchAlreadyExistsKey, stopwatchCreateKey)
	case "query":
		return stopwatchQuery(src, args[1:])
	case "restart":
		return stopwatchEdit(src, args[1:], src.RestartStopwatch, stopwatchDoesNotExistKey, stopwatchRestartKey)
	case "remove":
		return stopwatchEdit(src, args[1:], src.RemoveStopwatch, stopwatchDoesNotExistKey, stopwatchRemoveKey)
	default:
		return 0, nil
	}
}

func stopwatchQuery(src Source, args []string) (int32, error) {
	if len(args) == 0 {
		return 0, nil
	}
	id, ok := parseResourceLocation(args[0])
	if !ok {
		return 0, nil
	}
	seconds, ok := src.StopwatchSeconds(id)
	if !ok {
		return 0, refuse(src, stopwatchDoesNotExistKey, protocol.Text{Text: id})
	}
	scale := 1.0
	if len(args) > 1 {
		if v, err := strconv.ParseFloat(args[1], 64); err == nil {
			scale = v
		}
	}
	return resultOf(javaDoubleToInt(seconds*scale), feedbackToAdmins(src, stopwatchQueryKey, protocol.Text{Text: id},
		protocol.Text{Text: nbt.JavaFloatText(seconds, 64)}))
}

// stopwatchEdit runs /stopwatch create|restart|remove <id>: act answers
// whether the stopwatch took the change, and a refusal says failKey.
func stopwatchEdit(src Source, args []string, act func(string) bool, failKey, doneKey string) (int32, error) {
	if len(args) == 0 {
		return 0, nil
	}
	id, ok := parseResourceLocation(args[0])
	if !ok {
		return 0, nil
	}
	if !act(id) {
		return 0, refuse(src, failKey, protocol.Text{Text: id})
	}
	return resultOf(1, feedbackToAdmins(src, doneKey, protocol.Text{Text: id}))
}
