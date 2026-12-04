package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const TypeCopperGolem = registry.EntityTypeCopperGolem

const (
	CopperUnaffected = iota
	CopperExposed
	CopperWeathered
	CopperOxidized
)

var copperStageNames = [...]string{"unaffected", "exposed", "weathered", "oxidized"}

const (
	copperNextUnset = -1
	copperWaxed     = -2
)

type CopperScrape int

const (
	CopperScrapeNone CopperScrape = iota
	CopperScrapeWax
	CopperScrapeStage
)

type copperGolemState struct {
	weather         int
	nextWeathering  int64
	lastBolt        uuid.UUID
	state, cooldown int
	opened          bool
	openedAt        Waypoint
}

func init() {
	kinds[TypeCopperGolem] = &kind{
		name: "Copper Golem", width: float64(float32(0.49)), height: float64(float32(0.98)), eyeHeight: float64(float32(0.8125)),
		maxHealth: 12, speed: float64(float32(0.2)), stepHeight: 1, pathLength: 48, fireAverse: true,
		sounds: MobSounds{Hurt: registry.SoundEntityCopperGolemHurt, Death: registry.SoundEntityCopperGolemDeath,
			Step: registry.SoundEntityCopperGolemStep, StepVolume: 1},
	}
	mobTracking[TypeCopperGolem] = tracking{rangeChunks: 10, updateInterval: 3}
}

func copperGolemGoals(m *Mob) []goalEntry {
	idle := &runOneGoal{m: m, flags: GoalMove, choices: []Goal{
		&randomStroll{m: m, interval: 1, pace: 1, ignoreIdle: true, pick: func(t *tickView) (Waypoint, bool) { return landRandomPos(t.w, m, 2, 2) }},
		&doNothingGoal{m: m, min: 30, max: 60},
	}}
	return []goalEntry{newFloatGoal(m),
		{&panicGoal{m: m, pace: 1.5, brain: true}, priorityPanic, GoalMove, goalBrainTicks},
		{&copperTransport{m: m}, priorityTransport, GoalMove, goalEveryTick},
		{newInteractWithDoor(m), 5, 0, goalEveryTick},
		{&gatedGoal{Goal: idle, enabled: func() bool { return m.copper.cooldown > 0 }}, priorityStroll, dynamicGoalFlags, goalEveryTick},
		{&lookAtPlayer{m: m, reach: 6}, priorityLookAt, GoalLook, goalBrainTicks},
		{&randomLookAround{m: m}, priorityLookAround, GoalMove | GoalLook, goalEveryTick},
	}
}

func (m *Mob) CopperWeather() int { return m.copper.weather }

func (m *Mob) SetCopperWeather(stage int) {
	m.SetMetadataCopperWeather(max(0, min(stage, CopperOxidized)))
}

func (m *Mob) CopperWax() bool {
	if m.copper.nextWeathering == copperWaxed {
		return false
	}
	m.copper.nextWeathering = copperWaxed
	return true
}

func (m *Mob) CopperScrapeWith() CopperScrape {
	switch {
	case m.copper.nextWeathering == copperWaxed:
		m.copper.nextWeathering = copperNextUnset
		return CopperScrapeWax
	case m.copper.weather != CopperUnaffected:
		m.copper.nextWeathering = copperNextUnset
		m.SetMetadataCopperWeather(m.copper.weather - 1)
		return CopperScrapeStage
	}
	return CopperScrapeNone
}

func (m *Mob) CopperStruck(bolt uuid.UUID) {
	if bolt == m.copper.lastBolt {
		return
	}
	m.copper.lastBolt = bolt
	if m.copper.weather != CopperUnaffected {
		m.copper.nextWeathering = copperNextUnset
		m.SetMetadataCopperWeather(m.copper.weather - 1)
	}
}

func (m *Mob) CopperShearable() bool {
	return !m.Antenna.Empty() && registry.Item(m.Antenna.ItemID).InTag(registry.ItemTagIDShearableFromCopperGolem)
}

func (m *Mob) CopperShear() protocol.ItemStack {
	stack := m.Antenna
	m.SetEquipment(protocol.EquipSaddle, protocol.ItemStack{})
	return stack
}

func (m *Mob) copperSounds(s MobSounds) MobSounds {
	switch m.copper.weather {
	case CopperWeathered:
		s.Hurt, s.Death, s.Step = registry.SoundEntityCopperGolemWeatheredHurt, registry.SoundEntityCopperGolemWeatheredDeath, registry.SoundEntityCopperGolemWeatheredStep
	case CopperOxidized:
		s.Hurt, s.Death, s.Step = registry.SoundEntityCopperGolemOxidizedHurt, registry.SoundEntityCopperGolemOxidizedDeath, registry.SoundEntityCopperGolemOxidizedStep
	default:
		s.Hurt, s.Death, s.Step = registry.SoundEntityCopperGolemHurt, registry.SoundEntityCopperGolemDeath, registry.SoundEntityCopperGolemStep
	}
	return s
}

