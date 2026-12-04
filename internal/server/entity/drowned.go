package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func drownedGoals(m *Mob) []Goal {
	return withZombieTargets(m, []Goal{
		&drownedGoToWaterGoal{m: m},
		newZombieBreakDoorGoal(m),
		&hurtByGoal{m: m, priority: priorityHurtBy, alertOthers: true, ignore: func(k MobType) bool { return k == TypeDrowned }},
		&nearestTargetGoal{m: m, priority: priorityNearest, accept: drownedOkTarget(m)},
		&drownedTridentGoal{witchAttackGoal{m: m}},
		&drownedAttackGoal{meleeAttackGoal{m: m, priority: 2}},
		newZombieAttackTurtleEggGoal(m),
		newDrownedBeachGoal(m),
		&drownedSwimUpGoal{m: m},
		&randomStroll{m: m, priority: hostileStroll, pick: func(t *tickView) (Waypoint, bool) { return plainStrollPos(t.w, m) }},
		&lookAtPlayer{m: m, priority: hostileLookAt},
		&randomLookAround{m: m, priority: hostileLookAround},
	},
		&mobTargetGoal{m: m, priority: 3, fromPrey: true, victim: TypeAxolotl, victimOnly: true})
}

func drownedOkTarget(m *Mob) func(*tickView, *Player) bool {
	return func(t *tickView, p *Player) bool {
		return !t.w.BrightOutside() || playerInWater(t.w, p)
	}
}

type drownedAttackGoal struct {
	meleeAttackGoal
}

func (g *drownedAttackGoal) CanStart(t *tickView) bool {
	p := g.m.targetIn(t)
	if !g.canUse(t, p) {
		return false
	}
	return p != nil && drownedOkTarget(g.m)(t, p)
}

func (g *drownedAttackGoal) ShouldContinue(t *tickView) bool {
	p := g.m.targetIn(t)
	if p == nil || !drownedOkTarget(g.m)(t, p) {
		return false
	}
	return g.m.InWater() && g.m.targetInWater(t) || g.meleeAttackGoal.ShouldContinue(t)
}

func playerInWater(w World, p *Player) bool {
	pw, ph, _ := p.box()
	for x := int32(math.Floor(p.X - pw/2)); x <= int32(math.Floor(p.X+pw/2)); x++ {
		for y := int32(math.Floor(p.Y)); y <= int32(math.Floor(p.Y+ph)); y++ {
			for z := int32(math.Floor(p.Z - pw/2)); z <= int32(math.Floor(p.Z+pw/2)); z++ {
				if rules.IsWater(w.BlockAt(x, y, z)) {
					return true
				}
			}
		}
	}
	return false
}

func (m *Mob) wantsToSwim(t *tickView) bool {
	return m.searchingForLand || m.targetInWater(t)
}

func (m *Mob) targetInWater(t *tickView) bool {
	p := m.targetIn(t)
	return p != nil && playerInWater(t.w, p)
}

func (m *Mob) drownedMoveStep(t *tickView) {
	m.SetMetadataSwimming(m.waterFluid.eyesIn && m.wantsToSwim(t))
	if !m.InWater() || !m.wantsToSwim(t) {
		if !m.OnGround {
			m.VY -= 0.008
		}
		return
	}
	p := m.targetIn(t)
	if p != nil && p.Y > m.Y || m.searchingForLand {
		m.VY += 0.002
	}
	var dx, dy, dz float64
	switch {
	case m.nav.swim && len(m.nav.path) > 0:
		dx, dy, dz = m.nav.flyX-m.X, m.nav.flyY-m.Y, m.nav.flyZ-m.Z
	case m.targetInWater(t):
		dx, dy, dz = p.X-m.X, p.Y-m.Y, p.Z-m.Z
	default:
		m.swimSpeed = 0
		m.walk.speed = 0
		return
	}
	d := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if d < 1e-7 {
		m.swimSpeed = 0
		return
	}
	dy /= d
	m.Yaw = turnToward(m.Yaw, float32(yawToward(dx, dz)), 90)
	m.swimSpeed += (m.pace()*meleePace - m.swimSpeed) * 0.125
	m.VX += m.swimSpeed * dx * 0.005
	m.VY += m.swimSpeed * dy * 0.1
	m.VZ += m.swimSpeed * dz * 0.005
	m.walk.speed = 0
}

func (m *Mob) drownedSwimTravel(w World, scan *contactScan) {
	yaw := float64(m.Yaw) * math.Pi / 180
	m.VX += -math.Sin(yaw) * 0.01 * m.swimSpeed
	m.VZ += math.Cos(yaw) * 0.01 * m.swimSpeed
	m.move(w, scan, m.VX, m.VY, m.VZ)
	m.VX *= 0.9
	m.VY *= 0.9
	m.VZ *= 0.9
}

const drownedSeaLevel = 63

