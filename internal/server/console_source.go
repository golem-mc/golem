package server

import (
	"log/slog"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/chatsecurity"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/google/uuid"
)

const consoleSourceName = "Server"

const rconSourceName = "Rcon"

type consoleSource struct {
	worldScope
	name  string
	rcon  bool
	level int
	spawn world.SpawnPos
	// out collects feedback, refusals and parse errors in order.
	out []protocol.Text
}

func (s *Server) consoleSource() *consoleSource {
	return s.newConsoleSource(consoleSourceName, false)
}

func (s *Server) rconSource() *consoleSource {
	return s.newConsoleSource(rconSourceName, true)
}

func (s *Server) gameLoopSource() *consoleSource {
	src := s.consoleSource()
	src.level = command.PermLevelGamemasters
	return src
}

func (s *Server) newConsoleSource(name string, rcon bool) *consoleSource {
	dim, spawn := s.worldSpawn()
	src := &consoleSource{name: name, rcon: rcon, level: command.PermLevelOwners, spawn: spawn}
	src.worldScope = worldScope{srv: s, in: func() *dimension { return dim }, by: src.Profile}
	return src
}

func (src *consoleSource) position() player.Position {
	return player.Position{X: float64(src.spawn.X), Y: float64(src.spawn.Y), Z: float64(src.spawn.Z)}
}

func (src *consoleSource) Name() string { return src.name }

func (src *consoleSource) DisplayName() protocol.Text {
	return protocol.Text{Text: src.name}
}

func (src *consoleSource) Profile() player.Profile {
	return player.Profile{UUID: uuid.Nil, Name: src.name}
}

func (src *consoleSource) ChatArgument(string) *chatsecurity.Message { return nil }

func (src *consoleSource) Position() player.Position { return src.position() }

func (src *consoleSource) EyePosition() player.Position { return src.position() }

func (src *consoleSource) PermLevel() int { return src.level }

func (src *consoleSource) Debug(msg string, args ...any) { slog.Debug(msg, args...) }

func (src *consoleSource) Info(msg string, args ...any) { slog.Info(msg, args...) }

func (src *consoleSource) Feedback(key string, with ...protocol.Text) error {
	return src.FeedbackText(protocol.Text{Translate: key, With: with})
}

func (src *consoleSource) FeedbackText(text protocol.Text) error {
	src.out = append(src.out, text)
	return nil
}

func (src *consoleSource) InformAdmins(message protocol.Text) {
	src.informAdminsAs(src.DisplayName(), message)
}

func (src *consoleSource) informAdminsAs(name, message protocol.Text) {
	if src.rcon && !src.srv.Config.BroadcastRconToOps {
		return
	}
	if !src.rcon && !src.srv.Config.BroadcastConsoleToOps {
		return
	}
	src.srv.informAdmins(uuid.Nil, src.rcon, name, message)
}

func (src *consoleSource) Message(text protocol.Text) error {
	src.out = append(src.out, text)
	return nil
}

func (src *consoleSource) Error(key string) error {
	src.failure(protocol.Text{Translate: key})
	return nil
}

func (src *consoleSource) ErrorWith(key string, with ...protocol.Text) error {
	src.failure(protocol.Text{Translate: key, With: with})
	return nil
}

func (src *consoleSource) failure(message protocol.Text) {
	src.out = append(src.out, protocol.Text{Color: protocol.ColorRed, Extra: []protocol.Text{message}})
}

func (src *consoleSource) fail(key string, with []string, input string, cursor int, noContext bool) {
	message := protocol.Text{Translate: key}
	for _, value := range with {
		message.With = append(message.With, protocol.Text{Text: value})
	}
	src.failure(message)
	if noContext {
		return
	}
	src.failure(commandErrorContext(input, cursor))
}

func (src *consoleSource) CommandTree() *command.Node {
	return src.srv.pluginCommandTree(src, src.level)
}

func (src *consoleSource) SelfEntity() command.Entity { return nil }

func (src *consoleSource) AnchorEyes() bool { return false }

func (src *consoleSource) InContext(ctx command.Context) (command.Source, bool) {
	return execOver(src, src.worldScope, ctx)
}

func (src *consoleSource) OutgoingMessage(_ protocol.Text, _ *chatsecurity.Message, to protocol.Text, resolved protocol.Text) {
	src.out = append(src.out, protocol.Text{
		Translate: "commands.message.display.outgoing",
		With:      []protocol.Text{to, resolved},
	})
}

func (src *consoleSource) Silent() bool { return false }
