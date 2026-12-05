package command

import (
	"github.com/golem-mc/golem/internal/protocol"
)

var Kill = Command{
	Name:   "kill",
	Level:  PermLevelGamemasters,
	Build:  killNode,
	Run:    discardResult(runKill),
	Result: runKill,
}

func killNode() *Node {
	return &Node{
		Type:       NodeLiteral,
		Name:       "kill",
		Executable: true,
		Required:   PermLevelGamemasters,
		Children: []*Node{
			runnable(entityArg("targets", entityTargets())),
		},
	}
}

func runKill(src Source, input string, args []string) (int32, error) {
	word, _ := splitTargets(input, args)
	targets, err := resolveEntitiesOrSelf(src, word)
	if err != nil {
		return 0, err
	}

	for _, target := range targets {
		target.Kill()
	}

	if !wantsFeedback(src) {
		return int32(len(targets)), nil
	}
	key := "commands.kill.success.single"
	with := []protocol.Text{formatDisplayNames(targets)}
	if len(targets) > 1 {
		key = "commands.kill.success.multiple"
		with = []protocol.Text{entityCount(len(targets))}
	}
	return resultOf(int32(len(targets)), feedbackToAdmins(src, key, with...))
}
