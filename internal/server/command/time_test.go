package command

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

type querySource struct {
	Source
	dayTime int64
	keys    []string
	with    [][]protocol.Text
	errs    []string
}

func (s *querySource) ClockTime(string) (int64, int64, bool) { return 0, s.dayTime, true }

func (s *querySource) DefaultClock() (string, bool) { return overworldClock, true }

func (s *querySource) Feedback(key string, with ...protocol.Text) error {
	s.keys = append(s.keys, key)
	s.with = append(s.with, with)
	return nil
}

func (s *querySource) ErrorWith(key string, with ...protocol.Text) error {
	s.errs = append(s.errs, key)
	s.with = append(s.with, with)
	return nil
}

func (s *querySource) Debug(string, ...any) {}

func TestTimeQueryTimelineNamesResolvedID(t *testing.T) {
	src := &querySource{dayTime: 986}
	_, _ = runTime(src, "time query day", []string{"query", "day"})
	if len(src.keys) != 1 {
		t.Fatalf("feedback lines = %d, want 1", len(src.keys))
	}
	if src.keys[0] != "commands.time.query.timeline" {
		t.Errorf("key = %q, want commands.time.query.timeline", src.keys[0])
	}
	want := []protocol.Text{{Text: "minecraft:day"}, longFeedback(986)}
	if len(src.with[0]) != len(want) {
		t.Fatalf("feedback args = %v, want %v", src.with[0], want)
	}
	if src.with[0][0].Text != "minecraft:day" {
		t.Errorf("feedback name = %q, want minecraft:day", src.with[0][0].Text)
	}
	if *src.with[0][1].Long != 986 {
		t.Errorf("feedback value = %d, want 986 as a long", *src.with[0][1].Long)
	}

	sent := len(src.keys)
	_, _ = runTime(src, "time query :day", []string{"query", ":day"})
	if len(src.keys) != sent+1 {
		t.Fatalf("feedback lines = %d, want %d", len(src.keys), sent+1)
	}
	if got := src.with[len(src.with)-1][0].Text; got != "minecraft:day" {
		t.Errorf(":day answered with %q, want minecraft:day", got)
	}
}
