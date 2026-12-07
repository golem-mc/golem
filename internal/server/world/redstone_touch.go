package world

import (
	"github.com/google/uuid"

	"github.com/golem-mc/golem/registry"
)

var isTouchBlock = registry.BlocksOf(func(b registry.Block) bool {
	return isPressurePlate[b] || isButton[b] || isTripwire[b] || b == registry.BlockDetectorRail || b == registry.BlockBigDripleaf
})

func (w *World) LoadedTouchBlocks() int {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.touchBlocks
}

func (w *World) TouchBlocksIn(x0, y0, z0, x1, y1, z1 int32) bool {
	return w.sectionCountIn(x0, y0, z0, x1, y1, z1, func(s *section) int32 { return s.touches.Load() })
}

func (w *World) sectionCountIn(x0, y0, z0, x1, y1, z1 int32, count func(*section) int32) bool {
	lo := max((y0-worldMinY)>>4, 0)
	hi := min((y1-worldMinY)>>4, worldHeight/sectionSize-1)
	if lo > hi {
		return false
	}
	for chx := x0 >> 4; chx <= x1>>4; chx++ {
		for chz := z0 >> 4; chz <= z1>>4; chz++ {
			pos := ChunkPos{X: chx, Z: chz}
			loaded := w.nearAt(pos)
			if loaded == nil {
				w.mu.RLock()
				loaded = w.chunks[pos]
				if loaded != nil {
					w.near[nearIndex(pos)].Store(loaded)
				}
				w.mu.RUnlock()
			}
			if loaded == nil {
				continue
			}
			for sec := lo; sec <= hi; sec++ {
				if count(&loaded.chunk.sections[sec]) > 0 {
					return true
				}
			}
		}
	}
	return false
}

type Toucher interface {
	Touching(x, y, z int32) (living, all int)
	ArrowsIn(box Box) int
	Pressing(box Box) int
	Presser(x, y, z int32) EventSource
}

type EventSource struct {
	Player, Mob uuid.UUID
	Sneaking    bool
}

func (p *Physics) SetToucher(t Toucher) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.toucher = t
}

func (p *Physics) touchTouching(x, y, z int32) (living, all int) {
	if p.toucher == nil {
		return 0, 0
	}
	return p.toucher.Touching(x, y, z)
}

func (p *Physics) EntityInside(x, y, z int32, changes *[]BlockChange, effects *[]Effect) {
	p.entityInside(x, y, z, p.w.BlockAt(x, y, z), changes, effects)
}

func (p *Physics) entityInside(x, y, z int32, state uint16, changes *[]BlockChange, effects *[]Effect) {
	b := registry.BlockOf(state)
	if !isPressurePlate[b] && !isButton[b] && !isTripwire[b] && b != registry.BlockDetectorRail {
		return
	}
	switch {
	case b == registry.BlockDetectorRail:
		if registry.StateValue(state, registry.PropPowered) != "false" {
			return
		}
		p.detectorRailCheckPressed(x, y, z, changes)
	case isPressurePlate[b]:
		if !plateIsWeighted(b) && registry.StateValue(state, registry.PropPowered) != "false" {
			return
		}
		if plateIsWeighted(b) {
			if registry.StatePower(state) != 0 {
				return
			}
		}
		p.plateCheckPressed(x, y, z, b, 0, changes, effects)
	case isButton[b]:
		if registry.StateValue(state, registry.PropPowered) == "false" && buttonOpensByArrow(b) {
			if p.buttonArrows(x, y, z, state) > 0 {
				p.pressButton(x, y, z, b, state, false, changes, effects)
			}
		}
	case isTripwire[b]:
		if registry.StatePowered(state) || p.hasBlockTick(blockKey{x, y, z}, b) {
			return
		}
		p.tripwireCheckPressed(x, y, z, state, changes, effects)
	}
}

type Box struct {
	MinX, MinY, MinZ, MaxX, MaxY, MaxZ float64
}

func TouchBox(x, y, z int32) Box {
	const e = 1.0 / 16.0
	return Box{
		MinX: float64(x) + e, MinY: float64(y), MinZ: float64(z) + e,
		MaxX: float64(x+1) - e, MaxY: float64(y) + 0.25, MaxZ: float64(z+1) - e,
	}
}

func (p *Physics) EntityInsideCells(x0, y0, z0, x1, y1, z1 int32, ey float64, onGround bool, changes *[]BlockChange, effects *[]Effect, primes *[]TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.touchLeaves = p.touchLeaves[:0]
	for x := x0; x <= x1; x++ {
		for y := y0; y <= y1; y++ {
			for z := z0; z <= z1; z++ {
				state := p.w.BlockAt(x, y, z)
				p.entityInside(x, y, z, state, changes, effects)
				if onGround && ey > float64(float32(y)+0.6875) && registry.BlockOf(state) == registry.BlockBigDripleaf {
					p.touchLeaves = append(p.touchLeaves, blockKey{x, y, z})
				}
			}
		}
	}
	// Drained under the lock that queued it so a concurrent wake cannot clear it.
	wakeEffects, wakePrimes := p.takeWake()
	*effects = append(*effects, wakeEffects...)
	*primes = append(*primes, wakePrimes...)
	for _, pos := range p.touchLeaves {
		p.dripleafStoodOn(pos.x, pos.y, pos.z, changes, effects)
	}
}

func (p *Physics) ToucherMissing() bool { return p.toucher == nil }

type FireSpreader interface {
	FireCanSpread(x, y, z int32) bool
}

func (p *Physics) SetFireSpreader(s FireSpreader) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.spreader = s
}

func (p *Physics) SpreaderMissing() bool { return p.spreader == nil }
