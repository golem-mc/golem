package command

import (
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/google/uuid"
)

var Op = Command{
	Name:   "op",
	Level:  PermLevelAdmins,
	Build:  opNode,
	Run:    discardResult(runOp),
	Result: runOp,
}

func opNode() *Node {
	return &Node{
		Type:     NodeLiteral,
		Name:     "op",
		Required: PermLevelAdmins,
		Children: []*Node{
			{
				Type:        NodeArgument,
				Name:        "targets",
				Executable:  true,
				Parser:      ParserGameProfile,
				EntityArg:   profileTargets(),
				Suggests:    AskServerSuggestion,
				Completions: EntityCompletions,
			},
		},
	}
}

func runOp(src Source, input string, args []string) (int32, error) {
	if len(args) == 0 {
		src.Debug("incomplete op command")
		return 0, nil
	}
	return changeOp(src, input, args, true)
}

func changeOp(src Source, input string, args []string, grant bool) (int32, error) {
	word, _ := splitTargets(input, args)
	profiles, err := resolveProfiles(src, word)
	if err != nil {
		return 0, err
	}

	online := make(map[uuid.UUID]Target)
	for _, target := range src.OnlineTargets() {
		online[target.Profile().UUID] = target
	}

	creatingList := grant && !src.OpListExists()
	var changed []player.Profile
	for _, profile := range profiles {
		if src.OpListed(profile) == grant {
			continue
		}
		level := 0
		if grant {
			level = src.DefaultOpLevel()
		}
		if grant {
			src.GrantOp(profile, level)
		} else {
			src.RevokeOp(profile)
		}
		if target := online[profile.UUID]; target != nil {
			target.SetPermLevel(level)
		}
		changed = append(changed, profile)
	}

	if len(changed) == 0 {
		key := "commands.op.failed"
		if !grant {
			key = "commands.deop.failed"
		}
		if err := src.Error(key); err != nil {
			return 0, err
		}
		return 0, ErrRefused
	}

	key := "commands.op.success"
	if !grant {
		key = "commands.deop.success"
	}
	for _, profile := range changed {
		if target := online[profile.UUID]; target != nil {
			target.ResendPermissionState()
		}
	}
	if err := feedbackToAdmins(src, key, bareProfileNames(changed)); err != nil {
		return 0, err
	}
	if creatingList {
		changedIDs := make(map[uuid.UUID]bool, len(changed))
		for _, profile := range changed {
			changedIDs[profile.UUID] = true
		}
		for _, target := range src.OnlineTargets() {
			if changedIDs[target.Profile().UUID] {
				continue
			}
			level := src.OpListLevel(target.Profile())
			if level != target.PermLevel() {
				target.SetPermLevel(level)
				target.ResendPermissionState()
			}
		}
	}
	return int32(len(changed)), nil
}
