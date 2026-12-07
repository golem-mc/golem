package entity

import (
	"cmp"
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const GoalTarget GoalFlags = 1 << 3

const (
	priorityHurtBy      = 1
	priorityNearest     = 2
	priorityGolemTarget = 3
	priorityMelee       = 3
	hostileStroll       = 7
	hostileLookAt       = 8
	hostileLookAround   = 8

	priorityRestrictSun = 2
	priorityFleeSun     = 3
	priorityRanged      = 4
	skeletonStroll      = 5
	skeletonLookAt      = 6
	skeletonLookAround  = 6
)

func hostileGoals(m *Mob) []goalEntry {
	if m.Type == TypeEnderman {
		return endermanGoals(m)
	}
	if m.Type == TypeCreeper {
		return []goalEntry{
			newFloatGoal(m),
			{&nearestTargetGoal{m: m}, 1, GoalTarget, goalAlternateTicks},
			{&hurtByGoal{m: m}, 2, GoalTarget, goalAlternateTicks},
			{&swellGoal{m: m}, 2, GoalMove, goalEveryTick},
			{newCreeperAvoidGoal(m), 3, GoalMove, goalAlternateTicks},
			{&meleeAttackGoal{m: m}, 4, GoalMove | GoalLook, goalEveryTick},
			{&randomStroll{m: m}, 5, GoalMove, goalAlternateTicks},
			{&lookAtPlayer{m: m}, 6, GoalLook, goalBrainTicks},
			{&randomLookAround{m: m}, 6, GoalMove | GoalLook, goalEveryTick},
		}
	}
	if m.is(TypeSpider) {
		return []goalEntry{
			newFloatGoal(m),
			{&hurtByGoal{m: m}, 1, GoalTarget, goalAlternateTicks},
			{&spiderTargetGoal{nearestTargetGoal{m: m}}, 2, GoalTarget, goalAlternateTicks},
			{&avoidGoal{m: m, active: func() bool { return true }, maxDist: 6, walk: 1, sprint: 1.2, mobs: []MobType{TypeArmadillo}, mobOK: func(o *Mob) bool { return !o.ArmadilloScared() }}, 2, GoalMove, goalAlternateTicks},
			{&spiderGolemTargetGoal{mobTargetGoal{m: m, victim: TypeIronGolem}}, 3, GoalTarget, goalAlternateTicks},
			{&leapAtTargetGoal{m: m}, 3, GoalJump | GoalMove, goalAlternateTicks},
			{&spiderAttackGoal{meleeAttackGoal{m: m, climb: true, followUnseen: true}}, 4, GoalMove | GoalLook, goalEveryTick},
			{&randomStroll{m: m}, 5, GoalMove, goalAlternateTicks},
			{&lookAtPlayer{m: m}, 6, GoalLook, goalBrainTicks},
			{&randomLookAround{m: m}, 6, GoalMove | GoalLook, goalEveryTick},
		}
	}
	if m.Type == TypeSilverfish {
		return silverfishGoals(m)
	}
	if m.Type == TypeEndermite {
		return []goalEntry{
			newFloatGoal(m),
			{&climbPowderSnowGoal{m: m}, priorityFloat, GoalJump, goalEveryTick},
			{&hurtByGoal{m: m, alertOthers: true}, 1, GoalTarget, goalAlternateTicks},
			{&nearestTargetGoal{m: m}, 2, GoalTarget, goalAlternateTicks},
			{&meleeAttackGoal{m: m}, 2, GoalMove | GoalLook, goalEveryTick},
			{&randomStroll{m: m}, 3, GoalMove, goalAlternateTicks},
			{&lookAtPlayer{m: m}, 7, GoalLook, goalBrainTicks},
			{&randomLookAround{m: m}, 8, GoalMove | GoalLook, goalEveryTick},
		}
	}
	if m.Type == TypeWitch {
		return witchGoals(m)
	}
	if m.Type == TypeDrowned {
		return drownedGoals(m)
	}
	if m.isCube() {
		return cubeGoals(m)
	}
	if m.is(TypeSkeleton) {
		goals := []goalEntry{
			{&hurtByGoal{m: m}, priorityHurtBy, GoalTarget, goalAlternateTicks},
			{&nearestTargetGoal{m: m}, priorityNearest, GoalTarget, goalAlternateTicks},
			{&restrictSunGoal{m: m}, priorityRestrictSun, 0, goalAlternateTicks},
			{&fleeSunGoal{m: m}, priorityFleeSun, GoalMove, goalAlternateTicks},
			{&avoidGoal{m: m, active: func() bool { return true }, maxDist: 6,
				walk: 1.0, sprint: 1.2, mobs: []MobType{TypeWolf}}, 3, GoalMove, goalAlternateTicks},
			{&mobTargetGoal{m: m, victim: TypeIronGolem}, priorityGolemTarget, GoalTarget, goalAlternateTicks},
			{&mobTargetGoal{m: m, kinds: babyTurtleKinds, matches: isBabyTurtleAshore}, priorityGolemTarget, GoalTarget, goalAlternateTicks},
			{&rangedAttackGoal{m: m}, priorityRanged, GoalMove | GoalLook, goalEveryTick},
			{&meleeAttackGoal{m: m, pace: skeletonMeleePace, refuse: m.holdsBow}, priorityRanged, GoalMove | GoalLook, goalEveryTick},
			{&randomStroll{m: m}, skeletonStroll, GoalMove, goalAlternateTicks},
			{&lookAtPlayer{m: m}, skeletonLookAt, GoalLook, goalBrainTicks},
			{&randomLookAround{m: m}, skeletonLookAround, GoalMove | GoalLook, goalEveryTick},
		}
		if m.Type == TypeWitherSkeleton {
			piglins := &mobTargetGoal{m: m, kinds: piglinKinds}
			i := slices.IndexFunc(goals, func(g goalEntry) bool { return g.rank() > priorityGolemTarget })
			goals = slices.Insert(goals, i, goalEntry{piglins, priorityGolemTarget, GoalTarget, goalAlternateTicks})
		}
		return goals
	}
	if m.isPiglin() {
		return piglinMindGoals(m)
	}
	if m.Type == TypeZombifiedPiglin {
		return piglinGoals(m)
	}
	return withZombieTargets(m, []goalEntry{
		{newZombieBreakDoorGoal(m), 1, 0, goalEveryTick},
		{&spearUseGoal{m: m}, priorityZombieSpear, GoalMove | GoalLook, goalEveryTick},
		{&hurtByGoal{m: m, alertOthers: true}, priorityHurtBy, GoalTarget, goalAlternateTicks},
		{&nearestTargetGoal{m: m}, priorityNearest, GoalTarget, goalAlternateTicks},
		{&meleeAttackGoal{m: m}, priorityMelee, GoalMove | GoalLook, goalEveryTick},
		{&moveThroughVillage{m: m}, moveVillagePriority, GoalMove, goalAlternateTicks},
		{newZombieAttackTurtleEggGoal(m), 4, GoalMove | GoalJump, goalEveryTick},
		{&randomStroll{m: m}, hostileStroll, GoalMove, goalAlternateTicks},
		{&lookAtPlayer{m: m}, hostileLookAt, GoalLook, goalBrainTicks},
		{&randomLookAround{m: m}, hostileLookAround, GoalMove | GoalLook, goalEveryTick},
	})
}

func withZombieTargets(m *Mob, goals []goalEntry, extra ...goalEntry) []goalEntry {
	goals = append(append(goals, extra...), zombieMobTargets(m)...)
	slices.SortStableFunc(goals, func(a, b goalEntry) int { return cmp.Compare(a.rank(), b.rank()) })
	return goals
}

func isPrey(k MobType) bool {
	switch k {
	case TypeVillager, TypeWanderingTrader, TypeIronGolem, TypeTurtle, TypeAxolotl:
		return true
	}
	return false
}

func zombieMobTargets(m *Mob) []goalEntry {
	return []goalEntry{
		{&mobTargetGoal{m: m, fromPrey: true, unsighted: true, kinds: abstractVillagerKinds}, 3, GoalTarget, goalAlternateTicks},
		{&mobTargetGoal{m: m, fromPrey: true, kinds: ironGolemKinds}, 3, GoalTarget, goalAlternateTicks},
		{&mobTargetGoal{m: m, fromPrey: true, kinds: babyTurtleKinds, matches: isBabyTurtleAshore}, 5, GoalTarget, goalAlternateTicks},
	}
}

func (m *Mob) targetIn(t *tickView) *Player {
	if m.TargetID == 0 {
		return nil
	}
	for i := range t.players {
		if p := &t.players[i]; p.EntityID == m.TargetID {
			if !t.canAttackPlayer(p) {
				return nil
			}
			return p
		}
	}
	if o := t.mobByID(m.TargetID); o != nil && o.Alive() {
		p := o.asTarget()
		if !p.Huntable {
			return nil
		}
		return &p
	}
	return nil
}

func (t *tickView) canAttackPlayer(p *Player) bool {
	return p.Huntable && t.w.Difficulty() != rules.DifficultyPeaceful
}

func (t *tickView) mobByID(id int32) *Mob {
	if t.push != nil {
		return t.push.lookupByID(id)
	}
	if t.byID != nil {
		return t.byID[id]
	}
	return mobByID(t.others, id)
}

func mobByID(others []*Mob, id int32) *Mob {
	for _, o := range others {
		if o.ID == id {
			return o
		}
	}
	return nil
}

func (o *Mob) asTarget() Player {
	return Player{X: o.X, Y: o.Y, Z: o.Z, Width: o.BbWidth(), Height: o.BbHeight(), EntityID: o.ID, Huntable: !o.Invulnerable && !o.PlayingDead(), Team: o.Team}
}

type nearestTargetGoal struct {
	m           *Mob
	unseen      int
	accept      func(t *tickView, p *Player) bool
	recheck     bool
	interval    int
	gate        func(t *tickView) bool
	refuse      func() bool
	followShare float64
	memory      int
}

func (g *nearestTargetGoal) CanStart(t *tickView) bool {
	interval := nearestScanInterval
	if g.interval != 0 {
		interval = g.interval
	}
	if g.refuse != nil && g.refuse() {
		return false
	}
	if g.m.TargetID != 0 || g.m.Rand.Intn(reducedTickDelay(interval)) != 0 {
		return false
	}
	p := g.m.nearestHuntable(t, g.accept, true)
	if p == nil || g.gate != nil && !g.gate(t) {
		return false
	}
	g.m.SetMetadataTargetID(p.EntityID)
	return true
}

func (g *nearestTargetGoal) Start(*tickView) { g.unseen = 0 }

func (g *nearestTargetGoal) ShouldContinue(t *tickView) bool {
	p := g.m.targetIn(t)
	if p == nil || g.m.alliedTo(p) || g.recheck && !g.accept(t, p) || !g.m.inFollowRange(p) || g.followShare != 0 && g.m.distanceToPlayer(p) > g.m.followRange()*g.followShare {
		return false
	}
	if g.m.seesTarget(t.w, p) {
		g.unseen = 0
		return true
	}
	g.unseen++
	return g.unseen <= reducedTickDelay(cmp.Or(g.memory, unseenMemoryTicks))
}

func (g *nearestTargetGoal) Tick(*tickView) {}

func (g *nearestTargetGoal) Stop(*tickView) {
	g.unseen = 0
	g.m.SetMetadataTargetID(0)
}

func (m *Mob) alliedTo(p *Player) bool { return m.Team != "" && m.Team == p.Team }

func (m *Mob) alliedToMob(o *Mob) bool { return m.Team != "" && m.Team == o.Team }

const nearestScanInterval = 10

const unseenMemoryTicks = 60

type hurtByGoal struct {
	m           *Mob
	alertOthers bool
	alertTo     func(*Mob) bool
	ignore      func(MobType) bool
	accept      func(*tickView, *Player) bool
	cub         bool
	sight       bool
	drop        func() bool
	brain       bool
}

func (g *hurtByGoal) CanStart(t *tickView) bool {
	if !g.brain && g.m.Retaliate != 0 && t.playerByID(g.m.Retaliate) != nil && t.w.BoolRule(world.RuleUniversalAnger) {
		g.m.Retaliate = 0
	}
	if g.m.Retaliate != 0 {
		return g.canHunt(t, g.m.Retaliate)
	}
	if g.m.alerted != 0 {
		if !g.canHunt(t, g.m.alerted) {
			g.m.SetMetadataTargetID(0)
			g.m.alerted = 0
			return false
		}
		return true
	}
	return false
}

func (g *hurtByGoal) canHunt(t *tickView, id int32) bool {
	p := g.m.targetByID(t, id)
	if p == nil || !p.Huntable || g.m.alliedTo(p) || g.m.IsOwnedBy(p.UUID) || g.accept != nil && !g.accept(t, p) {
		return false
	}
	if t.playerByID(id) != nil && !t.canAttackPlayer(p) {
		return false
	}
	if g.ignore != nil {
		if o := t.mobByID(id); o != nil && g.ignore(o.Type) {
			return false
		}
	}
	return true
}

func (g *hurtByGoal) Start(t *tickView) {
	attacker := g.m.Retaliate
	if attacker == 0 {
		attacker = g.m.alerted
	} else if g.alertOthers || g.cub && g.m.IsBaby() {
		g.alertNearby(t, attacker)
	}
	if g.cub && g.m.IsBaby() {
		g.m.SetMetadataTargetID(0)
		g.m.Retaliate = 0
		g.m.alerted = 0
		return
	}
	g.m.setTargetBy(attacker, TargetByHurt)
	g.m.Retaliate = 0
	g.m.alerted = 0
}

func (g *hurtByGoal) alertNearby(t *tickView, attacker int32) {
	for _, o := range t.others {
		if o == g.m || o.TargetID != 0 || !o.Alive() || !alertedBy(g.m.Type, o.Type) ||
			o.Tamable.Owner != g.m.Tamable.Owner {
			continue
		}
		if !alertReaches(g.m, o) || g.cub && o.IsBaby() || g.alertTo != nil && !g.alertTo(o) {
			continue
		}
		p := g.m.targetByID(t, attacker)
		if g.sight && (p == nil || !g.m.seesTarget(t.w, p)) || p != nil && o.alliedTo(p) {
			continue
		}
		o.setTargetBy(attacker, TargetByHurt)
		o.alerted = attacker
	}
}

func alertedBy(striker, other MobType) bool {
	if striker == other {
		return true
	}
	if other == TypeZombifiedPiglin {
		return false
	}
	return Family(striker) == striker && Family(other) == striker
}

const alertRangeY = 10.0

func alertReaches(m, o *Mob) bool {
	follow := m.followRange()
	return boxesOverlap(
		m.X+0.5, m.Y-alertRangeY, m.Z+0.5, 2*follow+1, 2*alertRangeY+1,
		o.X, o.Y, o.Z, o.BbWidth(), o.BbHeight())
}

func (g *hurtByGoal) ShouldContinue(t *tickView) bool {
	if g.drop != nil && g.drop() {
		return false
	}
	p := g.m.targetIn(t)
	return p != nil && !g.m.alliedTo(p) && g.m.inFollowRange(p) && (g.accept == nil || g.accept(t, p))
}

func (g *hurtByGoal) Tick(*tickView) {}

func (g *hurtByGoal) Stop(*tickView) { g.m.SetMetadataTargetID(0) }

func (m *Mob) nearestHuntable(t *tickView, accept func(*tickView, *Player) bool, mustSee bool) *Player {
	w, players := t.w, t.players
	var nearest *Player
	var best float64
	for i := range players {
		p := &players[i]
		if !t.canAttackPlayer(p) || m.alliedTo(p) {
			continue
		}
		if m.distanceToPlayer(p) > m.visibilityRange(p) {
			continue
		}
		if accept != nil && !accept(t, p) {
			continue
		}
		if mustSee && !m.seesTarget(w, p) {
			continue
		}
		rank := Dist2(p.X, p.Y, p.Z, m.X, m.Y+m.EyeHeight(), m.Z)
		if nearest == nil || rank < best {
			best, nearest = rank, p
		}
	}
	return nearest
}

const (
	sneakVisibility       = 0.8
	invisibilityShare     = 0.7
	invisibleCoverFloor   = float64(float32(0.1))
	minVisibilityDistance = 2.0
)

func (m *Mob) visibilityRange(p *Player) float64 {
	return max(m.followRange()*visibilityPercent(m, p), minVisibilityDistance)
}

func visibilityPercent(m *Mob, p *Player) float64 {
	percent := 1.0
	if p.Sneaking {
		percent *= sneakVisibility
	}
	if p.Invisible {
		percent *= invisibilityShare * max(armourCover(p.Worn), invisibleCoverFloor)
	}
	for slot := range p.Worn {
		stack := &p.Worn[slot]
		if stack.Empty() {
			continue
		}
		visibility, ok := registry.StackMobVisibility(*stack, m.Type.Name())
		if !ok {
			continue
		}
		equippable, ok := registry.StackEquippable(*stack)
		if ok && equippable.Slot == ArmorSlotNames[slot] {
			percent *= float64(visibility)
		}
	}
	return min(max(percent, 0), 10)
}

func armourCover(worn [4]protocol.ItemStack) float64 {
	wornCount := 0
	for i := range worn {
		if !worn[i].Empty() {
			wornCount++
		}
	}
	return float64(wornCount) / float64(len(worn))
}

func (m *Mob) inFollowRange(p *Player) bool {
	return m.distanceToPlayer(p) <= m.followRange()
}

func (m *Mob) distanceToPlayer(p *Player) float64 {
	return math.Sqrt(Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z))
}

