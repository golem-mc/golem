package entity

import (
	"math"
	"slices"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type Tamable struct {
	Tame         bool
	Owner        uuid.UUID
	OrderedToSit bool
	SittingPose  bool
}

const (
	tamedWolfHealth     = 40
	tameOdds            = 3
	teleportOwnerDistSq = 144
	followStartDistance = 10.0
	followStopDistance  = 2.0
	followPace          = 1.0
	ownerFollowReplan   = 10
)

const (
	wolfPrioritySit         = 2
	wolfPriorityFollowOwner = 6
	wolfPriorityOwnerHurtBy = 1
	wolfPriorityOwnerHurt   = 2
)

func (m *Mob) TryToTame(owner uuid.UUID) bool {
	if !m.RollTame() {
		return false
	}
	m.TameTo(owner)
	return true
}

func (m *Mob) RollTame() bool { return m.Rand.Intn(tameOdds) == 0 }

func (m *Mob) TameTo(owner uuid.UUID) {
	t := &m.Tamable
	m.SetMetadataTamableTame(true)
	m.SetMetadataTamableOwner(owner)
	if m.Type == TypeWolf {
		m.MaxHealth = tamedWolfHealth
		m.SetMetadataHealth(tamedWolfHealth)
		m.syncMaxHealth()
	}
	m.stopSeeking()
	m.SetMetadataTargetID(0)
	t.OrderedToSit = true
}

func (m *Mob) ToggleSit() {
	m.Tamable.OrderedToSit = !m.Tamable.OrderedToSit
	m.jump = false
	m.stopSeeking()
	m.SetMetadataTargetID(0)
}

func (m *Mob) IsOwnedBy(owner uuid.UUID) bool {
	return m.Tamable.Tame && m.Tamable.Owner != uuid.Nil && m.Tamable.Owner == owner
}

func (m *Mob) CreditOwner() uuid.UUID {
	if m.Type != TypeWolf || !m.Tamable.Tame {
		return uuid.Nil
	}
	return m.Tamable.Owner
}

func (m *Mob) ownerIn(t *tickView) *Player {
	if !m.Tamable.Tame || m.Tamable.Owner == uuid.Nil {
		return nil
	}
	for i := range t.players {
		if t.players[i].UUID == m.Tamable.Owner {
			return &t.players[i]
		}
	}
	return nil
}

func (m *Mob) unableToMoveToOwner(owner *Player) bool {
	return m.Tamable.OrderedToSit || m.RidesVehicle || m.LeashHolderID != 0 || owner.Spectator
}

type sitGoal struct{ m *Mob }

func (g *sitGoal) Priority() int    { return wolfPrioritySit }
func (g *sitGoal) Flags() GoalFlags { return GoalMove | GoalJump }

func (g *sitGoal) CanStart(t *tickView) bool {
	m := g.m
	ordered := m.Tamable.OrderedToSit
	if !ordered && !m.Tamable.Tame {
		return false
	}
	if m.InWater() || !m.OnGround {
		return false
	}
	owner := m.ownerIn(t)
	if owner == nil {
		return true
	}
	if m.distanceToPlayer(owner) < followTeleportDist && owner.HurtBy != 0 {
		return false
	}
	return ordered
}

const followTeleportDist = 12.0

func (g *sitGoal) Start(*tickView) {
	g.m.stopSeeking()
	g.m.SetMetadataTamableSittingPose(true)
}

func (g *sitGoal) ShouldContinue(*tickView) bool { return g.m.Tamable.OrderedToSit }
func (g *sitGoal) Tick(*tickView)                {}
func (g *sitGoal) Stop(*tickView)                { g.m.SetMetadataTamableSittingPose(false) }
func (g *sitGoal) RequiresEveryTick() bool       { return false }

type followOwnerGoal struct {
	m        *Mob
	recalc   int
	stop     float64
	start    float64
	priority int
}

func (g *followOwnerGoal) stopDistance() float64 {
	if g.stop != 0 {
		return g.stop
	}
	return followStopDistance
}

func (g *followOwnerGoal) Priority() int {
	if g.priority != 0 {
		return g.priority
	}
	return wolfPriorityFollowOwner
}
func (g *followOwnerGoal) Flags() GoalFlags { return GoalMove | GoalLook }

func (g *followOwnerGoal) CanStart(t *tickView) bool {
	owner := g.m.ownerIn(t)
	if owner == nil || g.m.unableToMoveToOwner(owner) {
		return false
	}
	start := followStartDistance
	if g.start != 0 {
		start = g.start
	}
	return Dist2(g.m.X, g.m.Y, g.m.Z, owner.X, owner.Y, owner.Z) >= start*start
}

func (g *followOwnerGoal) Start(*tickView) { g.recalc, g.m.nav.waterFree = 0, true }

func (g *followOwnerGoal) ShouldContinue(t *tickView) bool {
	owner := g.m.ownerIn(t)
	if owner == nil || len(g.m.navOf().nav.path) == 0 || g.m.unableToMoveToOwner(owner) {
		return false
	}
	return Dist2(g.m.X, g.m.Y, g.m.Z, owner.X, owner.Y, owner.Z) > g.stopDistance()*g.stopDistance()
}

func (g *followOwnerGoal) Tick(t *tickView) {
	owner := g.m.ownerIn(t)
	if owner == nil {
		return
	}
	far := Dist2(g.m.X, g.m.Y, g.m.Z, owner.X, owner.Y, owner.Z) >= teleportOwnerDistSq
	if !far {
		dx, dz := owner.X-g.m.X, owner.Z-g.m.Z
		g.m.HeadYaw = float32(yawToward(dx, dz))
		g.m.Pitch = float32(pitchToward(dx, owner.Y+owner.eyeHeight()-(g.m.Y+g.m.height()*0.85), dz))
	}
	if g.recalc--; g.recalc > 0 {
		return
	}
	g.recalc = reducedTickDelay(ownerFollowReplan)
	if far {
		g.m.teleportAround(t.w, owner)
		return
	}
	g.m.seekTo(t.w, owner.X, owner.Y, owner.Z, followPace, navReach)
}

func (g *followOwnerGoal) Stop(*tickView) {
	g.m.nav.waterFree = false
	g.m.stopSeeking()
}
func (g *followOwnerGoal) RequiresEveryTick() bool { return false }

func (m *Mob) teleportAround(w World, owner *Player) {
	ox, oy, oz := int32(math.Floor(owner.X)), int32(math.Floor(owner.Y)), int32(math.Floor(owner.Z))
	foot := footprintOf(m.width(), m.height())
	for range 10 {
		xd := m.Rand.Intn(7) - 3
		zd := m.Rand.Intn(7) - 3
		if xd > -2 && xd < 2 && zd > -2 && zd < 2 {
			continue
		}
		yd := m.Rand.Intn(3) - 1
		x, y, z := ox+int32(xd), oy+int32(yd), oz+int32(zd)
		if !walkableAt(w, foot, x, y, z) || !safeToTeleportTo(w, x, y, z) {
			continue
		}
		m.SetPos(float64(x)+0.5, float64(y), float64(z)+0.5)
		m.stopSeeking()
		return
	}
}

type ownerTargetGoal struct {
	m          *Mob
	priority   int
	byAttacker bool
	stamp      int
	target     int32
}

func (g *ownerTargetGoal) Priority() int    { return g.priority }
func (g *ownerTargetGoal) Flags() GoalFlags { return GoalTarget }

func (g *ownerTargetGoal) blow(owner *Player) (int32, int) {
	if g.byAttacker {
		if owner.HurtNoWolfRetaliation {
			return 0, 0
		}
		return owner.HurtBy, owner.HurtByStamp
	}
	return owner.HurtMob, owner.HurtMobStamp
}

func (g *ownerTargetGoal) CanStart(t *tickView) bool {
	m := g.m
	if !m.Tamable.Tame || m.Tamable.OrderedToSit {
		return false
	}
	owner := m.ownerIn(t)
	if owner == nil {
		return false
	}
	id, stamp := g.blow(owner)
	if stamp == g.stamp || id == 0 || !g.canAttack(t, id, owner) {
		return false
	}
	g.target = id
	return true
}

func (g *ownerTargetGoal) canAttack(t *tickView, id int32, owner *Player) bool {
	m := g.m
	target := m.targetByID(t, id)
	if id == owner.EntityID || target == nil || !target.Huntable || target.Spectator || m.alliedTo(target) {
		return false
	}
	if mob := t.mobByID(id); mob != nil {
		if !m.wantsToAttackMob(mob, owner) {
			return false
		}
	} else if t.w.Difficulty() == rules.DifficultyPeaceful || !t.w.BoolRule(world.RulePvp) {
		return false
	}
	return m.seesTarget(t.w, target)
}

func (m *Mob) wantsToAttackMob(o *Mob, owner *Player) bool {
	switch o.Type {
	case TypeCreeper, TypeGhast:
		return false
	case TypeWolf:
		return !o.Tamable.Tame || o.Tamable.Owner != owner.UUID
	case TypeCat, TypeParrot, TypeNautilus, TypeZombieNautilus:
		return !o.Tamable.Tame
	}
	if IsEquine(o.Type) {
		return !o.Horse.Tame
	}
	return true
}

func (g *ownerTargetGoal) Start(t *tickView) {
	why := TargetByOwnerAttack
	if g.byAttacker {
		why = TargetByOwnerHurt
	}
	g.m.setTargetBy(g.target, why)
	if owner := g.m.ownerIn(t); owner != nil {
		_, g.stamp = g.blow(owner)
	}
}

func (g *ownerTargetGoal) ShouldContinue(t *tickView) bool {
	p := g.m.targetIn(t)
	return p != nil && g.m.inFollowRange(p) && !g.m.IsOwnedBy(p.UUID)
}

func (g *ownerTargetGoal) Tick(*tickView)          {}
func (g *ownerTargetGoal) Stop(*tickView)          { g.m.SetMetadataTargetID(0) }
func (g *ownerTargetGoal) RequiresEveryTick() bool { return false }

func safeToTeleportTo(w World, x, y, z int32) bool {
	if leavesAt(w, x, y-1, z) || positionPathType(w, x, y, z) != pathClear {
		return false
	}
	if hazardousFloor(w.BlockAt(x, y-1, z)) || hazardInFeet(w.BlockAt(x, y, z)) {
		return false
	}
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			for dz := int32(-1); dz <= 1; dz++ {
				if dx == 0 && dz == 0 {
					continue
				}
				if hazardInFeet(w.BlockAt(x+dx, y+dy, z+dz)) {
					return false
				}
			}
		}
	}
	return true
}

