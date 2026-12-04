package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/chatsecurity"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/player"
)

func (c *client) InContext(ctx command.Context) (command.Source, bool) {
	return execOver(c, c.worldScope, ctx)
}

func (c *client) AnchorEyes() bool { return false }

func (s *Server) findDimension(name string) *dimension {
	for _, d := range s.allDims() {
		if d.name == name {
			return d
		}
	}
	return nil
}

func execOver(runner command.Source, home worldScope, ctx command.Context) (command.Source, bool) {
	s := &execSource{runnerSource: runnerSource{runner}, worldScope: home}
	if ctx.HasPos {
		s.pos = ctx.Pos
		s.hasPos = true
	}
	if ctx.HasDim {
		dim := home.srv.findDimension(ctx.Dim)
		if dim == nil {
			return nil, false
		}
		s.dim = dim
		s.hasDim = true
		s.in = dim.here
		if s.in == nil {
			s.in = func() *dimension { return dim }
		}
	}
	if ctx.Executor != nil {
		s.executor = ctx.Executor
		s.hasExec = true
	}
	s.eyes = ctx.Eyes
	s.quiet = ctx.Quiet
	s.silent = ctx.Silent
	return s, true
}

type execSource struct {
	worldScope
	runnerSource
	pos      player.Position
	hasPos   bool
	dim      *dimension
	hasDim   bool
	executor command.Entity
	hasExec  bool
	eyes     bool
	quiet    bool
	silent   bool
}

type runnerSource struct{ command.Source }

func (s *execSource) Position() player.Position {
	if s.hasPos {
		return s.pos
	}
	return s.Source.Position()
}

func (s *execSource) EyePosition() player.Position {
	if s.hasPos {
		p := s.pos
		if s.hasExec {
			p.Y += s.executor.EyePosition().Y - s.executor.Position().Y
		}
		return p
	}
	return s.Source.EyePosition()
}

func (s *execSource) AnchorEyes() bool { return s.eyes }

func (s *execSource) DisplayName() protocol.Text {
	if s.hasExec {
		return s.executor.DisplayName()
	}
	return s.Source.DisplayName()
}

func (s *execSource) BroadcastSay(message *chatsecurity.Message, resolved protocol.Text) {
	s.srv.broadcastCommandChat("minecraft:say_command", s.DisplayName(), message, resolved, s.enqueueChatRelay)
}

func (s *execSource) BroadcastMe(message *chatsecurity.Message, resolved protocol.Text) {
	s.srv.broadcastCommandChat("minecraft:emote_command", s.DisplayName(), message, resolved, s.enqueueChatRelay)
}

func (s *execSource) enqueueChatRelay(fn func()) {
	if runner, ok := s.Source.(interface{ enqueueChatRelay(func()) }); ok {
		runner.enqueueChatRelay(fn)
	} else {
		s.srv.plugins.Enqueue(fn)
	}
}

func (s *execSource) OutgoingMessage(from protocol.Text, message *chatsecurity.Message, to protocol.Text, resolved protocol.Text) {
	if !s.hasExec {
		s.Source.OutgoingMessage(from, message, to, resolved)
		return
	}
	if body, ok := s.executor.(command.Target); ok {
		body.OutgoingMessage(from, message, to, resolved)
		return
	}
	_ = s.Message(protocol.Text{
		Translate: "commands.message.display.outgoing",
		With:      []protocol.Text{to, resolved},
	})
}

func (s *execSource) SelfEntity() command.Entity {
	if s.hasExec {
		return s.executor
	}
	return s.Source.SelfEntity()
}

func (s *execSource) InContext(ctx command.Context) (command.Source, bool) {
	inner := ctx
	if !ctx.HasPos && s.hasPos {
		inner.Pos = s.pos
		inner.HasPos = true
	}
	if !ctx.HasDim && s.hasDim {
		inner.Dim = s.dim.name
		inner.HasDim = true
	}
	if ctx.Executor == nil && s.hasExec {
		inner.Executor = s.executor
	}
	if !ctx.Eyes {
		inner.Eyes = s.eyes
	}
	if s.quiet {
		inner.Quiet = true
	}
	if s.silent {
		inner.Silent = true
	}
	return s.Source.InContext(inner)
}

func (s *execSource) ChatArgument(name string) *chatsecurity.Message {
	return s.Source.ChatArgument(name)
}

func (s *execSource) Result(success bool, result int32) {
	if sink, ok := s.Source.(command.ResultSink); ok {
		sink.Result(success, result)
	}
}

func (s *execSource) Feedback(key string, with ...protocol.Text) error {
	return s.FeedbackText(protocol.Text{Translate: key, With: with})
}

func (s *execSource) FeedbackText(text protocol.Text) error {
	if s.silent {
		return nil
	}
	return s.Source.FeedbackText(text)
}

func (s *execSource) Message(text protocol.Text) error {
	if s.silent {
		return nil
	}
	return s.Source.Message(text)
}

func (s *execSource) InformAdmins(message protocol.Text) {
	if s.silent {
		return
	}
	if e, ok := s.Source.(adminEchoer); ok {
		e.informAdminsAs(s.DisplayName(), message)
	}
}

func (s *execSource) Error(key string) error {
	if s.quiet || s.silent {
		return nil
	}
	return s.Source.Error(key)
}

func (s *execSource) ErrorWith(key string, with ...protocol.Text) error {
	if s.quiet || s.silent {
		return nil
	}
	return s.Source.ErrorWith(key, with...)
}

func (s *execSource) Silent() bool { return s.silent || s.Source.Silent() }

func (s *execSource) CommandOrigin() command.Source { return s.Source }
