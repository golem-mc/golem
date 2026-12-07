package world

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

var tagSand = registry.BlockTagOf("minecraft:sand")

func (p *Physics) turtleEggSparkles(x, y, z int32, out *[]Effect) {
	if stateInTag(p.w.BlockAt(x, y-1, z), tagSand) {
		*out = append(*out, Effect{LevelEvent: protocol.WorldEventTurtleEggPlacement, LevelEventData: 15, X: x, Y: y, Z: z})
	}
}

const (
	turtleEggMaxHatch = 2
)

type TurtleHatch struct {
	X, Y, Z int32
	Eggs    int
}

func (p *Physics) TakeTurtleHatches() []TurtleHatch {
	out := p.turtleHatches
	p.turtleHatches = nil
	return out
}

func (w *World) turtleEggHatchChanceNow(x, y, z int32) float64 {
	return float64(w.environmentAtBlock(envTurtleEggHatchChance, x, y, z))
}

func (p *Physics) turtleEggRandomTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if p.rng.Float64() >= p.w.turtleEggHatchChanceNow(x, y, z) {
		return
	}
	if !stateInTag(p.w.BlockAt(x, y-1, z), tagSand) {
		return
	}
	hatch, ok := registry.StateInt(state, registry.PropHatch)
	if !ok {
		return
	}
	eggs, ok := registry.StateInt(state, registry.PropEggs)
	if !ok {
		return
	}
	pitch := 0.9 + float32(p.rng.Float64())*0.2
	if hatch < turtleEggMaxHatch {
		p.randomEffects = append(p.randomEffects, Effect{
			SoundID: registry.SoundEntityTurtleEggCrack, GameEvent: gameEventBlockChange, X: x, Y: y, Z: z, Volume: 0.7, Pitch: pitch,
		})
		if next, ok := registry.WithInt(state, registry.PropHatch, hatch+1); ok {
			p.setClientShaped(x, y, z, next, changes)
			p.turtleEggSparkles(x, y, z, &p.randomEffects)
		}
		return
	}
	p.randomEffects = append(p.randomEffects, Effect{
		SoundID: registry.SoundEntityTurtleEggHatch, GameEvent: registry.GameEventBlockDestroy, X: x, Y: y, Z: z, Volume: 0.7, Pitch: pitch,
	})
	p.setShaped(x, y, z, airState, changes)
	for range eggs {
		p.randomEffects = append(p.randomEffects, Effect{LevelEvent: 2001, LevelEventData: int32(state), X: x, Y: y, Z: z})
	}
	p.turtleHatches = append(p.turtleHatches, TurtleHatch{X: x, Y: y, Z: z, Eggs: eggs})
}

func (w *World) TurtleEggsIn(x0, y0, z0, x1, y1, z1 int32) bool {
	lo := max((y0-worldMinY)>>4, 0)
	hi := min((y1-worldMinY)>>4, worldHeight/sectionSize-1)
	if lo > hi {
		return false
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	for chx := x0 >> 4; chx <= x1>>4; chx++ {
		for chz := z0 >> 4; chz <= z1>>4; chz++ {
			loaded, found := w.loadedAt(ChunkPos{X: chx, Z: chz})
			if !found {
				continue
			}
			for sec := lo; sec <= hi; sec++ {
				if loaded.chunk.sections[sec].eggs > 0 {
					return true
				}
			}
		}
	}
	return false
}
