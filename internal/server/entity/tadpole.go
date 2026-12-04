package entity

import (
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const TypeTadpole = registry.EntityTypeTadpole

const tadpoleGrowTicks = 24000

type tadpoleState struct {
	age                         int
	up                          float64
	senseIn, temptationCooldown int
	tempting, lookID            int32
}

func (m *Mob) tadpoleFields(c mobCodec) {
	mobInteger(&c, "Age", &m.tadpole.age, mobDefaultZero)
	mobNumber(&c, "AgeLocked", boolTag(m.AgeLocked), orElse(nbt.ByteValue, 0), func(v int8) { m.SetMetadataAgeLocked(v != 0) })
}

func (m *Mob) CanLockAge() bool {
	if !m.Alive() || m.ageLockCooldown > 0 || (m.Type != TypeTadpole && (!Ageable(m.Type) || !m.IsBaby())) {
		return false
	}
	return !m.Type.InTag(registry.EntityTypeTagIDCannotBeAgeLocked)
}

func (m *Mob) ToggleAgeLock() bool {
	if !m.CanLockAge() {
		return false
	}
	m.SetMetadataAgeLocked(!m.AgeLocked)
	if m.Type == TypeTadpole {
		m.tadpole.age = 0
	} else {
		m.SetBaby(true)
	}
	m.ageLockCooldown = 40
	if m.AgeLocked {
		m.Persistence = true
	}
	return true
}

func tadpoleGoals(m *Mob) []goalEntry {
	return []goalEntry{
		{&panicGoal{m: m, pace: 2, brain: true}, priorityPanic, GoalMove, goalBrainTicks},
		{&temptGoal{m: m, cooldownTicks: &m.tadpole.temptationCooldown, sensedPlayer: &m.tadpole.tempting}, 2, dynamicGoalFlags, goalAlternateTicks},
		{&swimmingIdleGoal{m: m, lookID: &m.tadpole.lookID}, 4, GoalMove, goalEveryTick},
		{&timedPlayerLookGoal{m: m, reach: 6, lookID: &m.tadpole.lookID}, 7, GoalLook, goalBrainTicks},
	}
}

func (m *Mob) tadpoleBrainStep(t *tickView) {
	a := &m.tadpole
	if a.temptationCooldown > 0 {
		a.temptationCooldown--
	}
	a.senseIn--
	if a.senseIn > 0 {
		return
	}
	a.senseIn, a.tempting = 20, 0
	if p := m.nearestTemptingPlayerWithin(t, m.temptRangeOr(temptRange)); p != nil {
		a.tempting = p.EntityID
	}
}

func (m *Mob) tadpoleBrainFields(c mobCodec) {
	const key = "minecraft:temptation_cooldown_ticks"
	m.brainFields(c, func(memories nbt.Compound) {
		cooldown, _ := nbt.Get[nbt.Compound](memories, key)
		ticks, _ := nbt.IntValue(cooldown["value"])
		m.tadpole.temptationCooldown = int(ticks)
	}, func(memories *memoryMap) { memories.setPositive(key, m.tadpole.temptationCooldown) })
}

func (m *Mob) tadpoleAgeStep() bool {
	if !m.Alive() {
		return false
	}
	if !m.AgeLocked {
		m.tadpole.age++
	}
	if m.tadpole.age >= tadpoleGrowTicks {
		m.gone = true
		return true
	}
	return false
}
