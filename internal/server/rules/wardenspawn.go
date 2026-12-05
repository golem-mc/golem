package rules

import "github.com/golem-mc/golem/nbt"

type WardenSpawnTracker struct {
	TicksSinceLastWarning int
	WarningLevel          int
	CooldownTicks         int
}

func (t WardenSpawnTracker) Tag() nbt.Compound {
	return nbt.Compound{
		"ticks_since_last_warning": nbt.Int(t.TicksSinceLastWarning),
		"warning_level":            nbt.Int(t.WarningLevel),
		"cooldown_ticks":           nbt.Int(t.CooldownTicks),
	}
}

func WardenSpawnTrackerFromTag(tag nbt.Compound) WardenSpawnTracker {
	var t WardenSpawnTracker
	for _, field := range []struct {
		name string
		into *int
	}{
		{"ticks_since_last_warning", &t.TicksSinceLastWarning},
		{"warning_level", &t.WarningLevel},
		{"cooldown_ticks", &t.CooldownTicks},
	} {
		value, present := tag[field.name]
		if !present {
			continue
		}
		n, ok := nbt.IntValue(value)
		if !ok || n < 0 {

			return WardenSpawnTracker{}
		}
		*field.into = int(n)
	}
	return t
}

const (
	MaxWardenWarningLevel   = 4
	wardenWarningDecayTicks = 12000
	wardenWarningCooldown   = 200
)

func (t *WardenSpawnTracker) Tick() {
	if t.TicksSinceLastWarning >= wardenWarningDecayTicks {
		t.WarningLevel = max(t.WarningLevel-1, 0)
		t.TicksSinceLastWarning = 0
	} else {
		t.TicksSinceLastWarning++
	}
	if t.CooldownTicks > 0 {
		t.CooldownTicks--
	}
}

func WardenWarn(trackers []*WardenSpawnTracker) (int, bool) {
	if len(trackers) == 0 {
		return 0, false
	}
	highest := trackers[0]
	for _, t := range trackers {
		if t.CooldownTicks > 0 {
			return 0, false
		}
		if t.WarningLevel > highest.WarningLevel {
			highest = t
		}
	}
	highest.TicksSinceLastWarning = 0
	highest.CooldownTicks = wardenWarningCooldown
	highest.WarningLevel = min(highest.WarningLevel+1, MaxWardenWarningLevel)
	for _, t := range trackers {
		*t = *highest
	}
	return highest.WarningLevel, true
}
