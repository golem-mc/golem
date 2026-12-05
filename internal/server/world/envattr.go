package world

import (
	"math"

	"github.com/golem-mc/golem/registry"
)

type envIndex uint8

const (
	envMonstersBurn envIndex = iota
	envTurtleEggHatchChance
	envCreakingActive
	envBeesStayInHive
	envCatGiftChance
	envEyeblossomOpen
	envCloudHeight
	envSunAngle
	envFastLava
	envWaterEvaporates
	envRespawnAnchorWorks
	envPiglinsZombify
	envSnowGolemMelts
	envCanStartRaid
	envCount
)

var tickEnvironmentNames = [envCount]string{
	envMonstersBurn:         "minecraft:gameplay/monsters_burn",
	envTurtleEggHatchChance: "minecraft:gameplay/turtle_egg_hatch_chance",
	envCreakingActive:       "minecraft:gameplay/creaking_active",
	envBeesStayInHive:       "minecraft:gameplay/bees_stay_in_hive",
	envCatGiftChance:        "minecraft:gameplay/cat_waking_up_gift_chance",
	envEyeblossomOpen:       "minecraft:gameplay/eyeblossom_open",
	envCloudHeight:          "minecraft:visual/cloud_height",
	envSunAngle:             "minecraft:visual/sun_angle",
	envFastLava:             "minecraft:gameplay/fast_lava",
	envWaterEvaporates:      "minecraft:gameplay/water_evaporates",
	envRespawnAnchorWorks:   "minecraft:gameplay/respawn_anchor_works",
	envPiglinsZombify:       "minecraft:gameplay/piglins_zombify",
	envSnowGolemMelts:       "minecraft:gameplay/snow_golem_melts",
	envCanStartRaid:         "minecraft:gameplay/can_start_raid",
}

func (w *World) LoadEnvironment() error {
	d, err := registry.DecodeEnvDimension(w.dim.typ)
	if err != nil {
		return err
	}
	types, _ := registry.Get("minecraft:dimension_type")
	if data, ok := types.Data[w.dim.typ]; ok {
		shape, err := ShapeOfType(w.dim.typ, data)
		if err != nil {
			return err
		}
		hadWeather := w.CanHaveWeather()
		w.dim = shape
		if hadWeather != w.CanHaveWeather() {
			w.prepareWeather()
		}
	}
	w.setEnvironment(d)
	return nil
}

func (w *World) setEnvironment(d registry.EnvDimension) {
	t := w.timeWorld()
	t.timeMu.Lock()
	defer t.timeMu.Unlock()
	w.environment = make(map[string]envLayers)
	for _, name := range registry.EnvAttributeNames() {
		l, ok := envLayersFor(d, name)
		if ok {
			w.environment[name] = l
		}
	}
	w.envTimelines = d.Timelines
	w.skyLight = w.environment["minecraft:gameplay/sky_light_level"]
	for i, name := range tickEnvironmentNames {
		w.tickEnvironment[i] = w.environment[name]
	}
	t.envSeq.Add(1)
}

type envSnapshot struct {
	seq            uint64
	skyDarken      int
	monstersBurn   bool
	piglinsZombify bool
}

func (w *World) envCached() *envSnapshot {
	seq := w.timeWorld().envSeq.Load()
	if snap := w.envCache.Load(); snap != nil && snap.seq == seq {
		return snap
	}
	snap := &envSnapshot{
		seq:            seq,
		skyDarken:      w.skyDarkenNow(),
		monstersBurn:   w.environmentGlobal(envMonstersBurn) != 0,
		piglinsZombify: w.environmentGlobal(envPiglinsZombify) != 0,
	}
	w.envCache.Store(snap)
	return snap
}

func (w *World) envLayers(attribute string) (envLayers, bool) {
	if w.environment != nil {
		l, ok := w.environment[attribute]
		return l, ok
	}
	return envLayersFor(registry.EnvDimensionDefaults(w.dim.typ), attribute)
}

func (w *World) environmentGlobal(attribute envIndex) float32 {
	return w.envValue(w.tickEnvLayers(attribute), "")
}

func (w *World) CatGiftChance(x, y, z float64) float32 {
	return w.environmentFloat(w.tickEnvLayers(envCatGiftChance), x, y, z)
}

func (w *World) environmentAtBlock(attribute envIndex, x, y, z int32) float32 {
	l := w.tickEnvLayers(attribute)
	biome := ""
	if l.hasBiome {
		biome = w.NoiseBiome(x, y, z).Name()
	}
	return w.envValue(l, biome)
}

func (w *World) tickEnvLayers(attribute envIndex) *envLayers {
	if w.environment == nil {
		l, _ := w.envLayers(tickEnvironmentNames[attribute])
		return &l
	}
	return &w.tickEnvironment[attribute]
}

