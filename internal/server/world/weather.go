package world

import (
	"errors"
	"log/slog"

	"github.com/golem-mc/golem/nbt"
)

const weatherFile = "data/minecraft/weather.dat"

func loadWeather(dir string, level *LevelData) {
	data, err := readSavedData(dir, weatherFile)
	if err != nil {
		if !errors.Is(err, errNoSavedData) {
			slog.Warn("could not read weather.dat, using the level.dat fields", "error", err)
		}
		return
	}
	applyWeather(data, level)
}

func applyWeather(data nbt.Compound, level *LevelData) {
	if v, ok := nbt.Get[nbt.Int](data, "clear_weather_time"); ok {
		level.ClearWeatherTime = int32(v)
	}
	if v, ok := nbt.Get[nbt.Int](data, "rain_time"); ok {
		level.RainTime = int32(v)
	}
	if v, ok := nbt.Get[nbt.Int](data, "thunder_time"); ok {
		level.ThunderTime = int32(v)
	}
	if v, ok := nbt.Get[nbt.Byte](data, "raining"); ok {
		level.Raining = v != 0
	}
	if v, ok := nbt.Get[nbt.Byte](data, "thundering"); ok {
		level.Thundering = v != 0
	}
}

// server reads the same weather, building the compound under the tick's lock.
func (w *World) saveWeather() error {
	w.timeMu.Lock()
	data := w.weatherCompound()
	w.timeMu.Unlock()
	return writeSavedData(w.dir, weatherFile, data)
}

func (w *World) weatherCompound() nbt.Compound {
	return nbt.Compound{
		"clear_weather_time": nbt.Int(w.level.ClearWeatherTime),
		"rain_time":          nbt.Int(w.level.RainTime),
		"thunder_time":       nbt.Int(w.level.ThunderTime),
		"raining":            nbt.Byte(boolByte(w.level.Raining)),
		"thundering":         nbt.Byte(boolByte(w.level.Thundering)),
	}
}

type Dice struct{ Min, Max int32 }

func (d Dice) Roll(w *World) int32 { return d.Min + int32(w.rollN(int(d.Max-d.Min+1))) }

var (
	RainDelay       = Dice{12000, 180000}
	RainDuration    = Dice{12000, 24000}
	ThunderDelay    = Dice{12000, 180000}
	ThunderDuration = Dice{3600, 15600}
)

type skyLevels struct {
	oRain, rain       float32
	oThunder, thunder float32
}

func (s *skyLevels) rainLevel() float32 { return s.oRain + (s.rain - s.oRain) }

func (s *skyLevels) thunderLevel() float32 {
	return (s.oThunder + (s.thunder - s.oThunder)) * s.rainLevel()
}

func (s *skyLevels) raining() bool { return float64(s.rainLevel()) > 0.2 }

func (s *skyLevels) thundering() bool { return float64(s.thunderLevel()) > 0.9 }

func stepLevel(level float32, up bool) float32 {
	if up {
		level += 0.01
	} else {
		level -= 0.01
	}
	return min(max(level, 0), 1)
}

func (w *World) prepareWeather() {
	t := w.timeWorld()
	t.timeMu.Lock()
	defer t.timeMu.Unlock()
	prev := w.sky
	w.sky = skyLevels{}
	if w.CanHaveWeather() && t.level.Raining {
		w.sky.rain = 1
		if t.level.Thundering {
			w.sky.thunder = 1
		}
	}
	if w.sky != prev {
		t.envSeq.Add(1)
	}
	w.raining.Store(w.sky.raining())
}

type SkyChange struct {
	Rain, Thunder           float32
	RainMoved, ThunderMoved bool
	Began, Ended            bool
}

