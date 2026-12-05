package command

import (
	"github.com/golem-mc/golem/internal/commandsyntax"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
)

var Gamemode = Command{
	Name:   "gamemode",
	Level:  PermLevelGamemasters,
	Build:  gamemodeNode,
	Run:    discardResult(runGamemode),
	Result: runGamemode,
}

var gameModeNames = commandsyntax.GameModeNames

func gameModeName(mode int32) protocol.Text {
	if mode >= 0 && int(mode) < len(gameModeNames) {
		return protocol.Text{Translate: "gameMode." + gameModeNames[mode]}
	}
	return protocol.Text{}
}

func parseGameMode(word string) (int32, bool) {
	for mode, name := range gameModeNames {
		if name == word {
			return int32(mode), true
		}
	}
	return 0, false
}

func gamemodeNode() *Node {
	return &Node{
		Type:     NodeLiteral,
		Name:     "gamemode",
		Required: PermLevelGamemasters,
		Children: []*Node{
			gamemodeArgNode(runnable(entityArg("target", &EntityArg{PlayersOnly: true}))),
		},
	}
}

func gamemodeArgNode(children ...*Node) *Node {
	return &Node{
		Type:       NodeArgument,
		Name:       "gamemode",
		Executable: true,
		Parser:     ParserGamemode,
		Suggests:   AskServerSuggestion,
		Completions: func(ctx any, partial string) (int, []string) {
			return 0, Suggestions(partial, "adventure", "creative", "spectator", "survival")
		},
		Children: children,
	}
}

func runGamemode(src Source, input string, args []string) (int32, error) {
	if len(args) == 0 {
		src.Debug("incomplete gamemode command")
		return 0, nil
	}
	mode, ok := parseGameMode(args[0])
	if !ok {
		src.Debug("unknown game mode", "mode", args[0])
		return 0, nil
	}

	word, _ := splitTargets(input, args[1:])
	targets, err := resolvePlayersOrSelf(src, word)
	if err != nil {
		return 0, err
	}
	own, _ := src.SelfEntity().(Target)
	count := 0
	for _, target := range targets {
		if target == own {
			changed, err := setOwnGameMode(src, target, mode)
			if err != nil {
				return 0, err
			}
			if changed {
				count++
			}
			continue
		}
		if !target.SetGameMode(mode) {
			continue
		}
		if src.BoolRule(world.RuleSendFeedback) {
			target.Notify(protocol.Text{Translate: "gameMode.changed", With: []protocol.Text{gameModeName(mode)}})
		}
		count++
		if !wantsFeedback(src) {
			continue
		}
		if err := feedbackToAdmins(src, "commands.gamemode.success.other", target.DisplayName(), gameModeName(mode)); err != nil {
			return 0, err
		}
	}
	return int32(count), nil
}

func setOwnGameMode(src Source, target Target, mode int32) (bool, error) {
	if !target.SetGameMode(mode) {
		return false, nil
	}
	return true, feedbackToAdmins(src, "commands.gamemode.success.self", gameModeName(mode))
}

func SetOwnGameMode(src Source, mode int32) error {
	target, ok := src.SelfEntity().(Target)
	if !ok {
		return nil
	}
	_, err := setOwnGameMode(src, target, mode)
	return err
}
