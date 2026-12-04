package server

import (
	"log/slog"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/tickrate"
	"github.com/google/uuid"
)

const tickSprintReportKey = "commands.tick.sprint.report"

// Keep autosaves on their tick count. Vanilla recalculates after rate changes and sprint finishes.
type tickRateView struct {
	s *Server
}

func (t tickRateView) Rate() float32             { return t.s.tickRate.Rate() }
func (t tickRateView) NanosecondsPerTick() int64 { return t.s.tickRate.NanosPerTick() }
func (t tickRateView) SetRate(rate float32) {
	t.s.tickRate.SetRate(rate)
	t.s.broadcastTickingState()
}
func (t tickRateView) Frozen() bool { return t.s.tickRate.Frozen() }

func (t tickRateView) SetFrozen(frozen bool) {
	if frozen {
		if report, stopped := t.s.tickRate.StopSprint(); stopped {
			t.s.sprintReported(report)
		}
		if t.s.tickRate.StopStep() {
			t.s.broadcastTickingStep()
		}
	}
	t.s.tickRate.SetFrozen(frozen)
	t.s.broadcastTickingState()
}

func (t tickRateView) Step(ticks int) bool {
	ok := t.s.tickRate.Step(ticks)
	if ok {
		t.s.broadcastTickingStep()
	}
	return ok
}

func (t tickRateView) StopStep() bool {
	ok := t.s.tickRate.StopStep()
	if ok {
		t.s.broadcastTickingStep()
	}
	return ok
}

func (t tickRateView) Sprinting() bool { return t.s.tickRate.Sprinting() }

func (t tickRateView) Sprint(ticks int) bool {
	interrupted := t.s.tickRate.Sprint(ticks)
	t.s.broadcastTickingState()
	return interrupted
}

func (t tickRateView) StopSprint() bool {
	report, stopped := t.s.tickRate.StopSprint()
	if stopped {
		t.s.sprintReported(report)
	}
	return stopped
}

func (s *Server) sprintReported(report *tickrate.SprintReport) {
	tps := report.TicksPerSecond
	line := protocol.Text{
		Translate: tickSprintReportKey,
		With:      []protocol.Text{{Number: &tps}, {Text: report.MSPerTick}},
	}
	log := s.tickLog
	if log == nil {
		log = slog.Default()
	}
	log.Info(line.Plain(), protocol.LogComponentKey, line)
	s.informAdmins(uuid.Nil, false, protocol.Text{Text: consoleSourceName}, line)
	s.broadcastTickingState()
}
