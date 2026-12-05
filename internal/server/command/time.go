package command

import (
	"math"
	"strconv"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

var Time = Command{
	Name:   "time",
	Level:  PermLevelGamemasters,
	Build:  timeNode,
	Run:    discardResult(runTime),
	Result: runTime,
}

const (
	timeSetAbsoluteKey      = "commands.time.set.absolute"
	timeSetTimeMarkerKey    = "commands.time.set.time_marker"
	timeQueryGametimeKey    = "commands.time.query.gametime"
	timeQueryAbsoluteKey    = "commands.time.query.absolute"
	timeQueryTimelineKey    = "commands.time.query.timeline"
	timeQueryTimelineRepKey = "commands.time.query.timeline.repetitions"
	timeWrongTimelineKey    = "commands.time.wrong_timeline_for_clock"
	timePauseKey            = "commands.time.pause"
	timeResumeKey           = "commands.time.resume"
	timeRateKey             = "commands.time.rate"

	timeMarkerNotFoundKey      = "commands.time.no_time_marker_found"
	timeNoDefaultClockKey      = "commands.time.no_default_clock"
	timeAlreadyAtTimeKey       = "commands.time.set.already_at_time"
	timeAlreadyAtTimeMarkerKey = "commands.time.set.already_at_time_marker"
	timeAlreadyPausedKey       = "commands.time.pause.already_paused"
	timeAlreadyRunningKey      = "commands.time.pause.already_running"
	timeRateAlreadySameKey     = "commands.time.rate.already_same"
)

var timeMarkers = map[string]int64{
	"minecraft:day":      1000,
	"minecraft:midnight": 18000,
	"minecraft:night":    13000,
	"minecraft:noon":     6000,
}

type timeline struct {
	clock  string
	period int64
}

var timelines = map[string]timeline{
	"minecraft:day":               {clock: overworldClock, period: ticksPerDay},
	"minecraft:early_game":        {clock: overworldClock},
	"minecraft:moon":              {clock: overworldClock, period: 192000},
	"minecraft:villager_schedule": {clock: overworldClock, period: ticksPerDay},
}

const (
	overworldClock = "minecraft:overworld"
	theEndClock    = "minecraft:the_end"
)

const ticksPerDay = 24000

func timeNode() *Node {
	addClockNodes := func(parent *Node) {
		setTimeTimeArg := &Node{
			Type:       NodeArgument,
			Name:       "time",
			Executable: true,
			Parser:     ParserTime,
			Check:      checkTimeMin(0),
			Properties: func(b *protocol.Buffer) { b.PutI32(0) },
		}
		setTimemarkerArg := &Node{
			Type:        NodeArgument,
			Name:        "timemarker",
			Executable:  true,
			Parser:      ParserResourceLoc,
			Suggests:    AskServerSuggestion,
			Completions: timeMarkerCompletions,
		}
		setNode := &Node{
			Type:     NodeLiteral,
			Name:     "set",
			Children: []*Node{setTimeTimeArg, setTimemarkerArg},
		}

		addTimeArg := &Node{
			Type:       NodeArgument,
			Name:       "time",
			Executable: true,
			Parser:     ParserTime,
			Properties: func(b *protocol.Buffer) { b.PutI32(-2147483648) },
		}
		addNode := &Node{
			Type:     NodeLiteral,
			Name:     "add",
			Children: []*Node{addTimeArg},
		}

		pauseNode := &Node{Type: NodeLiteral, Name: "pause", Executable: true}
		resumeNode := &Node{Type: NodeLiteral, Name: "resume", Executable: true}

		rateArg := &Node{
			Type:       NodeArgument,
			Name:       "rate",
			Executable: true,
			Parser:     ParserFloat,
			Properties: func(b *protocol.Buffer) {
				b.PutU8(0x03)
				b.PutF32(1e-5)
				b.PutF32(1000)
			},
		}
		rateNode := &Node{
			Type:     NodeLiteral,
			Name:     "rate",
			Children: []*Node{rateArg},
		}

		queryTimeNode := &Node{Type: NodeLiteral, Name: "time", Executable: true}

		timelineArg := &Node{
			Type:        NodeArgument,
			Name:        "timeline",
			Executable:  true,
			Parser:      ParserResource,
			Suggests:    AskServerSuggestion,
			Resource:    &ResourceArg{Registry: "minecraft:timeline"},
			Completions: timelineCompletions,
		}
		timelineArg.Children = []*Node{
			{Type: NodeLiteral, Name: "repetition", Executable: true},
		}
		queryNode := &Node{
			Type:     NodeLiteral,
			Name:     "query",
			Children: []*Node{queryTimeNode, timelineArg},
		}

		parent.Children = append(parent.Children,
			setNode, addNode, pauseNode, resumeNode, rateNode, queryNode)
	}

	timeNode := &Node{
		Type:     NodeLiteral,
		Name:     "time",
		Required: PermLevelGamemasters,
	}
	addClockNodes(timeNode)

	queryNode := timeNode.Children[5]
	queryNode.Children = append(queryNode.Children,
		&Node{Type: NodeLiteral, Name: "gametime", Executable: true})

	clockArg := &Node{
		Type:        NodeArgument,
		Name:        "clock",
		Parser:      ParserResource,
		Suggests:    AskServerSuggestion,
		Resource:    &ResourceArg{Registry: "minecraft:world_clock"},
		Completions: ResourceCompletions("minecraft:world_clock"),
	}
	addClockNodes(clockArg)
	ofNode := &Node{
		Type:     NodeLiteral,
		Name:     "of",
		Children: []*Node{clockArg},
	}
	timeNode.Children = append(timeNode.Children, ofNode)

	return timeNode
}

func runTime(src Source, input string, args []string) (int32, error) {
	if len(args) == 0 {
		src.Debug("incomplete time command")
		return 0, nil
	}
	if args[0] == "of" {
		return timeOf(src, input, args[1:])
	}
	if len(args) == 2 && args[0] == "query" && args[1] == "gametime" {
		age := src.GameTime()
		return resultOf(wrapTime(age), src.Feedback(timeQueryGametimeKey, longFeedback(age)))
	}
	clock, ok := src.DefaultClock()
	if !ok {
		return 0, refuse(src, timeNoDefaultClockKey, protocol.Text{Text: src.DimensionTypeName()})
	}
	return timeCommand(src, input, args, clock)
}

func timeCommand(src Source, input string, args []string, clock string) (int32, error) {
	switch args[0] {
	case "set":
		return timeSet(src, args[1:], clock)
	case "add":
		return timeAdd(src, args[1:], clock)
	case "query":
		return timeQuery(src, args[1:], clock)
	case "pause":
		return timePause(src, clock)
	case "resume":
		return timeResume(src, clock)
	case "rate":
		return timeRate(src, args[1:], clock)
	default:
		src.Debug("unknown time subcommand", "sub", args[0])
		return 0, nil
	}
}

func timeSet(src Source, args []string, clock string) (int32, error) {
	if len(args) == 0 {
		src.Debug("incomplete time set")
		return 0, nil
	}

	if ticks, ok := ParseTimeArg(args[0]); ok && ticks >= 0 {
		if !src.SetClockTime(clock, ticks) {
			return 0, refuse(src, timeAlreadyAtTimeKey, protocol.Text{Text: clock}, intFeedback(ticks))
		}
		return resultOf(int32(ticks), timeFeedback(src, true, timeSetAbsoluteKey, clock, intFeedback(ticks)))
	}

	if clock == overworldClock {
		if ticks, ok := resolveTimeMarker(args[0]); ok {
			if !src.MoveClockToMarker(clock, ticks, ticksPerDay) {
				return 0, refuse(src, timeAlreadyAtTimeMarkerKey,
					protocol.Text{Text: clock}, protocol.Text{Text: markerName(args[0])})
			}
			_, total, _ := src.ClockTime(clock)
			return resultOf(wrapTime(total), feedbackToAdmins(src, timeSetTimeMarkerKey,
				protocol.Text{Text: clock}, protocol.Text{Text: markerName(args[0])}))
		}
	}
	return 0, refuse(src, timeMarkerNotFoundKey,
		protocol.Text{Text: markerName(args[0])}, protocol.Text{Text: clock})
}

func timeAdd(src Source, args []string, clock string) (int32, error) {
	if len(args) == 0 {
		src.Debug("incomplete time add")
		return 0, nil
	}
	ticks, ok := ParseTimeArg(args[0])
	if !ok {
		src.Debug("invalid time argument", "arg", args[0])
		return 0, nil
	}
	src.AddClockTime(clock, ticks)
	_, total, _ := src.ClockTime(clock)
	return resultOf(wrapTime(total), timeFeedback(src, true, timeSetAbsoluteKey, clock, longFeedback(total)))
}

func timeQuery(src Source, args []string, clock string) (int32, error) {
	if len(args) == 0 {
		src.Debug("incomplete time query")
		return 0, nil
	}

	switch args[0] {
	case "gametime":
		worldAge, _, _ := src.ClockTime(clock)
		return resultOf(wrapTime(worldAge), src.Feedback(timeQueryGametimeKey, longFeedback(worldAge)))
	case "time":
		_, total, _ := src.ClockTime(clock)
		return resultOf(wrapTime(total), timeFeedback(src, false, timeQueryAbsoluteKey, clock, longFeedback(total)))
	default:
		return timeQueryTimeline(src, args, clock)
	}
}

func timeQueryTimeline(src Source, args []string, clock string) (int32, error) {
	name, ok := parseResourceLocation(args[0])
	if !ok {
		src.Debug("timeline name is not a resource location", "name", args[0])
		return 0, nil
	}
	repetition := len(args) > 1 && args[1] == "repetition"

	t, ok := timelines[name]
	if !ok {
		src.Debug("timeline the registry has but this server does not", "timeline", name)
		return 0, nil
	}
	_, total, ok := src.ClockTime(clock)
	if !ok {
		src.Debug("clock this server keeps no state for", "clock", clock)
		return 0, nil
	}
	if t.clock != clock {
		return 0, refuse(src, timeWrongTimelineKey,
			protocol.Text{Text: name}, protocol.Text{Text: clock})
	}

	value := total
	if repetition {
		value = 0
		if t.period > 0 {
			value = total / t.period
		}
	} else if t.period > 0 {
		value = total % t.period
	}

	key := timeQueryTimelineKey
	if repetition {
		key = timeQueryTimelineRepKey
	}
	return resultOf(wrapTime(value), timeFeedback(src, false, key, name, longFeedback(value)))
}

func timePause(src Source, clock string) (int32, error) {
	if !src.SetClockPaused(clock, true) {
		return 0, refuse(src, timeAlreadyPausedKey, protocol.Text{Text: clock})
	}
	return resultOf(1, feedbackToAdmins(src, timePauseKey, protocol.Text{Text: clock}))
}

func timeResume(src Source, clock string) (int32, error) {
	if !src.SetClockPaused(clock, false) {
		return 0, refuse(src, timeAlreadyRunningKey, protocol.Text{Text: clock})
	}
	return resultOf(1, feedbackToAdmins(src, timeResumeKey, protocol.Text{Text: clock}))
}

func timeRate(src Source, args []string, clock string) (int32, error) {
	if len(args) == 0 {
		src.Debug("incomplete time rate")
		return 0, nil
	}
	rate, err := strconv.ParseFloat(args[0], 32)
	if err != nil {
		src.Debug("invalid rate", "arg", args[0])
		return 0, nil
	}
	if !src.SetClockRate(clock, float32(rate)) {
		return 0, refuse(src, timeRateAlreadySameKey, protocol.Text{Text: clock}, floatFeedback(float32(rate)))
	}
	return resultOf(1, timeFeedback(src, true, timeRateKey, clock, floatFeedback(float32(rate))))
}

func timeOf(src Source, input string, args []string) (int32, error) {
	if len(args) == 0 {
		src.Debug("incomplete time of")
		return 0, nil
	}
	clock, ok := parseResourceLocation(args[0])
	if !ok {
		src.Debug("clock is not a resource location", "clock", args[0])
		return 0, nil
	}
	return timeCommand(src, input, args[1:], clock)
}

func wrapTime(ticks int64) int32 { return int32(ticks % math.MaxInt32) }

func completionClock(ctx any) (string, bool) {
	switch state := ctx.(type) {
	case *suggestState:
		if word, typed := state.arg("clock"); typed {
			return parseResourceLocation(word)
		}
		return state.DefaultClock()
	default:
		if src, is := ctx.(Source); is {
			return src.DefaultClock()
		}
	}
	return "", false
}

func timelineCompletions(ctx any, partial string) (int, []string) {
	clock, ok := completionClock(ctx)
	if !ok {
		return 0, nil
	}
	r, found := registry.Get("minecraft:timeline")
	if !found {
		return 0, nil
	}
	candidates := make([]string, 0, len(timelines))
	for _, name := range r.Entries {
		if timelines[name].clock == clock {
			candidates = append(candidates, name)
		}
	}
	return 0, ResourceSuggestions(partial, candidates...)
}

func timeMarkerCompletions(ctx any, partial string) (int, []string) {
	clock, ok := completionClock(ctx)
	if !ok || clock != overworldClock {
		return 0, nil
	}
	candidates := make([]string, 0, len(timeMarkers))
	for name := range timeMarkers {
		candidates = append(candidates, name)
	}
	return 0, ResourceSuggestions(partial, candidates...)
}

func intFeedback(v int64) protocol.Text { return protocol.Text{Number: &v} }

func longFeedback(v int64) protocol.Text { return protocol.Text{Long: &v} }

func floatFeedback(v float32) protocol.Text { return protocol.Text{Float: &v} }

func timeFeedback(src Source, logged bool, key string, clock string, value protocol.Text) error {
	if logged {
		return feedbackToAdmins(src, key, protocol.Text{Text: clock}, value)
	}
	return src.Feedback(key, protocol.Text{Text: clock}, value)
}

func resolveTimeMarker(name string) (int64, bool) {
	if ticks, ok := timeMarkers[name]; ok {
		return ticks, true
	}
	if ticks, ok := timeMarkers["minecraft:"+name]; ok {
		return ticks, true
	}
	return 0, false
}

func markerName(name string) string {
	return registry.Qualify(name)
}
