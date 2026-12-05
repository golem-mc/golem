package command

import (
	"strconv"

	"github.com/golem-mc/golem/internal/protocol"
)

var List = Command{
	Name:   "list",
	Level:  0,
	Build:  listNode,
	Run:    discardResult(runList),
	Result: runList,
}

const (
	listPlayersKey   = "commands.list.players"
	listNameAndIDKey = "commands.list.nameAndId"
)

func listNode() *Node {
	return &Node{
		Type:       NodeLiteral,
		Name:       "list",
		Executable: true,
		Children: []*Node{
			{
				Type:       NodeLiteral,
				Name:       "uuids",
				Executable: true,
			},
		},
	}
}

func runList(src Source, input string, args []string) (int32, error) {
	showUUIDs := len(args) > 0 && args[0] == "uuids"
	targets := src.OnlineTargets()
	return resultOf(int32(len(targets)), src.Feedback(listPlayersKey,
		protocol.Text{Text: strconv.Itoa(len(targets))},
		protocol.Text{Text: strconv.Itoa(src.MaxPlayers())},
		playerListText(targets, showUUIDs)))
}

func playerListText(targets []Target, showUUIDs bool) protocol.Text {
	switch len(targets) {
	case 0:
		return protocol.Text{Text: ""}
	case 1:
		return playerNameText(targets[0], showUUIDs)
	}
	extra := make([]protocol.Text, 0, len(targets)*2-1)
	for i, p := range targets {
		if i > 0 {
			extra = append(extra, protocol.Text{Text: ", ", Color: protocol.ColorGray})
		}
		extra = append(extra, playerNameText(p, showUUIDs))
	}
	return protocol.Text{Extra: extra}
}

func playerNameText(p Target, showUUIDs bool) protocol.Text {
	if showUUIDs {
		return protocol.Text{
			Translate: listNameAndIDKey,
			With: []protocol.Text{
				{Text: p.Profile().Name},
				{Text: p.Profile().UUID.String()},
			},
		}
	}
	return p.DisplayName()
}