const (
	weatherRainAlpha    = 0.3125
	weatherThunderAlpha = 0.52734375
)

type weatherFloat struct{ rain, thunder registry.EnvFloatEntry }

var weatherFloats = map[string]weatherFloat{
	"minecraft:gameplay/bees_stay_in_hive": {
		rain:    registry.EnvFloatEntry{Op: registry.EnvOr, Value: 1, Alpha: 1},
		thunder: registry.EnvFloatEntry{Op: registry.EnvOr, Value: 1, Alpha: 1},
	},
	"minecraft:gameplay/sky_light_level": {
		rain:    registry.EnvFloatEntry{Op: registry.EnvAlphaBlend, Value: 4, Alpha: weatherRainAlpha},
		thunder: registry.EnvFloatEntry{Op: registry.EnvAlphaBlend, Value: 4, Alpha: weatherThunderAlpha},
	},
	"minecraft:visual/sky_light_factor": {
		rain:    registry.EnvFloatEntry{Op: registry.EnvAlphaBlend, Value: 0.24, Alpha: weatherRainAlpha},
		thunder: registry.EnvFloatEntry{Op: registry.EnvAlphaBlend, Value: 0.24, Alpha: weatherThunderAlpha},
	},
	"minecraft:visual/star_brightness": {
		rain:    registry.EnvFloatEntry{Op: registry.EnvOverride, Value: 0, Alpha: 1},
		thunder: registry.EnvFloatEntry{Op: registry.EnvOverride, Value: 0, Alpha: 1},
	},
}

func (w *World) EnvironmentFloat(attribute string, x, y, z float64) float32 {
	l, ok := w.envLayers(attribute)
	if !ok {
		return 0
	}
	return w.environmentFloat(&l, x, y, z)
}

func (w *World) environmentFloat(l *envLayers, x, y, z float64) float32 {
	if l.hasBiome {
		return w.envValueAt(l, x, y, z)
	}
	return w.envValue(l, "")
}

type weatherColor struct{ rain, thunder registry.EnvColorEntry }

var weatherColors = map[string]weatherColor{
	"minecraft:visual/sky_color": {
		rain:    registry.EnvColorEntry{Op: registry.EnvColorBlendToGray, Arg: registry.EnvColor{0.6, 0.75}},
		thunder: registry.EnvColorEntry{Op: registry.EnvColorBlendToGray, Arg: registry.EnvColor{0.24, 0.94}},
	},
	"minecraft:visual/fog_color": {
		rain:    registry.EnvColorEntry{Op: registry.EnvColorMultiply, Arg: registry.EnvColorFromARGB(0xff7f7f99)},
		thunder: registry.EnvColorEntry{Op: registry.EnvColorMultiply, Arg: registry.EnvColorFromARGB(0xff3f3f4c)},
	},
	"minecraft:visual/cloud_color": {
		rain:    registry.EnvColorEntry{Op: registry.EnvColorBlendToGray, Arg: registry.EnvColor{0.24, 0.5}},
		thunder: registry.EnvColorEntry{Op: registry.EnvColorBlendToGray, Arg: registry.EnvColor{0.095, 0.94}},
	},
	"minecraft:visual/sky_light_color": {
		rain:    registry.EnvColorEntry{Op: registry.EnvColorAlphaBlend, Arg: registry.EnvColorFromARGB(0x4f7a7aff)},
		thunder: registry.EnvColorEntry{Op: registry.EnvColorAlphaBlend, Arg: registry.EnvColorFromARGB(0x867a7aff)},
	},
	"minecraft:visual/sunrise_sunset_color": {
		rain:    registry.EnvColorEntry{Op: registry.EnvColorMultiply, Arg: registry.EnvColorFromARGB(0xff7f7f99)},
		thunder: registry.EnvColorEntry{Op: registry.EnvColorMultiply, Arg: registry.EnvColorFromARGB(0xff3f3f4c)},
	},
}

func (w *World) EnvironmentColor(attribute string, x, y, z float64) registry.EnvColor {
	a, ok := registry.EnvAttributeByName(attribute)
	if !ok || !a.RGB && !a.ARGB {
		return registry.EnvColor{}
	}
	v := a.DefaultColor
	if e, ok := registry.EnvDimensionColor(w.dim.typ, attribute); ok {
		v = e.Apply(v, a.RGB)
	}
	if a.Positional {
		biome := w.NoiseBiome(int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))).Name()
		if e, ok := registry.EnvBiomeColor(biome, attribute); ok {
			v = e.Apply(v, a.RGB)
		}
	}
	t := w.timeWorld()
	t.timeMu.Lock()
	defer t.timeMu.Unlock()
	timelines := w.envTimelines
	if w.environment == nil {
		timelines = registry.EnvTimelines(w.dim.typ)
	}
	v = w.applyColorTracks(timelines, attribute, v, a.RGB)
	if weather, ok := weatherColors[attribute]; ok && w.CanHaveWeather() {
		thunder := w.sky.thunderLevel()
		rain := w.sky.rainLevel() - thunder
		if rain > 0 {
			v = registry.EnvColorLerp(rain, v, weather.rain.Apply(v, a.RGB))
		}
		if thunder > 0 {
			v = registry.EnvColorLerp(thunder, v, weather.thunder.Apply(v, a.RGB))
		}
	}
	if test := w.testTimelines.Load(); test != nil {
		v = w.applyColorTracks(*test, attribute, v, a.RGB)
	}
	return v
}

