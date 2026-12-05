package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const (
	stepDistScale = 0.6
	stepVolume    = 0.15
)

type stepState struct {
	moveDist, nextStep float32
	started            bool
}

func (st *stepState) advance(distance float32) bool {
	if !st.started {
		st.started, st.nextStep = true, 1
	}
	st.moveDist += distance
	return st.moveDist > st.nextStep
}

func (m *Mob) stepSoundStep(w World, dx, dy, dz float64, events []MobEvent) []MobEvent {
	st := &m.stride
	hw := m.BbWidth() / 2
	flat := float32(math.Hypot(dx, dz) * stepDistScale)
	walked := flat
	var supporting uint16
	var looked bool
	if full := float32(math.Sqrt(dx*dx+dy*dy+dz*dz) * stepDistScale); full > flat {
		supporting, looked = m.supportingState(w, hw), true
		if rules.IsStateClimbable(supporting) {
			walked = full
		}
	}
	if !st.advance(walked) {
		return events
	}
	if !looked {
		supporting = m.supportingState(w, hw)
	}
	if rules.IsAir(supporting) {
		return events
	}
	ex, ey, ez, effect := rules.OnPosCell(w, m.X, m.Y, m.Z, hw)
	if m.kind().walksOnLava && rules.IsAir(effect) {
		at := m.cell()
		if state := w.BlockAt(at.X, at.Y, at.Z); registry.BlockOf(state) == registry.BlockLava {
			ex, ey, ez, effect = at.X, at.Y, at.Z, state
		}
	}
	sounds := m.stepsOn(effect, dy)
	if sounds {
		events = m.stepEvent(w, ex, ey, ez, effect, events)
	}
	walks := m.stepsOn(supporting, dy)
	if sounds || walks {
		st.nextStep = m.nextStep()
		if walks && m.Type != TypeWarden {
			events = append(events, MobEvent{Mob: m, Kind: MobStepped, BlockState: supporting})
		}
	} else if m.InWater() {
		st.nextStep = m.nextStep()
		events = m.swimEvent(events)
		if m.Type != TypeWarden {
			events = append(events, MobEvent{Mob: m, Kind: MobSwamStride})
		}
	}
	return events
}

func (m *Mob) supportingState(w World, hw float64) uint16 {
	x, y, z := rules.StandingBlock(w, m.X, m.Y, m.Z, hw)
	return w.BlockAt(x, y, z)
}

func (m *Mob) stepsOn(state uint16, dy float64) bool {
	if rules.IsAir(state) {
		return false
	}
	return (m.OnGround || rules.IsStateClimbable(state) || m.Crouching && dy == 0) && !m.Swimming
}

func (m *Mob) nextStep() float32 {
	if m.Type == TypeWarden {
		return m.stride.moveDist + 0.55
	}
	if m.Type == TypeStrider {
		return m.stride.moveDist + 0.6
	}
	return float32(int32(m.stride.moveDist) + 1)
}

func (m *Mob) stepEvent(w World, x, y, z int32, state uint16, events []MobEvent) []MobEvent {
	sound, volume, pitch, ok := m.stepVoice(w, x, y, z, state)
	if ok {
		events = append(events, MobEvent{Mob: m, Kind: MobSounded, SoundID: sound, Volume: volume, Pitch: pitch})
	}
	if ok && m.Type == TypeHorse && sound == registry.SoundEntityHorseGallop && m.Rand.Intn(10) == 0 {
		breathe := registry.SoundEntityHorseBreathe
		if m.IsBaby() {
			breathe = registry.SoundEntityBabyHorseBreathe
		}
		events = append(events, MobEvent{Mob: m, Kind: MobSounded, SoundID: breathe, Volume: volume * 4, Pitch: pitch})
	}
	if chime, ok := m.crystal.Chime(state, int64(m.Age), m.Rand.Float32); ok {
		events = append(events, MobEvent{Mob: m, Kind: MobSounded, SoundID: chime.Event, Volume: chime.Volume, Pitch: chime.Pitch})
	}
	return events
}

func (m *Mob) stepVoice(w World, x, y, z int32, state uint16) (sound registry.Sound, volume, pitch float32, ok bool) {
	switch m.Type {
	case TypeNautilus, TypeZombieNautilus, TypeHappyGhast:
		return registry.SoundNone, 0, 0, false
	case TypeStrider:
		if m.InLava() {
			return registry.SoundEntityStriderStepLava, 1, 1, true
		}
	case TypeHorse, TypeDonkey, TypeMule, TypeSkeletonHorse, TypeZombieHorse:
		return m.horseStepVoice(w, x, y, z, state)
	case TypeCamel:
		return m.camelStepVoice(state), 1, 1, true
	case TypeCamelHusk:
		return m.camelStepVoice(state), 0.4, 1, true
	}
	if m.Type == TypeTurtle {
		if m.IsBaby() {
			return registry.SoundEntityTurtleShambleBaby, stepVolume, 1, true
		}
		return registry.SoundEntityTurtleShamble, stepVolume, 1, true
	}
	if own := m.Sounds(); own.Step != registry.SoundNone {
		volume = own.StepVolume
		if volume == 0 {
			volume = stepVolume
		}
		return own.Step, volume, 1, true
	}
	sound, volume, pitch, ok = rules.BlockStepSound(state)
	return sound, volume * stepVolume, pitch, ok
}