func hazardInFeet(state uint16) bool {
	return rules.IsWater(state) || rules.IsLava(state) || rules.IsFire(state) ||
		rules.IsCactus(state) || rules.IsSweetBerryBush(state) || rules.IsWitherRose(state)
}

func hazardousFloor(state uint16) bool {
	return isTrapdoorPathType(state) || rules.IsPowderSnow(state) ||
		rules.IsHoneyBlock(state) || hazardInFeet(state)
}

func leavesAt(w World, x, y, z int32) bool {
	return registry.BlockOf(w.BlockAt(x, y, z)).InTag(leavesBlocks)
}

func (m *Mob) feedHeal(stack protocol.ItemStack, factor, fallback float64) {
	amount := fallback
	if food, ok := registry.StackFood(stack); ok {
		amount = factor * float64(food.Nutrition)
	}
	m.heal(amount)
}

func (m *Mob) TeamWithOwner(team string, lookup func(uuid.UUID) (*Mob, string)) string {
	if team != "" || !m.Tamable.Tame {
		return team
	}
	seen := []*Mob{m}
	owner := m.Tamable.Owner
	for owner != uuid.Nil {
		var next *Mob
		next, team = lookup(owner)
		if next == nil {
			return team
		}
		if slices.Contains(seen, next) {
			return ""
		}
		seen = append(seen, next)
		switch {
		case next.Type == TypeWolf || next.Type == TypeCat || next.Type == TypeParrot || IsNautilus(next.Type):
			owner = next.Tamable.Owner
		case IsEquine(next.Type):
			owner = next.Horse.Owner
		default:
			return team
		}
	}
	return ""
}