func (m *Mob) ownGolemStep(w World, events []MobEvent) []MobEvent {
	switch m.Type {
	case TypeSnowGolem:
		return m.snowGolemStep(w, events)
	case TypeCopperGolem:
		return m.copperGolemStep(w, events)
	}
	return events
}

func (m *Mob) copperGolemStep(w World, events []MobEvent) []MobEvent {
	c := &m.copper
	if c.cooldown > 0 && !m.NoAI {
		c.cooldown--
	}
	if c.opened && (m.Dead || m.gone) {
		c.opened = false
		events = append(events, MobEvent{Mob: m, Kind: MobChestClosed, X: float64(c.openedAt.X), Y: float64(c.openedAt.Y), Z: float64(c.openedAt.Z)})
	}
	if m.Dead || c.nextWeathering == copperWaxed {
		return events
	}
	if c.nextWeathering == copperNextUnset {
		c.nextWeathering = m.GameTime + copperWeatherDelay(m)
		return events
	}
	oxidized := c.weather == CopperOxidized
	if m.GameTime >= c.nextWeathering && !oxidized {
		m.SetMetadataCopperWeather(c.weather + 1)
		if c.weather == CopperOxidized {
			c.nextWeathering = 0
		} else {
			c.nextWeathering += copperWeatherDelay(m)
		}
	}
	if !oxidized {
		return events
	}
	x, y, z := int32(math.Floor(m.X)), int32(math.Floor(m.Y)), int32(math.Floor(m.Z))
	if !w.IsAirAt(x, y, z) || m.Rand.Float32() > 0.0058 {
		return events
	}
	pose := copperStatuePoses[m.Rand.Intn(len(copperStatuePoses))]
	facing := [...]string{"south", "west", "north", "east"}[int(math.Floor(float64(m.Yaw)/90+0.5))&3]
	state, _ := registry.WithProps(registry.BlockOxidizedCopperGolemStatue.DefaultState(),
		registry.PropValue{P: registry.PropFacing, V: facing}, registry.PropValue{P: registry.PropCopperGolemPose, V: pose})
	for _, stack := range m.TakePreservedEquipment() {
		events = append(events, MobEvent{Mob: m, Kind: MobDroppedItem, Stack: stack, X: m.X, Y: m.Y, Z: m.Z})
	}
	if m.LeashHolderID != 0 {
		ev := m.leashDropEvent(m.RemoveLeash())
		ev.Untracked = true
		events = append(events, ev)
	}
	m.gone = true
	return append(events, MobEvent{Mob: m, Kind: MobTurnedToStatue, X: float64(x), Y: float64(y), Z: float64(z), BlockState: state})
}

var copperStatuePoses = [...]string{"standing", "sitting", "running", "star"}

func copperWeatherDelay(m *Mob) int64 { return int64(504000 + m.Rand.Intn(552000-504000+1)) }

func (m *Mob) copperGolemFields(c *mobCodec) {
	if c.load {
		m.SetMetadataCopperWeather(CopperUnaffected)
		name, _ := nbt.Get[nbt.String](c.tag, "weather_state")
		for i, stage := range copperStageNames {
			if string(name) == stage {
				m.SetMetadataCopperWeather(i)
			}
		}
		m.copper.nextWeathering = copperNextUnset
		if age, ok := nbt.LongValue(c.tag["next_weather_age"]); ok {
			m.copper.nextWeathering = age
		}
		if _, ok := c.tag["Brain"]; ok {
			m.copper.cooldown = 0
		}
		return
	}
	c.set("Brain", brainTag(nil))
	c.set("next_weather_age", nbt.Long(m.copper.nextWeathering))
	c.set("weather_state", nbt.String(copperStageNames[m.copper.weather]))
}

func (m *Mob) CopperAccepts(item registry.Item) bool {
	switch item {
	case registry.ItemShears:
		return m.CopperShearable()
	case registry.ItemHoneycomb:
		return m.copper.nextWeathering != copperWaxed
	}
	return item.InTag(registry.ItemTagIDAxes) && (m.copper.nextWeathering == copperWaxed || m.copper.weather != CopperUnaffected)
}

func (m *Mob) CopperGolemThrowCarried(px, py, pz float64) (MobEvent, bool) {
	stack := m.MainHand
	if stack.Empty() {
		return MobEvent{}, false
	}
	m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{})
	return m.throwEvent(stack, px, py, pz, piglinThrowSpeed, piglinThrowSpeed, piglinThrowDrop), true
}

func (m *Mob) SaddleSlot() protocol.ItemStack {
	if m.Type == TypeCopperGolem {
		return m.Antenna
	}
	return m.Horse.Saddle
}
