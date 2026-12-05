package command

import (
	"net"

	"github.com/golem-mc/golem/internal/protocol"
)

var PardonIP = Command{
	Name:   "pardon-ip",
	Level:  PermLevelAdmins,
	Build:  pardonIPNode,
	Run:    discardResult(runPardonIP),
	Result: runPardonIP,
}

func pardonIPNode() *Node {
	return &Node{
		Type:     NodeLiteral,
		Name:     "pardon-ip",
		Required: PermLevelAdmins,
		Children: []*Node{
			{
				Type:       NodeArgument,
				Name:       "target",
				Executable: true,
				Parser:     ParserString,
				Properties: func(b *protocol.Buffer) { b.PutVarInt(0) },
				Suggests:   AskServerSuggestion,
				Completions: func(ctx any, partial string) (int, []string) {
					src, ok := ctx.(Source)
					if !ok {
						return 0, nil
					}
					return 0, Suggestions(partial, src.BannedIPs()...)
				},
			},
		},
	}
}

func runPardonIP(src Source, input string, args []string) (int32, error) {
	if len(args) == 0 {
		src.Debug("incomplete pardon-ip command")
		return 0, nil
	}
	target := args[0]
	if net.ParseIP(target) == nil {
		return 0, refuse(src, "commands.pardonip.invalid")
	}
	if !src.PardonIP(target) {
		return 0, refuse(src, "commands.pardonip.failed")
	}
	return resultOf(1, feedbackToAdmins(src, "commands.pardonip.success", protocol.Text{Text: target}))
}
