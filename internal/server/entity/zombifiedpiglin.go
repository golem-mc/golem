package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

const TypeZombifiedPiglin = registry.EntityTypeZombifiedPiglin

type piglinState struct {
	firstAngerSoundIn int
	alertIn           int
	hadTarget         bool
}

const (
	piglinAlertMin = 4 * 20
	piglinAlertMax = 6 * 20
)

func piglinGoals(m *Mob) []goalEntry {
	return []goalEntry{
		{newZombieBreakDoorGoal(m), 1, 0, goalEveryTick},
		{&hurtByGoal{m: m, alertOthers: true}, priorityHurtBy, GoalTarget, goalAlternateTicks},
		{&nearestTargetGoal{m: m, accept: func(t *tickView, p *Player) bool {
			return m.angryAt(t.w, p)
		}}, priorityNearest, GoalTarget, goalAlternateTicks},
		{&meleeAttackGoal{m: m}, priorityNearest, GoalMove | GoalLook, goalEveryTick},
		{newZombieAttackTurtleEggGoal(m), 4, GoalMove | GoalJump, goalEveryTick},
		{&resetAngerGoal{m: m, alertSame: true}, 4, 0, goalAlternateTicks},
		{&randomStroll{m: m}, hostileStroll, GoalMove, goalAlternateTicks},
		{&lookAtPlayer{m: m}, hostileLookAt, GoalLook, goalBrainTicks},
		{&randomLookAround{m: m}, hostileLookAround, GoalMove | GoalLook, goalEveryTick},
	}
}

func (m *Mob) piglinAlertStep(t *tickView) {
	has := m.TargetID != 0
	if has && !m.piglin.hadTarget {
		m.piglin.firstAngerSoundIn = m.Rand.Intn(21)
		m.piglin.alertIn = m.piglinAlertInterval()
	}
	m.piglin.hadTarget = has
	if m.Angry() && m.piglin.firstAngerSoundIn > 0 {
		m.piglin.firstAngerSoundIn--
		if m.piglin.firstAngerSoundIn == 0 {
			t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded,
				SoundID: registry.SoundEntityZombifiedPiglinAngry, Volume: m.SoundVolume() * 2, Pitch: m.VoicePitch() * 1.8})
		}
	}
	if !has {
		return
	}
	if m.piglin.alertIn > 0 {
		m.piglin.alertIn--
		return
	}
	if p := m.targetIn(t); p != nil && m.seesTarget(t.w, p) {
		for _, o := range m.herdNear(t, m.followRange()+2) {
			if o == m || o.Type != TypeZombifiedPiglin || o.TargetID != 0 || !o.Alive() || !alertReaches(m, o) {
				continue
			}
			o.SetMetadataTargetID(m.TargetID)
			o.alerted = m.TargetID
		}
	}
	m.piglin.alertIn = m.piglinAlertInterval()
}

func (m *Mob) piglinAlertInterval() int {
	return piglinAlertMin + m.Rand.Intn(piglinAlertMax-piglinAlertMin+1)
}

func (m *Mob) rollPiglinHand(dice Dice) {
	tool := int32(registry.ItemGoldenSword)
	if dice.NextIntN(20) == 0 {
		tool = int32(registry.ItemGoldenSpear)
	}
	m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{ItemID: tool, Count: 1})
}

func (m *Mob) EquipPiglinHand() {
	m.rollPiglinHand(m.equipmentDice())
}
