package rules

import (
	"math"

	"github.com/golem-mc/golem/registry"
)

const stepScale = 0.6

type StepTracker struct {
	moveDist float32
	nextStep float32
}

type Stride struct {
	DX, DY, DZ float64

	Climbing bool

	InWater bool

	SupportAir bool

	OnGround, Crouching, Swimming bool
}

func (t *StepTracker) Advance(s Stride) (stepped, swam bool) {
	if t.nextStep == 0 {
		t.nextStep = 1
	}
	moved := math.Sqrt(s.DX*s.DX+s.DY*s.DY+s.DZ*s.DZ) * stepScale
	if !s.Climbing {
		moved = math.Hypot(s.DX, s.DZ) * stepScale
	}
	t.moveDist += float32(moved)
	if t.moveDist <= t.nextStep || s.SupportAir {
		return false, false
	}
	if (s.OnGround || s.Climbing || s.Crouching && s.DY == 0) && !s.Swimming {
		t.nextStep = float32(int(t.moveDist) + 1)
		return true, false
	}
	if s.InWater {
		t.nextStep = float32(int(t.moveDist) + 1)
		return false, true
	}
	return false, false
}

func IsClimbableSupport(state uint16) bool {
	return registry.BlockOf(state).InTag(climbableBlocks) || registry.BlockOf(state) == registry.BlockPowderSnow
}

var (
	insideStepSoundBlocks      = registry.BlockTagOf("minecraft:inside_step_sound_blocks")
	combinationStepSoundBlocks = registry.BlockTagOf("minecraft:combination_step_sound_blocks")
	crystalSoundBlocks         = registry.BlockTagOf("minecraft:crystal_sound_blocks")
)

type StepSound struct {
	Event         registry.Sound
	Volume, Pitch float32
}

func PlayerStepSounds(on, above uint16, inWater bool) (step, muffled StepSound) {
	if inWater {
		return StepSound{}, scaledStep(on, 0.05, 0.8)
	}
	switch b := registry.BlockOf(above); {
	case b.InTag(combinationStepSoundBlocks):
		return scaledStep(above, 0.15, 1), scaledStep(on, 0.05, 0.8)
	case b.InTag(insideStepSoundBlocks):
		return scaledStep(above, 0.15, 1), StepSound{}
	}
	return scaledStep(on, 0.15, 1), StepSound{}
}

func scaledStep(state uint16, volume, pitch float32) StepSound {
	event, v, p, ok := BlockStepSound(state)
	if !ok {
		return StepSound{}
	}
	return StepSound{Event: event, Volume: v * volume, Pitch: p * pitch}
}

func SwimSoundVolume(vx, vy, vz float64) float32 {
	return min(1, float32(math.Sqrt(vx*vx*0.2+vy*vy+vz*vz*0.2))*0.35)
}

func PlayerSplashSound(vx, vy, vz float64) (event registry.Sound, volume float32) {
	volume = min(1, float32(math.Sqrt(vx*vx*0.2+vy*vy+vz*vz*0.2))*0.2)
	if volume < 0.25 {
		return registry.SoundEntityPlayerSplash, volume
	}
	return registry.SoundEntityPlayerSplashHighSpeed, volume
}

func SwimSoundPitch(r1, r2 float32) float32 {
	return 1 + (r1-r2)*0.4
}

const crystalChimeTicks = 20

type CrystalStep struct {
	last      int64
	intensity float32
}

func (c *CrystalStep) Chime(state uint16, now int64, roll func() float32) (StepSound, bool) {
	if !registry.BlockOf(state).InTag(crystalSoundBlocks) || now < c.last+crystalChimeTicks {
		return StepSound{}, false
	}
	c.intensity *= float32(math.Pow(0.997, float64(now-c.last)))
	c.intensity = min(1, c.intensity+0.07)
	c.last = now
	return StepSound{
		Event:  registry.SoundBlockAmethystBlockChime,
		Volume: 0.1 + c.intensity*1.2,
		Pitch:  0.5 + c.intensity*roll()*1.2,
	}, true
}