func (m *Mob) followRange() float64 {
	if m.attrs != nil {
		return m.attrs.Value(registry.AttributeFollowRange)
	}
	return m.BaseFollowRange() * (1 + m.followSpawnBonus) * (1 + m.Zombie.FollowBonus)
}

func (m *Mob) BaseFollowRange() float64 {
	return m.defaultAttribute(registry.AttributeFollowRange)
}

func (m *Mob) attackDamage() float64 {
	if m.attrs != nil && m.attrs.Has(registry.AttributeAttackDamage) {
		return m.attrs.Value(registry.AttributeAttackDamage)
	}
	base := m.defaultAttribute(registry.AttributeAttackDamage)
	if m.KillerBunny() {
		base += rabbitEvilAttack
	}
	return m.effectAttackDamage(rules.ApproximateAttributeWith(m.MainHand, registry.AttributeAttackDamage, "mainhand", base))
}

func (m *Mob) BlowEnchantments(victimType int32, damage float64, bind func(*rules.EnchContext)) (dealt, knockback float64) {
	if m.Type == TypeIronGolem && len(m.MainHand.Enchantments) == 0 {
		return damage, 0
	}
	base := m.defaultAttribute(registry.AttributeAttackKnockback)
	if m.attrs != nil {
		base = m.attrs.Value(registry.AttributeAttackKnockback)
	}
	if len(m.MainHand.Enchantments) == 0 {
		return damage, rules.AttackKnockback(base, false)
	}
	self := m.TypeID()
	ctx := rules.EnchContext{
		DamageType: rules.DamageTypeMobAttack, Direct: true,
		Victim: victimType, Attacker: self, DirectAttacker: self,
	}
	if bind != nil {
		bind(&ctx)
	}
	if m.Type == TypeIronGolem {
		return damage, 0
	}
	dealt = rules.EnchantedDamage(m.MainHand, &ctx, damage)
	knockback = rules.AttackKnockback(rules.EnchantedKnockback(m.MainHand, &ctx, base), false)
	return dealt, knockback
}

