package rules

import "math"

func MaxFlyingTicks(gravity float64) int {
	if gravity < float64(float32(1e-5)) {
		return math.MaxInt
	}
	return int(math.Ceil(80 * math.Max(0.08/gravity, 1)))
}

type FloatingStep struct {
	DY             float64
	Spectator      bool
	AllowFlight    bool
	MayFly         bool
	Levitation     bool
	FallFlying     bool
	SpinAttack     bool
	NoBlocksAround bool
}

type FlightCheck struct {
	floating bool
	ticks    int
}

func (s FloatingStep) Candidate() bool {
	return s.DY >= -0.03125 && !s.Spectator && !s.AllowFlight &&
		!s.MayFly && !s.Levitation && !s.FallFlying && !s.SpinAttack
}

func (f *FlightCheck) Moved(s FloatingStep) {
	f.floating = s.Candidate() && s.NoBlocksAround
}

func (f *FlightCheck) Tick(exempt bool, maxTicks int) (kick bool) {
	if f.floating && !exempt {
		f.ticks++
		return f.ticks > maxTicks
	}
	f.floating = false
	f.ticks = 0
	return false
}

func (f *FlightCheck) Reset() { f.ticks = 0 }