func (w *World) applyColorTracks(timelines []registry.EnvTimeline, attribute string, v registry.EnvColor, rgb bool) registry.EnvColor {
	t := w.timeWorld()
	for _, tl := range timelines {
		if track, ok := tl.Colors[attribute]; ok {
			if c := t.clock(tl.Clock); c != nil {
				v = track.Sample(c.total, tl.Period).Apply(v, rgb)
			}
		}
	}
	return v
}

func (w *World) envValueAt(l *envLayers, x, y, z float64) float32 {
	biome := w.NoiseBiome(int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))).Name()
	return w.envValue(l, biome)
}

type envLayers struct {
	name       string
	attr       registry.EnvAttribute
	dim        registry.EnvFloatEntry
	hasDim     bool
	hasBiome   bool
	tracks     []envTrack
	weather    weatherFloat
	hasWeather bool
}

type envTrack struct {
	clock  string
	period int32
	track  registry.EnvFloatTrack
}

func (w *World) SetTestTimelines(timelines []registry.EnvTimeline) func() {
	t := w.timeWorld()
	t.timeMu.Lock()
	previous := w.testTimelines.Swap(&timelines)
	t.envSeq.Add(1)
	t.timeMu.Unlock()
	return func() {
		t := w.timeWorld()
		t.timeMu.Lock()
		w.testTimelines.Store(previous)
		t.envSeq.Add(1)
		t.timeMu.Unlock()
	}
}

func envLayersFor(d registry.EnvDimension, attribute string) (l envLayers, ok bool) {
	l.attr, ok = registry.EnvAttributeByName(attribute)
	if !ok || !l.attr.Float && !l.attr.Discrete {
		return l, false
	}
	l.name = attribute
	l.hasBiome = l.attr.Positional && registry.EnvBiomeHasFloat(attribute)
	l.dim, l.hasDim = d.Attributes[attribute]
	for _, tl := range d.Timelines {
		if track, ok := tl.Tracks[attribute]; ok {
			l.tracks = append(l.tracks, envTrack{tl.Clock, tl.Period, track})
		}
	}
	l.weather, l.hasWeather = weatherFloats[attribute]
	return l, true
}

func (w *World) envValue(l *envLayers, biome string) float32 {
	v := l.attr.Default
	if l.hasDim {
		v = l.dim.Apply(v)
	}
	if biome != "" {
		if e, ok := registry.EnvBiomeFloat(biome, l.name); ok {
			v = e.Apply(v)
		}
	}
	timelines := w.testTimelines.Load()
	if len(l.tracks) == 0 && !l.hasWeather && timelines == nil {
		return l.attr.Sanitize(v)
	}
	t := w.timeWorld()
	t.timeMu.Lock()
	defer t.timeMu.Unlock()
	for _, tr := range l.tracks {
		if c := t.clock(tr.clock); c != nil {
			v = tr.track.Sample(c.total, tr.period).Apply(v)
		}
	}
	if l.hasWeather && w.CanHaveWeather() {
		thunder := w.sky.thunderLevel()
		rain := w.sky.rainLevel() - thunder
		if rain > 0 {
			v = l.blend(rain, v, l.weather.rain.Apply(v))
		}
		if thunder > 0 {
			v = l.blend(thunder, v, l.weather.thunder.Apply(v))
		}
	}
	if timelines != nil {
		for _, tl := range *timelines {
			if track, ok := tl.Tracks[l.name]; ok {
				if c := t.clock(tl.Clock); c != nil {
					v = track.Sample(c.total, tl.Period).Apply(v)
				}
			}
		}
	}
	return l.attr.Sanitize(v)
}

func (w *World) InClouds(x, y, z, height float64) bool {
	l := w.tickEnvLayers(envCloudHeight)
	if !l.hasDim {
		return false
	}
	bottom := float64(w.environmentFloat(l, x, y, z))
	return y+height >= bottom && y <= bottom+4
}

func (l *envLayers) blend(alpha, from, to float32) float32 {
	if l.attr.Discrete {
		return to
	}
	return registry.EnvLerp(alpha, from, to)
}
