package command

import (
	"github.com/golem-mc/golem/internal/protocol"
)

var Kick = Command{
	Name:   "kick",
	Level:  PermLevelAdmins,
	Build:  kickNode,
	Run:    discardResult(runKick),
	Result: runKick,
}

func kickNode() *Node {
	return &Node{
		Type:     NodeLiteral,
		Name:     "kick",
		Required: PermLevelAdmins,
		Children: []*Node{
			{
				Type:       NodeArgument,
				Name:       "targets",
				Executable: true,
				Parser:     ParserEntity,
				EntityArg:  &EntityArg{PlayersOnly: true},
				Children: []*Node{
					{
						Type:       NodeArgument,
						Name:       "reason",
						Executable: true,
						Parser:     ParserMessage,
						Greedy:     true,
					},
				},
			},
		},
	}
}

func runKick(src Source, input string, args []string) (int32, error) {
	if len(args) == 0 {
		src.Debug("incomplete kick command")
		return 0, nil
	}
	word, _ := splitTargets(input, args)
	targets, err := resolvePlayers(src, word)
	if err != nil {
		return 0, err
	}
	reason := protocol.Text{Translate: "multiplayer.disconnect.kicked"}
	if text, ok := targetMessage(input, args); ok {
		reason = resolveChatMessage(src, text)
	}
	for _, target := range targets {
		if err := feedbackToAdmins(src, "commands.kick.success", target.DisplayName(), reason); err != nil {
			return 0, err
		}
		target.Disconnect(reason)
	}
	return int32(len(targets)), nil
}
