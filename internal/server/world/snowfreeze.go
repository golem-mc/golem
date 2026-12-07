package world

import "github.com/golem-mc/golem/registry"

func (r *decorRegion) placeSnowAndFreeze(climateAt func(r *decorRegion, x, y, z int32) registry.BiomeClimate, origin [3]int32) {
	sea := r.seaLevel()
	for dx := range int32(sectionSize) {
		for dz := range int32(sectionSize) {
			x, z := origin[0]+dx, origin[2]+dz
			y := r.heightAt(func(s uint16) bool { return motionBlockingByState[s] }, x, z)
			below := y - 1
			climate := climateAt(r, x, y, z)
			if r.shouldFreeze(sea, climate, x, below, z) {
				r.set(x, below, z, iceState)
			}
			if !r.shouldSnow(sea, climate, x, y, z) {
				continue
			}
			r.set(x, y, z, snowByLayers[1])
			if s, ok := registry.WithBool(r.get(x, below, z), registry.PropSnowy, true); ok {
				r.set(x, below, z, s)
			}
		}
	}
}

func (r *decorRegion) shouldFreeze(sea int32, climate registry.BiomeClimate, x, y, z int32) bool {
	return heightAdjustedTemperature(sea, x, y, z, climate) < rainTemperatureFloor &&
		r.inBuildHeight(y) && r.get(x, y, z) == waterByLevel[0] && r.blockLight(x, y, z) < 10
}

func (r *decorRegion) seaLevel() int32 {
	if s, ok := r.src.(interface{ SeaLevel() int32 }); ok {
		return s.SeaLevel()
	}
	return SeaLevel
}

func (r *decorRegion) blockLight(x, y, z int32) uint8 {
	if t, ok := r.src.(*liveTerrain); ok {
		return t.w.BlockLightAt(x, y, z)
	}
	return 0
}

func (r *decorRegion) inBuildHeight(y int32) bool { return y >= r.minY && y < r.minY+r.height }

func (r *decorRegion) shouldSnow(sea int32, climate registry.BiomeClimate, x, y, z int32) bool {
	if !climate.Precipitation || heightAdjustedTemperature(sea, x, y, z, climate) >= rainTemperatureFloor || !r.inBuildHeight(y) || r.blockLight(x, y, z) >= 10 {
		return false
	}
	if s := r.get(x, y, z); !r.src.isAir(s) && registry.BlockOf(s) != registry.BlockSnow {
		return false
	}
	return snowCanSurviveOn(r.get(x, y-1, z))
}

func snowCanSurviveOn(below uint16) bool {
	b := registry.BlockOf(below)
	switch {
	case b.InTag(registry.TagIDCannotSupportSnowLayer):
		return false
	case b.InTag(registry.TagIDSupportOverrideSnowLayer):
		return true
	}
	return registry.CollisionTopFull(below) || below == snowByLayers[8]
}
