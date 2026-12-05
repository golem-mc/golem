package command

import (
	"errors"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

const (
	argumentEntityNotFoundKey  = "argument.entity.notfound.entity"
	argumentPlayerNotFoundKey  = "argument.entity.notfound.player"
	argumentProfileNotFoundKey = "argument.player.unknown"
)

var ErrRefused = errors.New("command refused")

func refuse(src Source, key string, with ...protocol.Text) error {
	var err error
	if len(with) == 0 {
		err = src.Error(key)
	} else {
		err = src.ErrorWith(key, with...)
	}
	if err != nil {
		return err
	}
	return ErrRefused
}

func resolveEntities(src Source, word string) ([]Entity, error) {
	return resolveAs(src, word, argumentEntityNotFoundKey, false)
}

func resolvePlayers(src Source, word string) ([]Target, error) {
	targets, err := resolveAs(src, word, argumentPlayerNotFoundKey, true)
	if err != nil {
		return nil, err
	}
	players := make([]Target, len(targets))
	for i, entity := range targets {
		players[i] = entity.(Target)
	}
	return players, nil
}

func resolveAs(src Source, word string, notFoundKey string, playersOnly bool) ([]Entity, error) {
	sel, err := parsedSelector(word, src.PermLevel() >= PermLevelGamemasters)
	if err != nil {
		return nil, err
	}
	var found []Entity
	if playersOnly {
		found = asEntities(sel.findPlayers(src))
	} else {
		found = sel.findEntities(src)
	}
	if len(found) == 0 {
		if err := src.Error(notFoundKey); err != nil {
			return nil, err
		}
		return nil, ErrRefused
	}
	return found, nil
}

func resolveEntitiesOrSelf(src Source, word string) ([]Entity, error) {
	if word != "" {
		return resolveEntities(src, word)
	}
	if self := src.SelfEntity(); self != nil {
		return []Entity{self}, nil
	}
	if err := src.Error("permissions.requires.entity"); err != nil {
		return nil, err
	}
	return nil, ErrRefused
}

func resolvePlayersOrSelf(src Source, word string) ([]Target, error) {
	if word != "" {
		return resolvePlayers(src, word)
	}
	if self, ok := src.SelfEntity().(Target); ok {
		return []Target{self}, nil
	}
	if err := src.Error("permissions.requires.player"); err != nil {
		return nil, err
	}
	return nil, ErrRefused
}

func splitTargets(input string, args []string) (word string, rest []string) {
	if len(args) == 0 {
		return "", args
	}
	word, span := selectorWordIn(input, args, 0)
	return word, args[span:]
}

func resolveProfiles(src Source, word string) ([]player.Profile, error) {
	if strings.HasPrefix(word, "@") {
		targets, err := resolvePlayers(src, word)
		if err != nil {
			return nil, err
		}
		profiles := make([]player.Profile, len(targets))
		for i, target := range targets {
			profiles[i] = target.Profile()
		}
		return profiles, nil
	}
	for _, target := range src.OnlineTargets() {
		if strings.EqualFold(target.Name(), word) {
			return []player.Profile{target.Profile()}, nil
		}
	}
	for _, profile := range src.KnownProfiles() {
		if strings.EqualFold(profile.Name, word) {
			return []player.Profile{profile}, nil
		}
	}
	if src.OnlineMode() {
		if profile, ok := src.LookupProfile(word); ok {
			return []player.Profile{profile}, nil
		}
	} else {
		return []player.Profile{{UUID: protocol.OfflineUUID(word), Name: word}}, nil
	}
	if err := src.Error(argumentProfileNotFoundKey); err != nil {
		return nil, err
	}
	return nil, ErrRefused
}

func targetMessage(input string, args []string) (string, bool) {
	tokens := Tokenize(input)
	span, _ := selectorScan(args)
	if len(tokens) < 2+span {
		return "", false
	}
	return input[tokens[1+span].Start:], true
}

func formatNames(targets []Target) protocol.Text {
	return formatDisplayNames(asEntities(targets))
}

func bareProfileNames(profiles []player.Profile) protocol.Text {
	names := make([]string, len(profiles))
	for i, profile := range profiles {
		names[i] = profile.Name
	}
	return bareNameList(names)
}

func bareNameList(names []string) protocol.Text {
	switch len(names) {
	case 0:
		return protocol.Text{Text: ""}
	case 1:
		return protocol.Text{Text: names[0]}
	}
	extra := make([]protocol.Text, 0, len(names)*2-1)
	for i, name := range names {
		if i > 0 {
			extra = append(extra, protocol.Text{Text: ", ", Color: protocol.ColorGray})
		}
		extra = append(extra, protocol.Text{Text: name})
	}
	return protocol.Text{Extra: extra}
}

func formatDisplayNames(entities []Entity) protocol.Text {
	switch len(entities) {
	case 0:
		return protocol.Text{Text: ""}
	case 1:
		return entities[0].DisplayName()
	}
	extra := make([]protocol.Text, 0, len(entities)*2-1)
	for i, entity := range entities {
		if i > 0 {
			extra = append(extra, protocol.Text{Text: ", ", Color: protocol.ColorGray})
		}
		extra = append(extra, entity.DisplayName())
	}
	return protocol.Text{Extra: extra}
}

func entityFraction(f float32) protocol.Text {
	return protocol.Text{Float: &f}
}

func entityCount(n int) protocol.Text {
	count := int64(n)
	return protocol.Text{Number: &count}
}
