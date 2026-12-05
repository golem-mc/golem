package command

import (
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
)

var Difficulty = Command{
	Name:   "difficulty",
	Level:  PermLevelGamemasters,
	Build:  difficultyNode,
	Run:    discardResult(runDifficulty),
	Result: runDifficulty,
}

var difficultyNames = []string{"peaceful", "easy", "normal", "hard"}

func difficultyNameText(d uint8) protocol.Text {
	if int(d) < len(difficultyNames) {
		return protocol.Text{Translate: "options.difficulty." + difficultyNames[d]}
	}
	return protocol.Text{}
}

func parseDifficultyArg(word string) (uint8, bool) {
	for d, name := range difficultyNames {
		if strings.EqualFold(name, word) {
			return uint8(d), true
		}
	}
	return 0, false
}

func difficultyNode() *Node {
	node := &Node{
		Type:       NodeLiteral,
		Name:       "difficulty",
		Executable: true,
		Required:   PermLevelGamemasters,
	}
	for _, name := range difficultyNames {
		node.Children = append(node.Children, &Node{
			Type:       NodeLiteral,
			Name:       name,
			Executable: true,
		})
	}
	return node
}

func runDifficulty(src Source, input string, args []string) (int32, error) {
	if len(args) > 0 {
		d, ok := parseDifficultyArg(args[0])
		if !ok {
			src.Debug("unknown difficulty", "difficulty", args[0])
			return 0, nil
		}
		if d == src.Difficulty() {
			return 0, refuse(src, "commands.difficulty.failure", difficultyNameText(d))
		}
		src.SetDifficulty(d)
		if err := feedbackToAdmins(src, "commands.difficulty.success", difficultyNameText(d)); err != nil {
			return 0, err
		}
		src.BroadcastDifficulty()
		src.Info("difficulty set", "difficulty", difficultyNames[src.Difficulty()], "by", src.Name())
		return 0, nil
	}
	return resultOf(int32(src.Difficulty()), src.Feedback("commands.difficulty.query", difficultyNameText(src.Difficulty())))
}
