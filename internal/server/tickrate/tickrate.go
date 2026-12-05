package tickrate

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

const MinRate = 1.0

const DefaultRate = 20.0

const DefaultNanos = int64(time.Second) / int64(DefaultRate)

type Manager struct {
	mu           sync.Mutex
	rate         float32
	nanosPerTick int64
	frozen       bool

	steps   int
	running bool

	stepAt time.Time

	scheduled    int64
	left         int64
	spent        int64
	claimedAt    int64
	frozenBefore bool
}

func New() *Manager {
	return &Manager{
		rate:         DefaultRate,
		nanosPerTick: DefaultNanos,
		running:      true,
	}
}

func (m *Manager) Tick() {
	m.mu.Lock()
	m.running = !m.frozen || m.steps > 0
	if m.steps > 0 {
		m.steps--
		m.stepAt = time.Time{}
	}
	m.mu.Unlock()
}

func (m *Manager) StepRequestedAt() (time.Time, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stepAt, m.steps > 0 && !m.stepAt.IsZero()
}

func (m *Manager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

func (m *Manager) Rate() float32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rate
}

func (m *Manager) NanosPerTick() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.nanosPerTick
}

func (m *Manager) SetRate(rate float32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if math.IsNaN(float64(rate)) || math.IsInf(float64(rate), 0) {
		return
	}
	m.rate = max(rate, MinRate)
	m.nanosPerTick = max(int64(float64(time.Second)/float64(m.rate)), 1)
}

func (m *Manager) Frozen() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.frozen
}

func (m *Manager) SetFrozen(frozen bool) {
	m.mu.Lock()
	m.frozen = frozen
	m.mu.Unlock()
}

func (m *Manager) Steps() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.steps
}

func (m *Manager) Step(ticks int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.frozen {
		return false
	}
	m.steps = ticks
	m.stepAt = time.Now()
	return true
}

func (m *Manager) StopStep() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.steps == 0 {
		return false
	}
	m.steps = 0
	m.stepAt = time.Time{}
	return true
}

func (m *Manager) Sprinting() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.scheduled > 0
}

func (m *Manager) Sprint(ticks int) (interrupted bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	interrupted = m.left > 0
	m.scheduled = int64(ticks)
	m.left = int64(ticks)
	m.spent = 0
	m.frozenBefore = m.frozen
	m.frozen = false
	return interrupted
}

func (m *Manager) ClaimSprintTick(now int64) (sprint bool, finished *SprintReport) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.running {
		return false, nil
	}
	if m.left > 0 {
		m.claimedAt = now
		m.left--
		return true, nil
	}
	if m.scheduled == 0 {
		return false, nil
	}
	finished = m.finish()
	return false, finished
}

func (m *Manager) EndSprintTick(now int64) {
	m.mu.Lock()
	m.spent += now - m.claimedAt
	m.mu.Unlock()
}

func (m *Manager) StopSprint() (report *SprintReport, stopped bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.left == 0 {
		return nil, false
	}
	return m.finish(), true
}

func (m *Manager) finish() *SprintReport {
	completed := m.scheduled - m.left
	msToComplete := math.Max(1, float64(m.spent)) / 1e6
	tps := int64(1000 * float64(completed) / msToComplete)
	msPerTick := msToComplete / float64(completed)
	if completed == 0 {

		msPerTick = float64(float32(m.nanosPerTick) / 1e6)
	}
	report := &SprintReport{TicksPerSecond: tps, MSPerTick: javaTwoDecimals(msPerTick)}
	m.scheduled = 0
	m.spent = 0
	m.left = 0
	m.frozen = m.frozenBefore
	return report
}

type SprintReport struct {
	TicksPerSecond int64
	MSPerTick      string
}

func javaTwoDecimals(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	whole, frac, _ := strings.Cut(s, ".")
	frac += "000"
	digits := []byte(whole + frac[:2])
	if frac[2] >= '5' {
		i := len(digits) - 1
		for ; i >= 0 && digits[i] == '9'; i-- {
			digits[i] = '0'
		}
		if i < 0 {
			digits = append([]byte{'1'}, digits...)
		} else {
			digits[i]++
		}
	}
	return sign + string(digits[:len(digits)-2]) + "." + string(digits[len(digits)-2:])
}
