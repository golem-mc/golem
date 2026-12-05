package world

import (
	"errors"
	"log/slog"
	"slices"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const (
	OverworldClock = "minecraft:overworld"
	TheEndClock    = "minecraft:the_end"
)

type clockState struct {
	total      int64
	rate       float32
	paused     bool
	fractional float32
}

type clock struct {
	name  string
	state clockState
}

const worldClocksFile = "data/minecraft/world_clocks.dat"

func defaultClocks() []clock {
	r, _ := registry.Get("minecraft:world_clock")
	clocks := make([]clock, 0, len(r.Entries))
	for _, name := range r.Entries {
		clocks = append(clocks, clock{name: name, state: clockState{rate: 1}})
	}
	return clocks
}

func loadClocks(dir string, level *LevelData) []clock {
	clocks := defaultClocks()
	overworldFromFile := false
	data, err := readSavedData(dir, worldClocksFile)
	if err == nil {
		for i := range clocks {
			entry, ok := nbt.Get[nbt.Compound](data, clocks[i].name)
			if !ok {
				continue
			}
			readClockEntry(entry, &clocks[i].state)
			if clocks[i].name == OverworldClock {
				overworldFromFile = true
			}
		}
	} else if !errors.Is(err, errNoSavedData) {
		slog.Warn("could not read world_clocks.dat, using the defaults", "error", err)
	}
	if !overworldFromFile {
		if c := clockByName(clocks, OverworldClock); c != nil {
			c.state = clockState{total: level.DayTime, rate: level.Rate, paused: level.Paused}
		}
	}
	return clocks
}

func (w *World) ReloadClocks() {
	if !w.levelDat {
		return
	}
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	w.clocks = loadClocks(w.dir, w.level)
	w.envSeq.Add(1)
}

func readClockEntry(entry nbt.Compound, state *clockState) {
	if total, ok := nbt.Get[nbt.Long](entry, "total_ticks"); ok {
		state.total = int64(total)
	}
	if rate, ok := nbt.Get[nbt.Float](entry, "rate"); ok {
		state.rate = float32(rate)
	}
	if paused, ok := nbt.Get[nbt.Byte](entry, "paused"); ok {
		state.paused = paused != 0
	}
}

// same clock, building the compound under the setters' lock.
func (w *World) saveClocks() error {
	w.timeMu.Lock()
	data := w.clocksCompound()
	w.timeMu.Unlock()
	return writeSavedData(w.dir, worldClocksFile, data)
}

func (w *World) clocksCompound() nbt.Compound {
	data := make(nbt.Compound, len(w.clocks))
	for _, c := range w.clocks {
		data[c.name] = nbt.Compound{
			"total_ticks": nbt.Long(c.state.total),
			"rate":        nbt.Float(c.state.rate),
			"paused":      nbt.Byte(boolByte(c.state.paused)),
		}
	}
	return data
}

func clockByName(clocks []clock, name string) *clock {
	for i := range clocks {
		if clocks[i].name == name {
			return &clocks[i]
		}
	}
	return nil
}

func (w *World) clock(name string) *clockState {
	if c := clockByName(w.clocks, name); c != nil {
		return &c.state
	}
	return nil
}

func (w *World) Clocks() []string {
	r, _ := registry.Get("minecraft:world_clock")
	return slices.Clone(r.Entries)
}

func (w *World) TickTime() {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	w.setWorldAge(w.level.WorldAge + 1)
	if !w.ruleOf(RuleAdvanceTime) {
		return
	}
	moved := false
	for i := range w.clocks {
		c := &w.clocks[i].state
		if c.paused || c.rate <= 0 {
			continue
		}
		c.fractional += c.rate
		advance := int64(c.fractional)
		c.fractional -= float32(advance)
		if advance != 0 {
			c.total += advance
			moved = true
		}
	}
	if moved {
		w.envSeq.Add(1)
	}
}

func (w *World) ClockTime(clock string) (worldAge, total int64, ok bool) {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	if c := w.clock(clock); c != nil {
		return w.level.WorldAge, c.total, true
	}
	return 0, 0, false
}

func (w *World) SetClockTime(clock string, ticks int64) bool {
	if ticks < 0 {
		ticks = 0
	}
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	c := w.clock(clock)
	if c == nil || c.total == ticks {
		return false
	}
	c.total = ticks
	c.fractional = 0
	w.envSeq.Add(1)
	return true
}

func (w *World) AddClockTime(clock string, ticks int64) {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	if c := w.clock(clock); c != nil {
		if next := max(c.total+ticks, 0); next != c.total {
			c.total = next
			w.envSeq.Add(1)
		}
	}
}

func (w *World) MoveClockToMarker(clock string, ticks, period int64) bool {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	c := w.clock(clock)
	if c == nil || c.total%period == ticks {
		return false
	}
	c.total += durationToNext(period, c.total%period, ticks)
	c.fractional = 0
	w.envSeq.Add(1)
	return true
}

func durationToNext(period, from, to int64) int64 {
	d := to - from
	if d <= 0 {
		d += period
	}
	return d
}

func (w *World) SetClockPaused(clock string, paused bool) bool {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	c := w.clock(clock)
	if c == nil || c.paused == paused {
		return false
	}
	c.paused = paused
	w.envSeq.Add(1)
	return true
}

func (w *World) SetClockRate(clock string, rate float32) bool {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	c := w.clock(clock)
	if c == nil || c.rate == rate {
		return false
	}
	c.rate = rate
	c.fractional = 0
	w.envSeq.Add(1)
	return true
}

type ClockView struct {
	Name     string
	Total    int64
	Fraction float32
	Rate     float32
}

// ClockViews reads the age and the named clocks under one lock, in the given
func (w *World) ClockViews(clocks ...string) (worldAge int64, views []ClockView) {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	advance := w.ruleOf(RuleAdvanceTime)
	for _, name := range clocks {
		c := w.clock(name)
		if c == nil {
			continue
		}
		rate := c.rate
		if c.paused || !advance {
			rate = 0
		}
		views = append(views, ClockView{
			Name:     name,
			Total:    c.total,
			Fraction: c.fractional,
			Rate:     rate,
		})
	}
	return w.level.WorldAge, views
}

func (w *World) Rate() float32 {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	return w.clock(OverworldClock).rate
}

func (w *World) Paused() bool {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	return w.clock(OverworldClock).paused
}

func (w *World) VillageSiegeTime() bool {
	_, total, ok := w.ClockTime(OverworldClock)
	return ok && total%24000 == 18000
}
