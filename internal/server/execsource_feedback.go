package server

import (
	"github.com/golem-mc/golem/internal/server/command"
)

func (s *execSource) WantsFeedback() bool {
	if s.silent {
		return false
	}
	if w, ok := s.Source.(command.FeedbackWanter); ok {
		return w.WantsFeedback()
	}
	send, _, logAdmin := s.rules().FeedbackRules()
	return send || logAdmin
}

func (src *commandBlockSource) WantsFeedback() bool {
	if !src.trackOutput {
		return false
	}
	send, output, _ := src.rules().FeedbackRules()
	return send || output
}
