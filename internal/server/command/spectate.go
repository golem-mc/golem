package command

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

var Spectate = Command{
	Name:  "spectate",
	Level: PermLevelGamemasters,
	Build: spectateNode,
	Run:   runSpectate,
}

const (
	spectateSelfKey    = "commands.spectate.self"
	spectateNotSpecKey = "commands.spectate.not_spectator"
	spectateCannotKey  = "commands.spectate.cannot_spectate"
	spectateStartedKey = "commands.spectate.success.started"
	spectateStoppedKey = "commands.spectate.success.stopped"
)

func spectateNode() *Node {
	return &Node{
		Type:       NodeLiteral,
		Name:       "spectate",
		Executable: true,
		Required:   PermLevelGamemasters,
		Children: []*Node{
			runnable(entityArg("target", &EntityArg{Single: true},
				runnable(entityArg("player", &EntityArg{Single: true, PlayersOnly: true})))),
		},
	}
}

func runSpectate(src Source, input string, args []string) (int32, error) {
	word, rest := splitTargets(input, args)

	var target Entity
	if word != "" {
		found, err := resolveEntities(src, word)
		if err != nil {
			return 0, err
		}
		target = found[0]
	}
	playerWord, _ := splitTargets(input, rest)
	players, err := resolvePlayersOrSelf(src, playerWord)
	if err != nil {
		return 0, err
	}
	spectator := players[0]

	if target != nil && target.EntityID() == spectator.EntityID() {
		return resultOf(1, src.Error(spectateSelfKey))
	}
	if spectator.GameModeNumber() != protocol.GameModeSpectator {
		return resultOf(1, src.ErrorWith(spectateNotSpecKey, spectator.DisplayName()))
	}
	if target == nil {
		spectator.SetCamera(spectator)
		return resultOf(1, feedbackToAdmins(src, spectateStoppedKey))
	}
	if id, ok := registry.EntityTypeByName(target.EntityType()); ok && id.Size().TrackingRange == 0 {
		return resultOf(1, src.ErrorWith(spectateCannotKey, target.DisplayName()))
	}
	spectator.SetCamera(target)
	return resultOf(1, feedbackToAdmins(src, spectateStartedKey, target.DisplayName()))
}
