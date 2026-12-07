package world

import (
	"strconv"

	"github.com/golem-mc/golem/registry"
)

const (
	precipitationDie           = 48
	cauldronRainChance float32 = 0.05
	cauldronSnowChance float32 = 0.1
)

const cauldronFullLevel = 3

var (
	iceState                      = registry.MustState("minecraft:ice", nil)
	snowByLayers, snowLayerCounts = snowLayerStates()
	waterCauldronByLevel          = cauldronLevels("minecraft:water_cauldron")
	powderSnowCauldronByLevel     = cauldronLevels("minecraft:powder_snow_cauldron")
)

func snowLayerStates() ([9]uint16, map[uint16]int) {
	var states [9]uint16
	counts := make(map[uint16]int, 8)
	for layers := 1; layers <= 8; layers++ {
		id, ok := registry.WithInt(registry.BlockSnow.DefaultState(), registry.PropLayers, layers)
		if !ok {
			continue
		}
		states[layers] = id
		counts[id] = layers
	}
	return states, counts
}

func cauldronLevels(name string) [4]uint16 {
	var levels [4]uint16
	for level := 1; level <= cauldronFullLevel; level++ {
		id, ok := registry.FindState(name, map[string]string{"level": strconv.Itoa(level)})
		if !ok {
			continue
		}
		levels[level] = id
	}
	return levels
}

func (p *Physics) tickPrecipitation(x, z int32, maxHeight int32, changes *[]BlockChange) {
	if !p.w.ChunkLoadedAt(x, z) {
		return
	}
	top := p.w.motionBlockingHeight(x, z) + 1
	below := top - 1
	if !p.w.IsRaining() && p.w.BlockAt(x, below, z) != waterByLevel[0] {
		return
	}
	climate := p.w.Biome(x, top, z).Climate()
	if p.freezesAt(x, below, z, climate) {
		if ice, ok := p.veto(HookForm, x, below, z, iceState, [3]int32{}); ok {
			p.setShaped(x, below, z, ice, changes)
		}
	}
	if !p.w.IsRaining() {
		return
	}
	if maxHeight > 0 && p.snowsAt(x, top, z, climate) {
		state := p.w.BlockAt(x, top, z)
		if layers := snowLayerCounts[state]; layers == 0 || int32(layers) < min(maxHeight, 8) {
			if next, ok := p.veto(HookForm, x, top, z, snowByLayers[layers+1], [3]int32{}); ok {
				p.raiseSnow(x, top, z, state, next, changes)
			}
		}
	}
	if precip := p.w.precipitationFrom(climate, x, below, z); precip != precipNone {
		p.blockTakesPrecipitation(x, below, z, precip, changes)
	}
}

func (p *Physics) freezesAt(x, y, z int32, climate registry.BiomeClimate) bool {
	if p.w.warmEnoughToRain(x, y, z, climate) {
		return false
	}
	if !contains(y) || int(p.w.BlockLightAt(x, y, z)) >= 10 {
		return false
	}
	if p.w.BlockAt(x, y, z) != waterByLevel[0] {
		return false
	}
	for _, d := range horizontal4 {
		if fluidHolding(p.w.BlockAt(x+d[0], y, z+d[1])).kind != fluidWater {
			return true
		}
	}
	return false
}

func (p *Physics) snowsAt(x, y, z int32, climate registry.BiomeClimate) bool {
	if p.w.precipitationFrom(climate, x, y, z) != precipSnow {
		return false
	}
	if !contains(y) || int(p.w.BlockLightAt(x, y, z)) >= 10 {
		return false
	}
	if !p.airAt(x, y, z) && !p.blockIs(x, y, z, registry.BlockSnow) {
		return false
	}
	return p.w.Survives(x, y, z, snowByLayers[1])
}

func (p *Physics) raiseSnow(x, y, z int32, old, next uint16, changes *[]BlockChange) {
	n := len(*changes)
	p.setShaped(x, y, z, next, changes)
	if len(*changes) > n {
		(*changes)[n].PushUp = CollisionTop(next) - CollisionTop(old)
	}
}

func (p *Physics) blockTakesPrecipitation(x, y, z int32, precip precipitation, changes *[]BlockChange) {
	state := p.w.BlockAt(x, y, z)
	if int(state) >= registry.StateCount {
		return
	}
	b := registry.BlockOf(state)
	switch b {
	case registry.BlockCauldron, registry.BlockWaterCauldron, registry.BlockPowderSnowCauldron:
	default:
		return
	}
	if precip != precipRain && precip != precipSnow {
		return
	}
	chance := cauldronSnowChance
	if precip == precipRain {
		chance = cauldronRainChance
	}
	if p.rng.Float32() >= chance {
		return
	}
	written := len(*changes)
	level, _ := registry.StateInt(state, registry.PropLevel)
	switch b {
	case registry.BlockCauldron:
		if precip == precipRain {
			p.setCauldron(x, y, z, waterCauldronByLevel[1], changes)
		} else {
			p.setCauldron(x, y, z, powderSnowCauldronByLevel[1], changes)
		}
	case registry.BlockWaterCauldron:
		if precip == precipRain && level < cauldronFullLevel {
			p.setCauldron(x, y, z, waterCauldronByLevel[level+1], changes)
		}
	case registry.BlockPowderSnowCauldron:
		if precip == precipSnow && level < cauldronFullLevel {
			p.setCauldron(x, y, z, powderSnowCauldronByLevel[level+1], changes)
		}
	}
	if len(*changes) > written {
		p.randomEffects = append(p.randomEffects, Effect{GameEvent: gameEventBlockChange, X: x, Y: y, Z: z})
	}
}

var cauldronEmptyState = registry.MustState("minecraft:cauldron", nil)

func (p *Physics) CauldronDoused(x, y, z int32) []BlockChange {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.w.BlockAt(x, y, z)
	b := registry.BlockOf(state)
	if b != registry.BlockWaterCauldron && b != registry.BlockPowderSnowCauldron {
		return nil
	}
	level, ok := registry.StateInt(state, registry.PropLevel)
	if !ok || level <= 0 {
		return nil
	}
	next := cauldronEmptyState
	if level > 1 {
		next = waterCauldronByLevel[level-1]
	}
	var changes []BlockChange
	p.setCauldron(x, y, z, next, &changes)
	return changes
}

const snowMeltLight = 11

func (p *Physics) snowLayerRandomTick(x, y, z int32, changes *[]BlockChange) {
	if int(p.w.BlockLightAt(x, y, z)) > snowMeltLight {
		air, ok := p.veto(HookFade, x, y, z, airState, [3]int32{})
		if !ok {
			return
		}
		p.setShaped(x, y, z, air, changes)
		p.randomEffects = append(p.randomEffects, Effect{GameEvent: gameEventBlockDestroy, X: x, Y: y, Z: z})
	}
}