func (m *Mob) seesPlayer(w World, x, y, z float64) bool {
	return m.seesPoint(w, x, y+playerEyeHeight, z)
}

func (m *Mob) seesTarget(w World, p *Player) bool {
	return m.seesPoint(w, p.X, p.Y+p.eyeHeight(), p.Z)
}

func (m *Mob) seesPoint(w World, x, y, z float64) bool {
	if m.ravager.stun > 0 || m.ravager.roar > 0 {
		return false
	}
	return rayClear(w, m.X, m.Y+m.EyeHeight(), m.Z, x, y, z)
}

type meleeAttackGoal struct {
	m                                           *Mob
	climb                                       bool
	pace                                        float64
	followUnseen                                bool
	interval                                    int
	brain                                       bool
	refuse                                      func() bool
	swingStatus                                 int32
	swingSound                                  registry.Sound
	swingVolume                                 float32
	swingPitch                                  func() float32
	modifySwing                                 func(*MobEvent)
	holdSwing                                   func() bool
	onSwing                                     func()
	polar                                       bool
	ticksUntilAttack                            int
	raiseArmTicks                               int
	ticksUntilNextPathRecalculation             int
	window                                      canUseWindow
	pendingPath                                 []Waypoint
	pendingEnd                                  Waypoint
	pathedTargetX, pathedTargetY, pathedTargetZ float64
}

