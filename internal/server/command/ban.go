package command

import (
	"github.com/golem-mc/golem/internal/protocol"
)

var Ban = Command{
	Name:   "ban",
	Level:  PermLevelAdmins,
	Build:  banNode,
	Run:    discardResult(runBan),
	Result: runBan,
}

func banNode() *Node {
	return &Node{
		Type:     NodeLiteral,
		Name:     "ban",
		Required: PermLevelAdmins,
		Children: []*Node{
			{
				Type:       NodeArgument,
				Name:       "targets",
				Executable: true,
				Parser:     ParserGameProfile,
				EntityArg:  profileTargets(),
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

func runBan(src Source, input string, args []string) (int32, error) {
	if len(args) == 0 {
		src.Debug("incomplete ban command")
		return 0, nil
	}
	word, _ := splitTargets(input, args)
	profiles, err := resolveProfiles(src, word)
	if err != nil {
		return 0, err
	}
	reason, hasReason := targetMessage(input, args)
	if hasReason {
		reason = resolveChatMessage(src, reason).Plain()
	}
	banned := 0
	for _, profile := range profiles {
		target, added := src.BanPlayer(profile, reason)
		if !added {
			continue
		}
		banned++
		shown := banReasonText(reason, hasReason)
		if err := feedbackToAdmins(src, "commands.ban.success", protocol.Text{Text: profile.Name}, shown); err != nil {
			return 0, err
		}
		if target != nil {
			target.Disconnect(protocol.Text{Translate: "multiplayer.disconnect.banned"})
		}
	}
	if banned == 0 {
		return 0, refuse(src, "commands.ban.failed")
	}
	return int32(banned), nil
}

func banReasonText(reason string, hasReason bool) protocol.Text {
	if !hasReason {
		return protocol.Text{Translate: "multiplayer.disconnect.banned.reason.default"}
	}
	return protocol.Text{Text: reason}
}