func (w *World) TickWeather() SkyChange {
	if !w.CanHaveWeather() {
		return SkyChange{}
	}
	t := w.timeWorld()
	t.timeMu.Lock()
	defer t.timeMu.Unlock()
	wasRaining := w.sky.raining()
	if t.ruleOf(RuleAdvanceWeather) {
		w.advanceWeatherTimers(t.level)
	}
	sky := &w.sky
	prev := *sky
	sky.oThunder, sky.thunder = sky.thunder, stepLevel(sky.thunder, t.level.Thundering)
	sky.oRain, sky.rain = sky.rain, stepLevel(sky.rain, t.level.Raining)
	if *sky != prev {
		t.envSeq.Add(1)
	}
	change := SkyChange{
		Rain:         sky.rain,
		Thunder:      sky.thunder,
		RainMoved:    sky.oRain != sky.rain,
		ThunderMoved: sky.oThunder != sky.thunder,
	}
	if raining := sky.raining(); raining != wasRaining {
		change.Began, change.Ended = raining, !raining
	}
	w.raining.Store(w.sky.raining() && w.CanHaveWeather())
	return change
}

func (w *World) advanceWeatherTimers(l *LevelData) {
	if l.ClearWeatherTime > 0 {
		l.ClearWeatherTime--
		l.ThunderTime = boolTime(!l.Thundering)
		l.RainTime = boolTime(!l.Raining)
		l.Thundering, l.Raining = false, false
		return
	}
	if l.ThunderTime > 0 {
		l.ThunderTime--
		if l.ThunderTime == 0 {
			l.Thundering = !l.Thundering
		}
	} else if l.Thundering {
		l.ThunderTime = ThunderDuration.Roll(w)
	} else {
		l.ThunderTime = ThunderDelay.Roll(w)
	}
	if l.RainTime > 0 {
		l.RainTime--
		if l.RainTime == 0 {
			l.Raining = !l.Raining
		}
	} else if l.Raining {
		l.RainTime = RainDuration.Roll(w)
	} else {
		l.RainTime = RainDelay.Roll(w)
	}
}

func boolTime(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

func (w *World) Sky() (raining bool, rain, thunder float32) {
	t := w.timeWorld()
	t.timeMu.Lock()
	defer t.timeMu.Unlock()
	return w.CanHaveWeather() && w.sky.raining(), w.sky.rainLevel(), w.sky.thunderLevel()
}

func (w *World) Raining() bool {
	t := w.timeWorld()
	t.timeMu.Lock()
	defer t.timeMu.Unlock()
	return t.level.Raining
}

func (w *World) Thundering() bool {
	t := w.timeWorld()
	t.timeMu.Lock()
	defer t.timeMu.Unlock()
	return t.level.Thundering
}

func (w *World) IsRaining() bool {
	return w.raining.Load()
}

func (w *World) IsThundering() bool {
	t := w.timeWorld()
	t.timeMu.Lock()
	defer t.timeMu.Unlock()
	return w.CanHaveWeather() && w.sky.thundering()
}

func (w *World) WeatherTimers() (rain, thunder int32) {
	t := w.timeWorld()
	t.timeMu.Lock()
	defer t.timeMu.Unlock()
	return t.level.RainTime, t.level.ThunderTime
}

func (w *World) SetWeather(raining, thundering bool, rainTime, thunderTime, clearTime int32) {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	w.level.Raining = raining
	w.level.Thundering = thundering
	w.level.RainTime = rainTime
	w.level.ThunderTime = thunderTime
	w.level.ClearWeatherTime = clearTime
}

func (w *World) SetThunder(thundering bool, thunderTime int32) {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	w.level.Thundering = thundering
	w.level.ThunderTime = thunderTime
	w.level.ClearWeatherTime = 0
}

func (w *World) SetRain(raining bool, rainTime int32) {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	w.level.Raining = raining
	w.level.RainTime = rainTime
	w.level.ClearWeatherTime = 0
}

func (w *World) ResetWeatherCycle() {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	w.level.Raining = false
	w.level.Thundering = false
	w.level.RainTime = 0
	w.level.ThunderTime = 0
}
