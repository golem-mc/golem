package command

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/chatsecurity"
)

type messageSelector struct {
	start, end int
	entities   []Entity
}

func resolveChatMessage(src Source, message string) protocol.Text {
	if src.PermLevel() < PermLevelGamemasters {
		return protocol.Text{Text: message}
	}
	selectors := messageSelectors(src, message)
	if len(selectors) == 0 {
		return protocol.Text{Text: message}
	}
	out := protocol.Text{Text: message[:selectors[0].start]}
	readTo := selectors[0].start
	for _, sel := range selectors {
		if readTo < sel.start {
			out.Extra = append(out.Extra, protocol.Text{Text: message[readTo:sel.start]})
		}
		out.Extra = append(out.Extra, formatDisplayNames(sel.entities))
		readTo = sel.end
	}
	if readTo < len(message) {
		out.Extra = append(out.Extra, protocol.Text{Text: message[readTo:]})
	}
	return out
}

func messageSelectors(src Source, message string) []messageSelector {
	var selectors []messageSelector
	for at := 0; at < len(message); {
		if message[at] != '@' {
			at++
			continue
		}
		sel, n, err := parseSelectorWord(message[at:], at, true)
		if err != nil {
			at++
			continue
		}
		selectors = append(selectors, messageSelector{
			start:    at,
			end:      at + n,
			entities: sel.findEntities(src),
		})
		at += n
	}
	return selectors
}

func WithChatArguments(src Source, arguments chatsecurity.Arguments) Source {
	return argumentSource{Source: src, arguments: arguments}
}

type argumentSource struct {
	Source
	arguments chatsecurity.Arguments
}

func (s argumentSource) ChatArgument(name string) *chatsecurity.Message {
	message, ok := s.arguments.Message(name)
	if !ok {
		return nil
	}
	return &message
}

func (s argumentSource) InContext(ctx Context) (Source, bool) {
	src, ok := s.Source.InContext(ctx)
	if !ok {
		return nil, false
	}
	if ctx.Silent {
		return src, true
	}
	return WithChatArguments(src, s.arguments), true
}

func (s argumentSource) WantsFeedback() bool { return wantsFeedback(s.Source) }

func (s argumentSource) Result(success bool, result int32) {
	reportResult(s.Source, success, result)
}
