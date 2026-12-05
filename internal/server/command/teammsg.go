package command

import (
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
)

var (
	TeamMsg = Command{
		Name:   "teammsg",
		Level:  0,
		Build:  teamMsgNode,
		Run:    discardResult(runTeamMsg),
		Result: runTeamMsg,
	}
	Tm = Command{
		Name:  "tm",
		Level: 0,
		Build: func() *Node { return &Node{Type: NodeLiteral, Name: "tm", RedirectName: "teammsg"} },
	}
)

func teamMsgNode() *Node {
	return &Node{Type: NodeLiteral, Name: "teammsg", Children: []*Node{{
		Type: NodeArgument, Name: "message", Parser: ParserMessage, Greedy: true, Executable: true}}}
}

func runTeamMsg(src Source, input string, _ []string) (int32, error) {
	_, message, _ := strings.Cut(input, " ")
	if message == "" {
		src.Debug("incomplete teammsg command")
		return 0, nil
	}
	self := src.SelfEntity()
	if self == nil {
		return 0, refuse(src, "permissions.requires.entity")
	}
	board := src.Scoreboard()
	name, ok := board.PlayerTeam(entityHolder(self).Name)
	if !ok {
		return 0, refuse(src, "commands.teammsg.failed.noteam")
	}
	var receivers []Target
	for _, p := range src.OnlineTargets() {
		if p.UUID() == self.UUID() {
			receivers = append(receivers, p)
		} else if t, _ := board.PlayerTeam(p.Name()); t == name {
			receivers = append(receivers, p)
		}
	}
	if len(receivers) == 0 {
		return 0, nil
	}
	team, _ := board.Team(name)
	to := teamName(team)
	to.ClickCommand = "/teammsg "
	to.HoverText = &protocol.Text{Translate: "chat.type.team.hover"}
	resolved := resolveChatMessage(src, message)
	from := src.DisplayName()
	argument := src.ChatArgument("message")
	for _, p := range receivers {
		p.TeamMessage(p.UUID() == self.UUID(), from, argument, to, resolved)
	}
	return int32(len(receivers)), nil
}
