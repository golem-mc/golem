package command

import (
	"strconv"

	"github.com/golem-mc/golem/internal/protocol"
)

var Seed = Command{
	Name:   "seed",
	Level:  PermLevelGamemasters,
	Build:  seedNode,
	Run:    discardResult(runSeed),
	Result: runSeed,
}

func seedNode() *Node {
	return &Node{
		Type:       NodeLiteral,
		Name:       "seed",
		Executable: true,
		Required:   PermLevelGamemasters,
	}
}

func runSeed(src Source, input string, args []string) (int32, error) {
	seed := strconv.FormatInt(src.Seed(), 10)
	err := src.Feedback("commands.seed.success", protocol.Text{
		Translate: "chat.square_brackets",
		With: []protocol.Text{{
			Text:      seed,
			Color:     protocol.ColorGreen,
			ClickCopy: seed,
			HoverText: &protocol.Text{Translate: "chat.copy.click"},
			Insertion: seed,
		}},
	})
	if err != nil {
		return 0, err
	}
	return int32(src.Seed()), nil
}
