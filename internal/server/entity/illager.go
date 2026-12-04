package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const TypeVindicator = registry.EntityTypeVindicator

func init() {
	kinds[TypeVindicator] = &kind{
		name: "Vindicator", width: 0.6, height: 1.95, eyeHeight: 1.6575,
		maxHealth: 24, speed: float64(float32(0.35)), hostile: true, followRange: 12, attackDamage: 5,
		sounds: MobSounds{
			Ambient: registry.SoundEntityVindicatorAmbient,
			Hurt:    registry.SoundEntityVindicatorHurt,
			Death:   registry.SoundEntityVindicatorDeath,
		},
	}
	mobTracking[TypeVindicator] = tracking{rangeChunks: 8, updateInterval: 3}
}

var (
	illagerKinds = mobKindsMatching(IsIllagerType)
	raiderKinds  = mobKindsMatching(isRaiderType)
)

func IsIllagerType(t MobType) bool {
	return t == TypeVindicator || t == TypePillager || t == TypeEvoker || t == TypeIllusioner
}

func isRaiderType(t MobType) bool { return IsIllagerType(t) || t == TypeWitch || t == TypeRavager }

func IsRaiderType(t MobType) bool { return isRaiderType(t) }

func (m *Mob) WearOminousBanner(banner protocol.ItemStack) {
	m.LeadWithBanner(banner)
	m.Patrolling = true
}

const patrolLeaderOdds = 0.06

func (m *Mob) LeadWithBanner(banner protocol.ItemStack) {
	m.SetEquipment(protocol.EquipFeet+wornHead, banner)
	m.PatrolLeader = true
	m.DropChances[2+wornHead] = guaranteedDropChance
}

func (m *Mob) DropSpawnLead() { m.PatrolLeader = false }

func (m *Mob) DressSpawnLeader(banner protocol.ItemStack) {
	if m.PatrolLeader && m.Worn[wornHead].Empty() {
		m.LeadWithBanner(banner)
	}
}

func (m *Mob) Captain() bool {
	return m.PatrolLeader && m.Worn[wornHead].ItemID == int32(registry.ItemWhiteBanner)
}

func (m *Mob) MarkJohnny() { m.Johnny = true }

func (m *Mob) finalizeVindicator(dice Dice, local rules.LocalDifficulty) {
	m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{ItemID: int32(registry.ItemIronAxe), Count: 1})
	m.rollSpawnEnchantments(dice, local)
}

var (
	abstractVillagerKinds = mobKindsMatching(isAbstractVillager)
	ironGolemKinds        = []MobType{TypeIronGolem}
)

func isAbstractVillager(t MobType) bool { return t == TypeVillager || t == TypeWanderingTrader }

func illagerTargetable(o *Mob) bool { return !isAbstractVillager(o.Type) || !o.IsBaby() }

func illagerVillagerTarget(o *Mob) bool { return isAbstractVillager(o.Type) && illagerTargetable(o) }

func illagerTargets(m *Mob, villagerUnsighted bool) []goalEntry {
	return []goalEntry{
		{&hurtByGoal{m: m, alertOthers: true, ignore: isRaiderType}, 1, GoalTarget, goalAlternateTicks},
		{&nearestTargetGoal{m: m}, 2, GoalTarget, goalAlternateTicks},
		{&mobTargetGoal{m: m, unsighted: villagerUnsighted, kinds: abstractVillagerKinds, matches: illagerVillagerTarget}, 3, GoalTarget, goalAlternateTicks},
		{&mobTargetGoal{m: m, kinds: ironGolemKinds}, 3, GoalTarget, goalAlternateTicks},
	}
}

const (
	illagerCreakingWalk   = 1.0
	illagerCreakingSprint = 1.2
)

func vindicatorGoals(m *Mob) []goalEntry {
	goals := append([]goalEntry{newFloatGoal(m), {newCreakingAvoidGoal(m, illagerCreakingWalk, illagerCreakingSprint), 1, GoalMove, goalAlternateTicks},
		{newObtainBannerGoal(m), 1, GoalMove, goalAlternateTicks}}, illagerTargets(m, false)...)
	goals = append(goals,
		goalEntry{newVindicatorBreakDoorGoal(m), 2, GoalMove, goalEveryTick},
		goalEntry{newOpenDoorGoal(m, false, func() bool { return m.InRaid }), 3, 0, goalEveryTick},
		goalEntry{&mobTargetGoal{m: m, gate: func() bool { return m.Johnny }, eager: true, matches: func(o *Mob) bool {
			return !IsIllagerType(o.Type) && illagerTargetable(o)
		}}, 4, GoalTarget, goalAlternateTicks},
		goalEntry{&holdGroundGoal{m: m}, 4, GoalMove | GoalLook, goalEveryTick},
		goalEntry{&meleeAttackGoal{m: m}, 5, GoalMove | GoalLook, goalEveryTick},
		goalEntry{&randomStroll{m: m, pace: 0.6}, 8, GoalMove, goalAlternateTicks},
		goalEntry{&lookAtPlayer{m: m, reach: 3}, 9, GoalLook, goalBrainTicks},
		goalEntry{&lookAtMob{m: m}, 10, GoalLook, goalAlternateTicks},
	)
	return withRaidGoals(m, goals)
}

type lookAtMob struct {
	m       *Mob
	reach   float64
	remains int
	target  int32
}

const (
	lookAtMobRange  = 8.0
	lookAtMobRangeY = 3.0
)

func (g *lookAtMob) rangeSq() float64 {
	if g.reach != 0 {
		return g.reach * g.reach
	}
	return lookAtMobRange * lookAtMobRange
}

func (g *lookAtMob) CanStart(t *tickView) bool {
	m := g.m
	if m.Rand.Float64() >= lookChance {
		return false
	}
	var nearest *Mob
	best := g.rangeSq()
	for _, o := range t.others {
		if o == m || !o.Alive() || math.Abs(o.Y-m.Y) > m.height()+lookAtMobRangeY {
			continue
		}
		if d := Dist2(m.X, m.Y, m.Z, o.X, o.Y, o.Z); d <= best {
			best, nearest = d, o
		}
	}
	if nearest == nil {
		return false
	}
	g.target = nearest.ID
	return true
}

func (g *lookAtMob) Start(*tickView) {
	g.remains = reducedTickDelay(lookForTicks + g.m.Rand.Intn(lookForVaries))
}

func (g *lookAtMob) other(t *tickView) *Mob {
	o := t.mobByID(g.target)
	if o == nil || !o.Alive() || Dist2(g.m.X, g.m.Y, g.m.Z, o.X, o.Y, o.Z) > g.rangeSq() {
		return nil
	}
	return o
}

func (g *lookAtMob) ShouldContinue(t *tickView) bool {
	return g.remains > 0 && g.other(t) != nil
}

func (g *lookAtMob) Tick(t *tickView) {
	g.remains--
	if o := g.other(t); o != nil {
		m := g.m
		dx, dz := o.X-m.X, o.Z-m.Z
		m.HeadYaw = float32(yawToward(dx, dz))
		m.Pitch = float32(pitchToward(dx, o.Y+o.eyeHeight()-(m.Y+m.eyeHeight()), dz))
	}
}

func (g *lookAtMob) Stop(*tickView) {}
