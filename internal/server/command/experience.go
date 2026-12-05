package command

import (
	"github.com/golem-mc/golem/internal/protocol"
)

var Experience = Command{
	Name:  "experience",
	Level: PermLevelGamemasters,
	Build: experienceNode,
	Run:   runExperience,
}

var Xp = Command{
	Name:  "xp",
	Level: PermLevelGamemasters,
	Build: xpNode,
}

const experienceInvalidPointsKey = "commands.experience.set.points.invalid"

func experienceNode() *Node {
	targetsArg := entityArg("target", &EntityArg{PlayersOnly: true})
	oneTargetArg := entityArg("target", &EntityArg{Single: true, PlayersOnly: true})
	amountArg := &Node{
		Type:       NodeArgument,
		Name:       "amount",
		Executable: true,
		Parser:     ParserInteger,
	}
	setTargetsArg := entityArg("target", &EntityArg{PlayersOnly: true})
	setAmountArg := &Node{
		Type:       NodeArgument,
		Name:       "amount",
		Executable: true,
		Parser:     ParserInteger,
		Int:        &IntArg{Min: 0, HasMin: true},
	}
	kind := func(name string) *Node {
		return &Node{Type: NodeLiteral, Name: name, Executable: true}
	}
	amountArg.Children = []*Node{kind("points"), kind("levels")}
	targetsArg.Children = []*Node{amountArg}
	setAmountArg.Children = []*Node{kind("points"), kind("levels")}
	setTargetsArg.Children = []*Node{setAmountArg}
	oneTargetArg.Children = []*Node{kind("points"), kind("levels")}
	return &Node{
		Type:     NodeLiteral,
		Name:     "experience",
		Required: PermLevelGamemasters,
		Children: []*Node{
			{Type: NodeLiteral, Name: "add", Children: []*Node{targetsArg}},
			{Type: NodeLiteral, Name: "set", Children: []*Node{setTargetsArg}},
			{Type: NodeLiteral, Name: "query", Children: []*Node{oneTargetArg}},
		},
	}
}

func xpNode() *Node {
	return &Node{
		Type:         NodeLiteral,
		Name:         "xp",
		Required:     PermLevelGamemasters,
		RedirectName: "experience",
	}
}

func runExperience(src Source, input string, args []string) (int32, error) {
	if len(args) < 2 {
		return 0, nil
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "add":
		return experienceAdd(src, input, rest)
	case "set":
		return experienceSet(src, input, rest)
	case "query":
		return experienceQuery(src, input, rest)
	}
	return 0, nil
}

func experienceAdd(src Source, input string, args []string) (int32, error) {
	kind, amount, targets, ok, err := experienceArgs(src, input, args)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	levels := kind == "levels"
	var tracker responseTracker[Target]
	for _, target := range targets {
		if levels {
			target.GiveExperienceLevels(int(amount))
		} else {
			target.GiveExperiencePoints(int(amount))
		}
		tracker.track(target, 1)
	}
	return experienceFeedback(src, &tracker, "", "commands.experience.add."+kind+".success.", amount)
}

func experienceSet(src Source, input string, args []string) (int32, error) {
	kind, amount, targets, ok, err := experienceArgs(src, input, args)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	levels := kind == "levels"
	var tracker responseTracker[Target]
	for _, target := range targets {
		if levels {
			target.SetExperienceLevels(int(amount))
			tracker.track(target, 1)
		} else {
			tracker.trackBool(target, target.SetExperiencePoints(int(amount)))
		}
	}
	return experienceFeedback(src, &tracker, experienceInvalidPointsKey, "commands.experience.set."+kind+".success.", amount)
}

func experienceQuery(src Source, input string, args []string) (int32, error) {
	if len(args) < 1 {
		return 0, nil
	}
	word, rest := splitTargets(input, args)
	targets, err := resolvePlayers(src, word)
	if err != nil {
		return 0, err
	}
	if len(targets) != 1 {
		return 0, refuse(src, argumentPlayerNotFoundKey)
	}
	kind := "levels"
	if len(rest) > 0 && rest[0] == "points" {
		kind = "points"
	}
	var value int
	if kind == "points" {
		value = targets[0].ExperiencePoints()
	} else {
		value = targets[0].ExperienceLevels()
	}
	return resultOf(int32(value), src.Feedback("commands.experience.query."+kind,
		formatNames(targets), entityCount(value)))
}

func experienceArgs(src Source, input string, args []string) (kind string, amount int64, targets []Target, ok bool, err error) {
	if len(args) < 2 {
		return "", 0, nil, false, nil
	}
	word, rest := splitTargets(input, args)
	if targets, err = resolvePlayers(src, word); err != nil {
		return "", 0, nil, false, err
	}
	if len(rest) < 1 {
		return "", 0, nil, false, nil
	}
	amount, valid := parseInteger(rest[0])
	if !valid {
		return "", 0, nil, false, nil
	}
	kind = "points"
	if len(rest) > 1 {
		switch rest[1] {
		case "points", "levels":
			kind = rest[1]
		default:
			return "", 0, nil, false, nil
		}
	}
	return kind, amount, targets, true, nil
}

func experienceFeedback(src Source, tracker *responseTracker[Target], failedKey, prefix string, amount int64) (int32, error) {
	return tracker.feedback(src, failedKey, prefix, Target.DisplayName, func(who protocol.Text, _ int) []protocol.Text {
		return []protocol.Text{entityCount(int(amount)), who}
	})
}