func (g *meleeAttackGoal) speed() float64 {
	if g.pace != 0 {
		return g.pace
	}
	return meleePace
}

const raiseArmsAfter = 5

func (g *meleeAttackGoal) CanStart(t *tickView) bool {
	if g.refuse != nil && g.refuse() {
		return false
	}
	return g.canUse(t, g.m.targetIn(t))
}

func (g *meleeAttackGoal) canUse(t *tickView, p *Player) bool {
	if !g.window.open(g.m.Age) {
		return false
	}
	if p == nil {
		return false
	}
	g.pendingPath, g.pendingEnd = nil, Waypoint{}
	if path, end, ok := g.m.createPath(t.w, p.X, p.Y, p.Z); ok {
		g.pendingPath, g.pendingEnd = path, end
		return true
	}
	return g.m.inMeleeReach(p)
}

func (g *meleeAttackGoal) Start(*tickView) {
	g.m.SetMetadataAggressive(true)
	g.raiseArmTicks = 0
	g.ticksUntilNextPathRecalculation = 0
	g.ticksUntilAttack = 0
	g.m.moveTo(g.pendingPath, g.pendingEnd, g.speed())
}

func (g *meleeAttackGoal) ShouldContinue(t *tickView) bool {
	if g.m.targetIn(t) == nil || g.refuse != nil && g.refuse() {
		return false
	}
	return g.followUnseen || g.brain || !g.m.navDone()
}