func drownedSpawnOk(w SpawnWorld, rng Dice, x, y, z int32) bool {
	if !rules.IsWater(w.BlockAt(x, y, z)) || blockExtent(w.BlockAt(x, y+1, z)) == 1 {
		return false
	}
	if !rules.IsWater(w.BlockAt(x, y-1, z)) {
		return false
	}
	if w.Difficulty() == rules.DifficultyPeaceful || !isDarkEnoughToSpawn(w, x, y, z, rng) {
		return false
	}
	if w.Biome(x, y, z).InTag(registry.BiomeTagIDMoreFrequentDrownedSpawns) {
		return rng.NextIntN(15) == 0
	}
	return rng.NextIntN(40) == 0 && y < drownedSeaLevel-5
}

const (
	drownInWaterTicks   = 600
	drownConversionTime = 300
)

func (m *Mob) convertsInWater() bool {
	return m.Type == TypeZombie || m.Type == TypeHusk
}

func (m *Mob) waterConversionStep() MobType {
	if !m.convertsInWater() || m.NoAI || !m.Alive() {
		return NoMobType
	}
	if !m.waterFluid.eyesIn {
		m.InWaterTime = -1
		m.SetMetadataDrownedConverting(false)
		return NoMobType
	}
	if m.DrownedConverting {
		m.DrownedConversionTime--
		if m.DrownedConversionTime >= 0 {
			return NoMobType
		}
		if m.Type == TypeHusk {
			return TypeZombie
		}
		return TypeDrowned
	}
	m.InWaterTime++
	if m.InWaterTime >= drownInWaterTicks {
		m.SetMetadataDrownedConverting(true)
		m.DrownedConversionTime = drownConversionTime
	}
	return NoMobType
}

func (m *Mob) ConvertedFrom(old *Mob, keepEquipment bool) {
	m.SetPos(old.X, old.Y, old.Z)
	m.VX, m.VY, m.VZ = old.VX, old.VY, old.VZ
	m.Yaw, m.Pitch, m.HeadYaw = old.Yaw, old.Pitch, old.HeadYaw
	m.OnGround, m.FallDistance = old.OnGround, old.FallDistance
	if m.Type == TypeZoglin {
		m.SetBaby(old.IsBaby())
	} else {
		m.SetMetadataBabyAge(old.BabyAge)
	}
	if Ageable(old.Type) && Ageable(m.Type) {
		m.forcedAge, m.forcedAgeTimer = old.forcedAge, old.forcedAgeTimer
	}
	if keepEquipment {
		for slot := range m.DropChances {
			if item := old.EquipmentSlot(slot); !item.Empty() {
				m.SetEquipment(slot, item)
				m.DropChances[slot] = old.DropChances[slot]
			}
		}
		if !old.Body.Empty() {
			m.SetEquipment(protocol.EquipBody, old.Body)
			m.BodyDropChance = old.BodyDropChance
		}
		if saddle := old.SaddleSlot(); !saddle.Empty() {
			m.SetEquipment(protocol.EquipSaddle, saddle)
			m.SaddleDropChance = old.SaddleDropChance
		}
	}
	if old.is(TypeZombie) && m.is(TypeZombie) && old.CanBreakDoors {
		m.CanBreakDoors = true
	}
	m.playerMemoryTicks = old.playerMemoryTicks
	m.playerCreditID = old.playerCreditID
	m.waterFluid, m.lavaFluid = old.waterFluid, old.lavaFluid
}

type drownedGoToWaterGoal struct {
	m      *Mob
	wanted Waypoint
}

func (g *drownedGoToWaterGoal) Priority() int    { return 1 }
func (g *drownedGoToWaterGoal) Flags() GoalFlags { return GoalMove }

func (g *drownedGoToWaterGoal) CanStart(t *tickView) bool {
	if !t.w.BrightOutside() || g.m.InWater() {
		return false
	}
	from := g.m.cell()
	for range 10 {
		c := Waypoint{from.X + int32(g.m.Rand.Intn(20)-10), from.Y + int32(2-g.m.Rand.Intn(8)), from.Z + int32(g.m.Rand.Intn(20)-10)}
		if rules.IsWaterBlock(t.w.BlockAt(c.X, c.Y, c.Z)) {
			g.wanted = c
			return true
		}
	}
	return false
}

func (g *drownedGoToWaterGoal) Start(t *tickView) {
	g.m.seekTo(t.w, float64(g.wanted.X)+0.5, float64(g.wanted.Y), float64(g.wanted.Z)+0.5, 1.0, navReach)
}

func (g *drownedGoToWaterGoal) ShouldContinue(*tickView) bool { return !g.m.navDone() }
func (g *drownedGoToWaterGoal) Tick(*tickView)                {}
func (g *drownedGoToWaterGoal) Stop(*tickView)                {}
func (g *drownedGoToWaterGoal) RequiresEveryTick() bool       { return false }

