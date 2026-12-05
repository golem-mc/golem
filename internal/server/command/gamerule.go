package command

import (
	"math"
	"strconv"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
)

var Gamerule = Command{
	Name:   "gamerule",
	Level:  PermLevelGamemasters,
	Build:  gameruleNode,
	Run:    discardResult(runGamerule),
	Result: runGamerule,
}

const (
	gameruleQueryKey  = "commands.gamerule.query"
	gameruleSetKey    = "commands.gamerule.set"
	gameruleNotSetKey = "commands.gamerule.not_set"
)

func gameruleNode() *Node {
	node := &Node{
		Type:     NodeLiteral,
		Name:     "gamerule",
		Required: PermLevelGamemasters,
	}
	for _, id := range world.GameRuleTreeOrder {
		rule, ok := world.RuleByID(id)
		if !ok {
			continue
		}
		for _, name := range []string{rule.ID, "minecraft:" + rule.ID} {
			ruleNode := &Node{
				Type:       NodeLiteral,
				Name:       name,
				Executable: true,
			}
			if value := gameruleValueArg(&rule); value != nil {
				ruleNode.Children = []*Node{value}
			}
			node.Children = append(node.Children, ruleNode)
		}
	}
	return node
}

func gameruleValueArg(rule *world.GameRule) *Node {
	switch rule.Kind {
	case world.RuleBool:
		return &Node{
			Type:       NodeArgument,
			Name:       "value",
			Executable: true,
			Parser:     ParserBool,
		}
	case world.RuleInt:
		flags := 0
		if rule.Min > math.MinInt32 {
			flags |= 0x01
		}
		if rule.Max < math.MaxInt32 {
			flags |= 0x02
		}
		return &Node{
			Type:       NodeArgument,
			Name:       "value",
			Executable: true,
			Parser:     ParserInteger,
			Int:        &IntArg{Min: rule.Min, Max: rule.Max, HasMin: flags&0x01 != 0, HasMax: flags&0x02 != 0},
		}
	}
	return nil
}

func runGamerule(src Source, input string, args []string) (int32, error) {
	if len(args) == 0 {
		src.Debug("incomplete gamerule command")
		return 0, nil
	}

	id := strings.TrimPrefix(args[0], "minecraft:")
	kind, min, max, ok := world.RuleBounds(id)
	if !ok {
		src.Debug("unknown gamerule", "rule", args[0])
		return 0, nil
	}

	if len(args) == 1 {
		return resultOf(gameruleResult(src, id, kind), src.Feedback(gameruleQueryKey,
			protocol.Text{Text: id}, GameRuleValueText(src, id, kind)))
	}

	value := wordsIn(input, args, 1, len(args)-1)
	if v, valid := gameruleValue(kind, min, max, value); valid && v == gameruleResult(src, id, kind) {
		return 0, refuse(src, gameruleNotSetKey, protocol.Text{Text: id}, GameRuleValueText(src, id, kind))
	}
	if !SetGamerule(src, id, value) {
		src.Debug("gamerule value did not parse", "rule", id, "value", strings.Join(args[1:], " "))
		return 0, nil
	}
	if err := feedbackToAdmins(src, gameruleSetKey,
		protocol.Text{Text: id}, GameRuleValueText(src, id, kind)); err != nil {
		return 0, err
	}
	src.Info("gamerule set", "rule", id, "value", GameRuleValueText(src, id, kind).Text, "by", src.Name())
	return gameruleResult(src, id, kind), nil
}

func gameruleResult(src Source, id string, kind world.RuleKind) int32 {
	switch kind {
	case world.RuleBool:
		if src.BoolRule(world.RuleIndex(id)) {
			return 1
		}
	case world.RuleInt:
		return int32(src.IntRule(world.RuleIndex(id)))
	}
	return 0
}

func SetGamerule(src Source, id, value string) bool {
	kind, min, max, ok := world.RuleBounds(id)
	if !ok {
		return false
	}
	v, valid := gameruleValue(kind, min, max, value)
	if !valid {
		return false
	}
	switch kind {
	case world.RuleBool:
		src.SetBoolRule(world.RuleIndex(id), v == 1)
	case world.RuleInt:
		src.SetIntRule(world.RuleIndex(id), v)
	}
	src.RuleChanged(id)
	return true
}

func gameruleValue(kind world.RuleKind, min, max int32, value string) (int32, bool) {
	switch kind {
	case world.RuleBool:
		v, valid := gameruleBoolValue(value)
		if v {
			return 1, valid
		}
		return 0, valid
	case world.RuleInt:
		return gameruleIntValue(value, min, max)
	}
	return 0, false
}

func gameruleBoolValue(value string) (bool, bool) {
	v, n, err := readStringValue(value)
	if err != nil || n != len(value) {
		return false, false
	}
	switch v {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}

func gameruleIntValue(value string, min, max int32) (int32, bool) {
	r := &coordReader{s: value}
	v, err := r.readInt()
	if err != nil || r.canRead() {
		return 0, false
	}
	if v < min || v > max {
		return 0, false
	}
	return v, true
}

func GameRuleValueText(src Source, id string, kind world.RuleKind) protocol.Text {
	switch kind {
	case world.RuleBool:
		if src.BoolRule(world.RuleIndex(id)) {
			return protocol.Text{Text: "true"}
		}
		return protocol.Text{Text: "false"}
	case world.RuleInt:
		return protocol.Text{Text: strconv.FormatInt(int64(src.IntRule(world.RuleIndex(id))), 10)}
	}
	return protocol.Text{}
}