func (g *meleeAttackGoal) planTo(t *tickView, p *Player) {
	g.pathedTargetX, g.pathedTargetY, g.pathedTargetZ = p.X, p.Y, p.Z
	g.ticksUntilNextPathRecalculation = recalcBase + g.m.Rand.Intn(recalcVary)
	if d := Dist2(g.m.X, g.m.Y, g.m.Z, p.X, p.Y, p.Z); d > recalcFar*recalcFar {
		g.ticksUntilNextPathRecalculation += 10
	} else if d > recalcMid*recalcMid {
		g.ticksUntilNextPathRecalculation += 5
	}
	reach := int32(navReach)
	if g.climb {
		reach = 0
	}
	if !g.m.seekTo(t.w, p.X, p.Y, p.Z, g.speed(), reach) {
		g.ticksUntilNextPathRecalculation += recalcNoWay
	}
}

func (g *meleeAttackGoal) Tick(t *tickView) {
	p := g.m.targetIn(t)
	if p == nil {
		return
	}
	dx, dz := p.X-g.m.X, p.Z-g.m.Z
	g.m.HeadYaw = turnToward(g.m.HeadYaw, float32(yawToward(dx, dz)), headTurnSpeed)
	g.m.Pitch = turnToward(g.m.Pitch,
		float32(pitchToward(dx, p.Y+p.eyeHeight()-(g.m.Y+g.m.EyeHeight()), dz)), headTurnSpeed)
	g.ticksUntilNextPathRecalculation = max(g.ticksUntilNextPathRecalculation-1, 0)
	if g.ticksUntilNextPathRecalculation <= 0 &&
		(g.followUnseen || g.m.seesTarget(t.w, p)) &&
		(Dist2(g.pathedTargetX, g.pathedTargetY, g.pathedTargetZ, p.X, p.Y, p.Z) >= 1.0 ||
			g.m.Rand.Float64() < recalcUnmoved) {
		g.planTo(t, p)
	}

	if g.ticksUntilAttack > 0 {
		g.ticksUntilAttack--
	}
	if g.polar {
		g.polarSwing(t, p)
		return
	}
	if g.ticksUntilAttack == 0 && (g.holdSwing == nil || !g.holdSwing()) && g.m.inMeleeReach(p) && g.m.seesTarget(t.w, p) {
		g.ticksUntilAttack = attackInterval
		if g.interval != 0 {
			g.ticksUntilAttack = g.interval
		}
		ev := MobEvent{Mob: g.m, Kind: MobAttackedPlayer, Damage: g.m.attackDamage(), Player: *p}
		if g.modifySwing != nil {
			g.modifySwing(&ev)
		}
		if g.m.hoglinKind() {
			g.ticksUntilAttack = g.m.hoglinInterval()
			g.m.hoglinBlow(&ev)
			g.m.hoglinOnHit(t, p.EntityID)
		}
		t.events = append(t.events, ev)
		if g.swingStatus != 0 {
			t.events = append(t.events, MobEvent{Mob: g.m, Kind: MobStatus, Status: g.swingStatus})
		}
		if g.swingSound != registry.SoundNone {
			volume, pitch := g.swingVolume, float32(1)
			if volume == 0 {
				volume = 1
			}
			if g.swingPitch != nil {
				pitch = g.swingPitch()
			}
			t.events = append(t.events, MobEvent{Mob: g.m, Kind: MobSounded, SoundID: g.swingSound, Volume: volume, Pitch: pitch})
		}
		if g.onSwing != nil {
			g.onSwing()
		}
	}
	g.raiseArmTicks++
	if !g.m.is(TypeZombie) {
		return
	}
	g.m.SetMetadataAggressive(g.raiseArmTicks >= raiseArmsAfter && g.ticksUntilAttack < attackInterval/2)
}