func (m *Mob) horseStepVoice(w World, x, y, z int32, state uint16) (registry.Sound, float32, float32, bool) {
	if b := registry.BlockOf(state); b == registry.BlockWater || b == registry.BlockLava {
		return registry.SoundNone, 0, 0, false
	}
	event, volume, pitch, ok := rules.BlockStepSound(state)
	if above := w.BlockAt(x, y+1, z); registry.BlockOf(above) == registry.BlockSnow {
		event, volume, pitch, ok = rules.BlockStepSound(above)
	}
	if !ok {
		return registry.SoundNone, 0, 0, false
	}
	if !m.Chested() && (m.Horse.Rider != uuid.Nil || len(m.Passengers) > 0 || len(m.Horse.ExtraRiderIDs) > 0) {
		m.Horse.gallopSoundCounter++
		switch count := m.Horse.gallopSoundCounter; {
		case count <= 5:
			return registry.SoundEntityHorseStepWood, volume * stepVolume, pitch, true
		case count%3 == 0:
			return registry.SoundEntityHorseGallop, volume * stepVolume, pitch, true
		default:
			return registry.SoundNone, 0, 0, false
		}
	}
	sound := registry.SoundEntityHorseStep
	if m.IsBaby() {
		sound = registry.SoundEntityBabyHorseStep
	}
	switch event {
	case registry.SoundBlockWoodStep, registry.SoundBlockNetherWoodStep, registry.SoundBlockStemStep, registry.SoundBlockCherryWoodStep, registry.SoundBlockBambooWoodStep:
		sound = registry.SoundEntityHorseStepWood
	}
	return sound, volume * stepVolume, pitch, true
}

func (m *Mob) swimEvent(events []MobEvent) []MobEvent {
	speed := math.Sqrt(m.VX*m.VX*0.2+m.VY*m.VY+m.VZ*m.VZ*0.2) * 0.35
	pitch := 1 + (m.Rand.Float32()-m.Rand.Float32())*0.4
	volume := float32(math.Min(1, speed))
	if m.Type == TypeTurtle {
		volume *= 1.5
	}
	if m.Type == TypeSkeletonHorse {
		if m.OnGround {
			volume = 0.3
		} else {
			volume = min(0.1, volume*25)
		}
	}
	return append(events, MobEvent{Mob: m, Kind: MobSounded, SoundID: m.swimEventName(),
		Volume: volume, Pitch: pitch})
}

func (m *Mob) hostileSounding() bool {
	return m.monsterClass() || m.Type == TypeHoglin
}

func (m *Mob) swimEventName() registry.Sound {
	switch {
	case m.Type == TypeSkeletonHorse:
		if m.OnGround {
			if m.Horse.Rider != uuid.Nil || len(m.Passengers) > 0 || len(m.Horse.ExtraRiderIDs) > 0 {
				m.Horse.gallopSoundCounter++
				if m.Horse.gallopSoundCounter > 5 {
					if m.Horse.gallopSoundCounter%3 == 0 {
						return registry.SoundEntitySkeletonHorseGallopWater
					}
					return registry.SoundEntitySkeletonHorseSwim
				}
			}
			return registry.SoundEntitySkeletonHorseStepWater
		}
		return registry.SoundEntitySkeletonHorseSwim
	case m.Type == TypeNautilus:
		if m.IsBaby() {
			return registry.SoundEntityBabyNautilusSwim
		}
		return registry.SoundEntityNautilusSwim
	case m.Type == TypeZombieNautilus:
		if m.IsBaby() {
			return registry.SoundEntityBabyNautilusSwim
		}
		return registry.SoundEntityZombieNautilusSwim
	case m.Type == TypeDolphin:
		return registry.SoundEntityDolphinSwim
	case m.Type == TypeDrowned:
		return registry.SoundEntityDrownedSwim
	case m.Type == TypeTurtle:
		return registry.SoundEntityTurtleSwim
	case m.Type == TypeAxolotl:
		return registry.SoundEntityAxolotlSwim
	case m.hostileSounding():
		return registry.SoundEntityHostileSwim
	}
	return registry.SoundEntityGenericSwim
}

func (m *Mob) RiddenStepSounds(w World, fromX, fromY, fromZ float64) []MobEvent {
	updateFluid(w, m.mobBox(), m.X, m.Y+m.EyeHeight(), m.Z, false, &m.waterFluid, &m.lavaFluid)
	return m.stepSoundStep(w, m.X-fromX, m.Y-fromY, m.Z-fromZ, nil)
}
