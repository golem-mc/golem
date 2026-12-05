package command

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
)

type responseTracker[E any] struct {
	total, nonZero int
	only           E
}

func (t *responseTracker[E]) track(e E, value int) {
	t.total += value
	if value != 0 {
		if t.nonZero++; t.nonZero == 1 {
			t.only = e
		}
	}
}

func (t *responseTracker[E]) trackBool(e E, changed bool) {
	value := 0
	if changed {
		value = 1
	}
	t.track(e, value)
}

func (t *responseTracker[E]) feedback(src Source, failedKey, prefix string, name func(E) protocol.Text, args func(who protocol.Text, total int) []protocol.Text) (int32, error) {
	if t.nonZero == 0 && failedKey != "" {
		return 0, refuse(src, failedKey)
	}
	if !wantsFeedback(src) {
		return int32(min(t.total, math.MaxInt32)), nil
	}
	form, who := t.target(name)
	return resultOf(int32(min(t.total, math.MaxInt32)), feedbackToAdmins(src, prefix+form, args(who, t.total)...))
}

func (t *responseTracker[E]) target(name func(E) protocol.Text) (form string, who protocol.Text) {
	if t.nonZero == 1 {
		return "single", name(t.only)
	}
	return "multiple", entityCount(t.nonZero)
}
