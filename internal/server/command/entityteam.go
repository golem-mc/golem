package command

import (
	"encoding/binary"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/scoreboard"
	"github.com/golem-mc/golem/nbt"
	"github.com/google/uuid"
)

type TeamEntity interface {
	Entity
	Team() string
}

func TeamFormattedName(board Scoreboard, holder string, name protocol.Text) protocol.Text {
	t, ok := board.MemberTeam(holder)
	if !ok {
		return name
	}
	text := protocol.Text{Extra: []protocol.Text{teamComponent(t.Prefix), name, teamComponent(t.Suffix)}}
	if t.Color != scoreboard.NoColor {
		text.Color = scoreboard.TeamColors()[t.Color]
	}
	return text
}

func teamComponent(tag nbt.Tag) protocol.Text {
	if tag == nil {
		return protocol.Text{}
	}
	text, _ := protocol.StyledTextOf(tag)
	return text
}

func EntityDisplayName(board Scoreboard, entityType string, identity uuid.UUID, name protocol.Text) protocol.Text {
	text := TeamFormattedName(board, identity.String(), name)
	if text.Raw != nil {
		text = protocol.Text{Extra: []protocol.Text{text}}
	}
	text.Insertion = identity.String()
	var words [4]uint32
	for i := range words {
		words[i] = binary.BigEndian.Uint32(identity[i*4 : (i+1)*4])
	}
	text.HoverEntity = &protocol.HoverEntity{Name: name, ID: entityType, UUID: words}
	return text
}

func JoinTagTeam(board Scoreboard, identity uuid.UUID, tag nbt.Compound) (string, bool) {
	team, ok := nbt.Get[nbt.String](tag, "Team")
	if !ok {
		return "", false
	}
	if _, exists := board.Team(string(team)); !exists {
		return string(team), false
	}
	board.JoinTeam(string(team), []string{identity.String()})
	return string(team), true
}
