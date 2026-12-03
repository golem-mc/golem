package server

import (
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/server/tickrate"
)

func TestHoldStepTick(t *testing.T) {
	s := &Server{tickRate: tickrate.New()}
	s.tickRate.SetFrozen(true)
	if !s.tickRate.Step(1) {
		t.Fatal("Step refused")
	}
	next := time.Now()
	done := make(chan struct{})
	start := time.Now()
	got, ok := s.holdStepTick(wallClock{}, next, done)
	if !ok || time.Since(start) < tickInterval/2 || !got.After(next) {
		t.Fatalf("hold = %v, %v after %v", got.Sub(next), ok, time.Since(start))
	}

	if !s.tickRate.Step(1) {
		t.Fatal("Step refused")
	}
	close(done)
	if _, ok := s.holdStepTick(wallClock{}, next, done); ok {
		t.Fatal("closed done did not cancel the wait")
	}
}
