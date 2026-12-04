package server

import (
	"errors"
	"log/slog"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
)

func (s *Server) RunLine(line string) []protocol.Text {
	return s.runPluginLine(s.consoleSource(), line, nil, pluginruntime.ServerCommand)
}

func (s *Server) RunRconLine(line string) []protocol.Text {
	return s.runPluginLine(s.rconSource(), line, nil, pluginruntime.RemoteServerCommand)
}

func (s *Server) runLine(src *consoleSource, line string) []protocol.Text {
	return s.runStrippedLine(src, strings.TrimPrefix(line, "/"))
}

func (s *Server) runStrippedLine(src *consoleSource, line string) []protocol.Text {
	if _, err := runSourceCommand(src, line, command.Tokenize(line), src.failure); err != nil && !errors.Is(err, command.ErrRefused) {
		slog.Error("console command failed", "input", line, "error", err)
	}
	return src.out
}

func (s *Server) Suggest(text string) (int, []string) {
	src := s.consoleSource()
	if !s.pluginCommands.active.Load() {
		return command.Suggest(src.CommandTree(), text, src)
	}
	var at int
	var matches []string
	s.plugins.Call(func() { at, matches = command.Suggest(src.CommandTree(), text, src) })
	return at, matches
}

func (s *Server) Stop() { s.RequestStop() }

func (s *Server) RequestStop() {
	s.stopOnce.Do(func() { close(s.stopReq) })
}

func (s *Server) StopRequested() <-chan struct{} { return s.stopReq }