func (g *meleeAttackGoal) Stop(*tickView) {
	g.m.SetMetadataAggressive(false)
	g.m.SetMetadataStanding(false)
	g.m.stopSeeking()
}

const attackInterval = 20

const canUseCheckInterval = 20

type canUseWindow struct {
	last    int
	checked bool
}

func (w *canUseWindow) open(age int) bool {
	if w.checked && age-w.last < canUseCheckInterval {
		return false
	}
	w.checked, w.last = true, age
	return true
}

const (
	recalcBase    = 4
	recalcVary    = 7
	recalcMid     = 16
	recalcFar     = 32
	recalcNoWay   = 15
	recalcUnmoved = 0.05
)

const meleePace = 1.0

const ravagerAttackInset = 0.05

const skeletonMeleePace = 1.2

func (m *Mob) inMeleeReach(p *Player) bool {
	w, h, _ := p.box()
	if m.Y >= p.Y+h || p.Y >= m.Y+m.BbHeight() {
		return false
	}
	maxReach, minReach := defaultAttackReach, 0.0
	if r, ok := rules.StackAttackRange(m.MainHand); ok {
		maxReach, minReach = float64(r.MaxReach*r.MobFactor), float64(r.MinReach*r.MobFactor)
	}
	inset := 0.0
	if m.Type == TypeRavager {
		inset = ravagerAttackInset
	}
	half := m.BbWidth()/2 - inset
	minX, maxX, minZ, maxZ := m.X-half, m.X+half, m.Z-half, m.Z+half
	if mx, mz, mh := m.mountExtent(); mh > 0 {
		minX, maxX = math.Min(minX, mx-mh), math.Max(maxX, mx+mh)
		minZ, maxZ = math.Min(minZ, mz-mh), math.Max(maxZ, mz+mh)
	}
	within := func(reach float64) bool {
		reach += w / 2
		return p.X > minX-reach && p.X < maxX+reach && p.Z > minZ-reach && p.Z < maxZ+reach
	}
	return within(maxReach) && (minReach <= 0 || !within(minReach))
}

