package world

import (
	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/registry"
)

type precipitation uint8

const (
	precipNone precipitation = iota
	precipRain
	precipSnow
)

const rainTemperatureFloor = 0.15

func (w *World) precipitationAt(x, y, z int32) precipitation {
	return w.precipitationFrom(w.Biome(x, y, z).Climate(), x, y, z)
}

func (w *World) precipitationFrom(climate registry.BiomeClimate, x, y, z int32) precipitation {
	if !climate.Precipitation {
		return precipNone
	}
	if !w.warmEnoughToRain(x, y, z, climate) {
		return precipSnow
	}
	return precipRain
}

func (w *World) warmEnoughToRain(x, y, z int32, climate registry.BiomeClimate) bool {
	return w.temperatureAt(x, y, z, climate) >= rainTemperatureFloor
}

func (w *World) temperatureAt(x, y, z int32, climate registry.BiomeClimate) float32 {
	return heightAdjustedTemperature(w.SeaLevel(), x, y, z, climate)
}

func heightAdjustedTemperature(seaLevel, x, y, z int32, climate registry.BiomeClimate) float32 {
	base := climate.Temperature
	if climate.Frozen {
		base = frozenTemperature(x, z, base)
	}
	snowLevel := seaLevel + 17
	if y <= snowLevel {
		return base
	}
	noise := float32(biomeTemperatureNoise.Get2D(float64(float32(x)/8), float64(float32(z)/8)) * 8)
	return base - (noise+float32(y)-float32(snowLevel))*0.05/40
}

var biomeTemperatureNoise = terrain.NewSimplexNoiseWithoutOffset(levelgen.NewLegacyRandom(1234))

var (
	frozenTemperatureNoise = func() *terrain.NoiseStack {
		r := levelgen.NewLegacyRandom(3456)
		var b terrain.NoiseStackBuilder
		b.Add(terrain.NewSimplexNoiseWithoutOffset(r), 1.0, 0.14285715)
		b.Add(terrain.NewSimplexNoiseWithoutOffset(r), 0.5, 0.2857143)
		b.Add(terrain.NewSimplexNoiseWithoutOffset(r), 0.25, 0.5714286)
		return b.Build()
	}()
	biomeInfoNoise = terrain.NewSimplexNoiseWithoutOffset(levelgen.NewLegacyRandom(2345))
)

func frozenTemperature(x, z int32, base float32) float32 {
	fx, fz := float64(x), float64(z)
	cold := float64(frozenTemperatureNoise.Get2D(fx*0.05, fz*0.05)*7) + float64(biomeInfoNoise.Get2D(fx*0.2, fz*0.2))
	if cold < 0.3 && float64(biomeInfoNoise.Get2D(fx*0.09, fz*0.09)) < 0.8 {
		return 0.2
	}
	return base
}

type legacyRandom struct{ state int64 }

func newLegacyRandom(seed int64) *legacyRandom {
	r := &legacyRandom{}
	r.state = (seed ^ 0x5DEECE66D) & (1<<48 - 1)
	return r
}

func (r *legacyRandom) next(bits uint) int32 {
	r.state = (r.state*0x5DEECE66D + 0xB) & (1<<48 - 1)
	return int32(uint64(r.state) >> (48 - bits))
}

func (r *legacyRandom) nextLong() int64 {
	return int64(r.next(32))<<32 + int64(r.next(32))
}

func (r *legacyRandom) nextInt(bound int32) int32 {
	if bound&(bound-1) == 0 {
		return int32((int64(bound) * int64(r.next(31))) >> 31)
	}
	for {
		bits := r.next(31)
		val := bits % bound
		if bits-val+(bound-1) >= 0 {
			return val
		}
	}
}
