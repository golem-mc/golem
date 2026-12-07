package world

import (
	"math"

	"github.com/golem-mc/golem/registry"
)

func (w *World) eyeblossomOpen(x, y, z int32) (open, ok bool) {
	v := w.environmentAtBlock(envEyeblossomOpen, x, y, z)
	return v == 1, v != -1
}

func (p *Physics) eyeblossomFlip(x, y, z int32, state uint16) (uint16, bool) {
	b := registry.BlockOf(state)
	if int(state) >= registry.StateCount || (b != registry.BlockClosedEyeblossom && b != registry.BlockOpenEyeblossom) {
		return state, false
	}
	open, ok := p.w.eyeblossomOpen(x, y, z)
	if !ok {
		return state, false
	}
	want := registry.BlockClosedEyeblossom
	if open {
		want = registry.BlockOpenEyeblossom
	}
	if b == want {
		return state, false
	}
	return want.DefaultState(), true
}

func isEyeblossom(state uint16) bool {
	b := registry.BlockOf(state)
	return b == registry.BlockClosedEyeblossom || b == registry.BlockOpenEyeblossom
}

func eyeblossomOpenState(state uint16) bool {
	b := registry.BlockOf(state)
	return b == registry.BlockOpenEyeblossom || b == registry.BlockPottedOpenEyeblossom
}

func (p *Physics) eyeblossomRandomTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if next, flipped := p.eyeblossomFlip(x, y, z, state); flipped {
		p.eyeblossomTakeState(x, y, z, state, next, true, changes)
	}
}

func (p *Physics) eyeblossomScheduledTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if next, flipped := p.eyeblossomFlip(x, y, z, state); flipped {
		p.eyeblossomTakeState(x, y, z, state, next, false, changes)
	}
}

func (p *Physics) eyeblossomTakeState(x, y, z int32, from, to uint16, long bool, changes *[]BlockChange) {
	p.setShaped(x, y, z, to, changes)
	p.eyeblossomTell(x, y, z, to, long)
	for dx := int32(-3); dx <= 3; dx++ {
		for dy := int32(-2); dy <= 2; dy++ {
			for dz := int32(-3); dz <= 3; dz++ {
				nx, ny, nz := x+dx, y+dy, z+dz
				if p.w.BlockAt(nx, ny, nz) != from {
					continue
				}
				dist := math.Sqrt(float64(dx*dx + dy*dy + dz*dz))
				lo, hi := int(dist*5.0), int(dist*10.0)
				p.schedule(nx, ny, nz, p.now+int64(lo+p.rng.Intn(hi-lo+1)))
			}
		}
	}
}

func eyeblossomSound(state uint16, long bool) registry.Sound {
	if eyeblossomOpenState(state) {
		if long {
			return registry.SoundBlockEyeblossomOpenLong
		}
		return registry.SoundBlockEyeblossomOpen
	}
	if long {
		return registry.SoundBlockEyeblossomCloseLong
	}
	return registry.SoundBlockEyeblossomClose
}

func (p *Physics) eyeblossomTell(x, y, z int32, to uint16, long bool) {
	effect := Effect{
		SoundID: eyeblossomSound(to, long), X: x, Y: y, Z: z, Volume: 1, Pitch: 1,
		Trail: p.eyeblossomTrail(x, y, z, to),
	}
	if long {
		p.randomEffects = append(p.randomEffects, effect)
	} else {
		p.effects = append(p.effects, effect)
	}
}

func (p *Physics) eyeblossomTrail(x, y, z int32, state uint16) *TrailParticle {
	color := int32(0x5F5F5F)
	if eyeblossomOpenState(state) {
		color = 16545810
	}
	lifetime := 0.5 + p.rng.Float64()
	vx, vy, vz := p.rng.Float64()-0.5, p.rng.Float64()+1.0, p.rng.Float64()-0.5
	cx, cy, cz := float64(x)+0.5, float64(y)+0.5, float64(z)+0.5
	return &TrailParticle{
		X: cx, Y: cy, Z: cz,
		TargetX: cx + vx*lifetime, TargetY: cy + vy*lifetime, TargetZ: cz + vz*lifetime,
		Color: color, Duration: int32(20.0 * lifetime),
	}
}

func (p *Physics) pottedEyeblossomRandomTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	open, ok := p.w.eyeblossomOpen(x, y, z)
	if !ok || open == (registry.BlockOf(state) == registry.BlockPottedOpenEyeblossom) {
		return
	}
	to := registry.BlockPottedClosedEyeblossom.DefaultState()
	if open {
		to = registry.BlockPottedOpenEyeblossom.DefaultState()
	}
	p.setShaped(x, y, z, to, changes)
	p.eyeblossomTell(x, y, z, to, true)
}