func (m *Mob) mountExtent() (x, z, half float64) {
	if v := m.Vehicle; v != nil {
		return v.X, v.Z, v.BbWidth() / 2
	}
	if m.RidesVehicle {
		return m.MountX, m.MountZ, m.MountHalf
	}
	return 0, 0, 0
}

var defaultAttackReach = math.Sqrt(float64(float32(2.04))) - float64(float32(0.6))

const (
	playerWidth  = 0.6
	playerHeight = 1.8
)

func (m *Mob) burnStep(w World, scan *contactScan, events []MobEvent) []MobEvent {
	if !w.MonstersBurn(m.X, m.Y, m.Z) {
		return events
	}
	pos := m.cell()
	x, y, z := pos.X, int32(math.Floor(m.Y+m.EyeHeight())), pos.Z
	brightness := lightMagicValue(w.MaxLocalRawLightAt(x, y, z))
	if brightness <= 0.5 || float32(m.Rand.Float64())*30 >= (brightness-0.4)*2 {
		return events
	}
	if m.InWater() || m.inRain(w) || m.wasInPowderSnow ||
		(m.touches(w, scan, contactPowderSnow) && m.inPowderSnow(w)) || !canSeeSkyAt(w, x, y, z) {
		return events
	}
	slot, brokeKind := protocol.EquipHead, MobArmourBroke
	if m.Type == TypeZombieHorse || m.Type == TypeZombieNautilus {
		slot, brokeKind = 6, MobBodyBroke
	}
	if stack := m.EquipmentSlot(slot); !stack.Empty() {
		amount := int32(m.Rand.Intn(2))
		worn, broke := rules.Wear(stack, rules.ProcessDurabilityChange(stack, amount, m.Rand))
		if broke {
			m.SetEquipment(slot, protocol.ItemStack{})
			events = append(events, MobEvent{Mob: m, Kind: brokeKind})
		} else {
			m.SetEquipment(slot, worn)
		}
		return events
	}
	m.IgniteForTicks(burnSeconds * 20)
	return events
}