type drownedSwimUpGoal struct {
	m     *Mob
	stuck bool
}

func (g *drownedSwimUpGoal) Priority() int    { return 6 }
func (g *drownedSwimUpGoal) Flags() GoalFlags { return 0 }

func (g *drownedSwimUpGoal) CanStart(t *tickView) bool {
	return !t.w.BrightOutside() && g.m.InWater() && g.m.Y < float64(t.w.SeaLevel()-2)
}

func (g *drownedSwimUpGoal) Start(*tickView) { g.m.searchingForLand, g.stuck = true, false }
func (g *drownedSwimUpGoal) Stop(*tickView)  { g.m.searchingForLand = false }

func (g *drownedSwimUpGoal) ShouldContinue(t *tickView) bool { return g.CanStart(t) && !g.stuck }

func (g *drownedSwimUpGoal) Tick(t *tickView) {
	m := g.m
	sea := float64(t.w.SeaLevel() - 1)
	if m.Y >= sea || !m.navDone() && !g.closeToNextPos() {
		return
	}
	cell, ok := posTowardsWhere(t.w, m, 4, 8, [2]float64{m.X, m.Z}, math.Pi/2, func(c Waypoint) bool {
		state := t.w.BlockAt(c.X, c.Y, c.Z)
		return !registry.IsSolidRender(state) && !rules.IsLava(state) && !world.IsAirState(t.w.BlockAt(c.X, c.Y-1, c.Z))
	})
	if !ok {
		g.stuck = true
		return
	}
	m.swimTo(t.w, float64(cell.X)+0.5, float64(cell.Y), float64(cell.Z)+0.5, 1.0)
}

func (g *drownedSwimUpGoal) closeToNextPos() bool {
	m := g.m
	if len(m.nav.path) == 0 {
		return false
	}
	return Dist2(m.X, m.Y, m.Z, float64(m.nav.end.X), float64(m.nav.end.Y), float64(m.nav.end.Z)) < 4
}

func (g *drownedSwimUpGoal) RequiresEveryTick() bool { return false }

type drownedTridentGoal struct{ witchAttackGoal }

func (g *drownedTridentGoal) CanStart(t *tickView) bool {
	return g.witchAttackGoal.CanStart(t) && !g.m.MainHand.Empty() && registry.Item(g.m.MainHand.ItemID) == registry.ItemTrident
}

func (g *drownedTridentGoal) ShouldContinue(t *tickView) bool {
	return g.CanStart(t) || g.m.targetIn(t) != nil && !g.m.navDone()
}

func (g *drownedTridentGoal) Start(t *tickView) {
	g.witchAttackGoal.Start(t)
	g.m.SetMetadataAggressive(true)
	g.m.SetMetadataUsingItem(true)
}

func (g *drownedTridentGoal) Stop(t *tickView) {
	g.witchAttackGoal.Stop(t)
	g.m.SetMetadataAggressive(false)
	g.m.SetMetadataUsingItem(false)
}

func (g *drownedTridentGoal) Tick(t *tickView) { g.tick(t, 40, g.m.throwTrident) }

func (m *Mob) throwTrident(t *tickView, p *Player) {
	ox, oy, oz, ax, ay, az := arrowAim(m, p, rangedArrowAimLift, ArrowSpawnBelow)
	vx, vy, vz := ShootVelocity(ax, ay, az, rangedArrowPower,
		rangedArrowInaccuracy-rangedInaccuracyPerDifficultyLevel*float64(t.w.Difficulty()), m.Rand)
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobThrewTrident,
		X: ox, Y: oy, Z: oz, VX: vx, VY: vy, VZ: vz,
		Pitch: 1 / (m.Rand.Float32()*0.4 + 0.8)})
}

type drownedBeachGoal struct{ *moveToBlock }

func newDrownedBeachGoal(m *Mob) *drownedBeachGoal {
	g := &drownedBeachGoal{newMoveToBlock(m, 1.0, 8, func(w World, x, y, z int32) bool {
		return world.IsAirState(w.BlockAt(x, y+1, z)) && world.IsAirState(w.BlockAt(x, y+2, z)) && canStandOn(w.BlockAt(x, y, z), y, m.Y)
	})}
	g.vertRange = 2
	return g
}

func (g *drownedBeachGoal) Priority() int { return 5 }
func (g *drownedBeachGoal) CanStart(t *tickView) bool {
	return g.canUse(t) && !t.w.BrightOutside() && g.m.InWater() && g.m.Y >= float64(t.w.SeaLevel()-3)
}
func (g *drownedBeachGoal) Start(t *tickView) {
	g.m.searchingForLand = false
	g.start(t)
}
func (g *drownedBeachGoal) ShouldContinue(t *tickView) bool { return g.cont(t) }
func (g *drownedBeachGoal) Tick(t *tickView)                { g.tick(t) }