const burnSeconds = 8

func (m *Mob) removeWhenFarAway() bool {
	if m.Type == TypeWarden {
		return false
	}
	if m.Type == TypeShulker {
		return false
	}
	if m.Type == TypeZombieVillager {
		return !m.Curing() && m.VillagerXp == 0
	}
	if m.Type == TypeTadpole {
		return false
	}
	if m.IsFish() || m.Type == TypeAxolotl {
		return !m.FromBucket && !m.Named
	}
	return IsNautilus(m.Type) || m.kind().hostile || m.kind().water || m.kind().ambient || m.ChickenJockey || m.felineDespawns()
}

func (m *Mob) despawnDistance() float64 {
	if m.IsFish() {
		return fishDespawnDistance
	}
	return monsterDespawnDistance
}

func (m *Mob) requiresCustomPersistence() bool {
	return m.Type == TypeTadpole || IsNautilus(m.Type) && m.Tamable.Tame || m.RidesVehicle || m.LeashHolderID != 0 || m.CarriedBlock() != 0 || m.SulfurCubeFilled() || (m.IsFish() || m.Type == TypeSulfurCube || m.Type == TypeAxolotl) && m.FromBucket || m.InRaid
}

func (m *Mob) CountsForSpawnCap() bool {
	return !m.Persistence && !m.requiresCustomPersistence()
}

func (m *Mob) despawnStep(w World, players []Player) bool {
	if m.goneInPeaceful() && w.Difficulty() == rules.DifficultyPeaceful {
		return true
	}
	if m.Type == TypeEndermite && !m.Persistence {
		m.Life++
		if m.Life >= endermiteMaxLife {
			return true
		}
	}
	if m.Type == TypeWither {
		m.NoActionTicks = 0
		return false
	}
	var nearest *Player
	best := math.MaxFloat64
	for i := range players {
		p := &players[i]
		if p.Spectator {
			continue
		}
		if d := Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z); d < best {
			best = d
			nearest = p
		}
	}
	if nearest == nil {
		return false
	}
	leaves := !m.Persistence && !m.requiresCustomPersistence() && m.removeWhenFarAway()
	if isRaiderType(m.Type) && m.Patrolling && best <= 16384 {
		leaves = false
	}
	if d := m.despawnDistance(); leaves && best > d*d {
		return true
	}
	if best < monsterNoDespawnDistance*monsterNoDespawnDistance {
		m.NoActionTicks = 0
		return false
	}
	return leaves && m.NoActionTicks > despawnNoActionTicks && m.Rand.Intn(despawnDie) == 0
}

func (m *Mob) idleStep(w World) {
	if !m.NoAI {
		m.NoActionTicks++
	}
	if !m.monsterClass() || m.isCube() {
		return
	}
	if IsIllagerType(m.Type) {
		m.NoActionTicks += 2
		return
	}
	g := lightMagicValue(w.MaxLocalRawLightAt(m.cell().X, int32(math.Floor(m.Y+m.EyeHeight())), m.cell().Z))
	if magic := g + w.AmbientLight()*(1-g); magic > 0.5 {
		m.NoActionTicks += 2
	}
}

const (
	endermiteMaxLife         = 2400
	monsterDespawnDistance   = 128
	fishDespawnDistance      = 64
	monsterNoDespawnDistance = 32
	despawnNoActionTicks     = 600
	despawnDie               = 800
)
