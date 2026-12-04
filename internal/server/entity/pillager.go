package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const TypePillager = registry.EntityTypePillager

const (
	crossbowAttackRadius         = 8.0
	crossbowWalkFactor           = 1.0
	crossbowMobPower             = 1.6
	rocketSpawnBelow             = 0.15
	crossbowInaccuracy           = 14.0
	crossbowInaccuracyPerLevel   = 4.0
	crossbowAimLift              = 0.20000000298023224
	crossbowPathDelayMinTicks    = 20
	crossbowPathDelaySpread      = 21
	crossbowAttackDelayMinTicks  = 20
	crossbowAttackDelaySpread    = 20
	crossbowSeeTicksBeforeAttack = 5
)

func init() {
	kinds[TypePillager] = &kind{
		name: "Pillager", width: 0.6, height: 1.95, eyeHeight: 1.6575,
		maxHealth: 24, speed: float64(float32(0.35)), hostile: true, followRange: 32, attackDamage: 5,
		sounds: MobSounds{
			Ambient: registry.SoundEntityPillagerAmbient,
			Hurt:    registry.SoundEntityPillagerHurt,
			Death:   registry.SoundEntityPillagerDeath,
		},
	}
	mobTracking[TypePillager] = tracking{rangeChunks: 8, updateInterval: 3}
}

func (m *Mob) finalizePillager(local rules.LocalDifficulty) {
	m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{ItemID: int32(registry.ItemCrossbow), Count: 1})
	dice := m.equipmentRand()
	m.rollSpawnEnchantments(GoDice{dice}, local)
	if dice.Intn(300) == 0 && m.MainHand.ItemID == int32(registry.ItemCrossbow) {
		stack := m.MainHand
		enchantByKey("minecraft:pillager_spawn_crossbow", diceEnchantRandom{GoDice{dice}}, &stack, local.Special)
		m.SetEquipment(protocol.EquipMainHand, stack)
	}
}

func pillagerGoals(m *Mob) []goalEntry {
	goals := append([]goalEntry{newFloatGoal(m), {newCreakingAvoidGoal(m, illagerCreakingWalk, illagerCreakingSprint), 1, GoalMove, goalAlternateTicks},
		{newObtainBannerGoal(m), 1, GoalMove, goalAlternateTicks}}, illagerTargets(m, true)...)
	return withRaidGoals(m, append(goals,
		goalEntry{&holdGroundGoal{m: m}, 2, GoalMove | GoalLook, goalEveryTick},
		goalEntry{&crossbowAttackGoal{m: m}, 3, GoalMove | GoalLook, goalEveryTick},
		goalEntry{&randomStroll{m: m, pace: 0.6}, 8, GoalMove, goalAlternateTicks},
		goalEntry{&lookAtPlayer{m: m, reach: 15, chance: 1}, 9, GoalLook, goalBrainTicks},
		goalEntry{&lookAtMob{m: m, reach: 15}, 10, GoalLook, goalAlternateTicks},
	))
}

type crossbowState uint8

const (
	crossbowUncharged crossbowState = iota
	crossbowCharging
	crossbowChargedWaiting
	crossbowReady
)

type crossbowAttackGoal struct {
	m          *Mob
	state      crossbowState
	seeTime    int
	attackWait int
	pathDelay  int
	chargeSlot int
	drawn      int
}

func (g *crossbowAttackGoal) holdsCrossbow() bool {
	return isHeldWeapon(g.m.MainHand, registry.ItemCrossbow) || isHeldWeapon(g.m.OffHand, registry.ItemCrossbow)
}

func (g *crossbowAttackGoal) validTarget(t *tickView) bool { return g.m.targetIn(t) != nil }

func (g *crossbowAttackGoal) CanStart(t *tickView) bool {
	return g.validTarget(t) && g.holdsCrossbow()
}

func (g *crossbowAttackGoal) Start(*tickView) { g.m.SetMetadataAggressive(true) }

func (g *crossbowAttackGoal) ShouldContinue(t *tickView) bool {
	return g.validTarget(t) && (g.CanStart(t) || len(g.m.navOf().nav.path) > 0) && g.holdsCrossbow()
}

func (g *crossbowAttackGoal) Stop(*tickView) {
	m := g.m
	m.SetMetadataAggressive(false)
	m.SetMetadataTargetID(0)
	g.seeTime = 0
	if m.UsingItem {
		g.cancelCharge()
	}
	m.stopSeeking()
}

func (g *crossbowAttackGoal) cancelCharge() {
	m := g.m
	m.SetMetadataUsingItem(false)
	m.SetMetadataChargingCrossbow(false)
	stack := m.EquipmentSlot(g.chargeSlot)
	if isHeldWeapon(stack, registry.ItemCrossbow) {
		stack.SetChargedProjectiles(nil)
		m.SetEquipment(g.chargeSlot, stack)
	}
}

func (g *crossbowAttackGoal) Tick(t *tickView) {
	m := g.m
	p := m.targetIn(t)
	if p == nil {
		return
	}
	sees := m.seesTarget(t.w, p)
	if sees != (g.seeTime > 0) {
		g.seeTime = 0
	}
	if sees {
		g.seeTime++
	} else {
		g.seeTime--
	}
	dist2 := Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z)
	needsToMove := (dist2 > crossbowAttackRadius*crossbowAttackRadius || g.seeTime < crossbowSeeTicksBeforeAttack) && g.attackWait == 0
	if needsToMove {
		g.pathDelay--
		if g.pathDelay <= 0 {
			pace := crossbowWalkFactor
			if g.state != crossbowUncharged {
				pace *= 0.5
			}
			m.seekTo(t.w, p.X, p.Y, p.Z, pace, navReach)
			g.pathDelay = crossbowPathDelayMinTicks + m.Rand.Intn(crossbowPathDelaySpread)
		}
	} else {
		g.pathDelay = 0
		m.stopSeeking()
	}
	dx, dz := p.X-m.X, p.Z-m.Z
	if dx != 0 || dz != 0 {
		m.HeadYaw = turnToward(m.HeadYaw, float32(yawToward(dx, dz)), headTurnSpeed)
	}
	m.Pitch = turnToward(m.Pitch,
		float32(pitchToward(dx, p.Y+p.eyeHeight()-(m.Y+m.eyeHeight()), dz)), headTurnSpeed)

	g.stepCrossbow(t, p, sees, !needsToMove)
}

func (g *crossbowAttackGoal) stepCrossbow(t *tickView, p *Player, sees, mayDraw bool) {
	m := g.m
	switch g.state {
	case crossbowUncharged:
		if mayDraw {
			g.chargeSlot = m.startUsingWeapon(registry.ItemCrossbow)
			m.SetMetadataChargingCrossbow(true)
			g.drawn = 0
			g.state = crossbowCharging
		}
	case crossbowCharging:
		stack := &m.MainHand
		if g.chargeSlot == protocol.EquipOffHand {
			stack = &m.OffHand
		}
		if !m.UsingItem || !isHeldWeapon(*stack, registry.ItemCrossbow) {
			g.cancelCharge()
			g.state = crossbowUncharged
			return
		}
		g.drawn++
		g.chargeSounds(t, stack)
		if duration := rules.CrossbowChargeTicks(*stack, &rules.EnchContext{Rand: m.Rand}); int32(g.drawn) >= duration {
			m.SetMetadataUsingItem(false)
			m.SetMetadataChargingCrossbow(false)
			g.state = crossbowChargedWaiting
			g.attackWait = crossbowAttackDelayMinTicks + m.Rand.Intn(crossbowAttackDelaySpread)
		}
	case crossbowChargedWaiting:
		g.attackWait--
		if g.attackWait == 0 {
			g.state = crossbowReady
		}
	case crossbowReady:
		if sees {
			g.shoot(t, p)
			g.state = crossbowUncharged
		}
	}
}

func (g *crossbowAttackGoal) chargeSounds(t *tickView, stack *protocol.ItemStack) {
	m := g.m
	start, mid, load := rules.CrossbowChargeStep(int32(g.drawn), rules.CrossbowChargeTicks(*stack, &rules.EnchContext{Rand: m.Rand}))
	play := func(sound protocol.SoundHolder, volume, pitch float32) {
		if sound.ID >= 0 || sound.Name != "" {
			t.events = append(t.events, m.consumeSoundEvent(sound, volume, pitch))
		}
	}
	if start {
		play(rules.ChargingSounds(*stack).Start, 0.5, 1)
	}
	if mid {
		play(rules.ChargingSounds(*stack).Mid, 0.5, 1)
	}
	if load && len(stack.ChargedProjectiles()) == 0 {
		if g.loadCrossbow(t, *stack) {
			play(rules.ChargingSounds(*stack).End, 1, 1/(m.Rand.Float32()*0.5+1)+0.2)
		}
	}
}

func (g *crossbowAttackGoal) shoot(t *tickView, p *Player) {
	m := g.m
	m.NoActionTicks = 0
	slot := m.weaponHoldingSlot(registry.ItemCrossbow)
	stack := m.EquipmentSlot(slot)
	if !isHeldWeapon(stack, registry.ItemCrossbow) {
		return
	}
	loaded := stack.ChargedProjectiles()
	if len(loaded) == 0 {
		return
	}
	stack.SetChargedProjectiles(nil)
	m.SetEquipment(slot, stack)
	inaccuracy := crossbowInaccuracy - crossbowInaccuracyPerLevel*float64(t.w.Difficulty())
	angles := rules.CrossbowAngles(len(loaded), rules.CrossbowMaxSpread(stack, m.crossbowEnchContext(t.w)))
	for i, angle := range angles {
		firework := registry.Item(loaded[i].ItemID) == registry.ItemFireworkRocket
		below := ArrowSpawnBelow
		if firework {
			below = rocketSpawnBelow
		}
		originX, originY, originZ, aimX, aimY, aimZ := arrowAim(m, p, crossbowAimLift, below)
		ax, ay, az := spreadAim(aimX, aimY, aimZ, angle)
		vx, vy, vz := ShootVelocity(ax, ay, az, crossbowMobPower, inaccuracy, m.Rand)
		t.events = append(t.events, MobEvent{
			Mob: m, Kind: MobShotArrow, Crossbow: true, Stack: stack, Ammo: &loaded[i],
			X: originX, Y: originY, Z: originZ, VX: vx, VY: vy, VZ: vz,
			Damage: ArrowBaseDamage, Player: *p,
		})
		pitch := float32(1)
		if i > 0 {
			rangeDecider := float32(0.43)
			if i&1 == 1 {
				rangeDecider = 0.63
			}
			pitch = 1/(m.Rand.Float32()*0.5+1.8) + rangeDecider
		}
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: registry.SoundItemCrossbowShoot, Volume: 1, Pitch: pitch})
		stack = g.wearCrossbow(t, slot, stack, firework)
		if stack.Empty() {
			break
		}
	}
}

func (m *Mob) heldCrossbowAmmo() (protocol.ItemStack, int) {
	for _, slot := range []int{protocol.EquipOffHand, protocol.EquipMainHand} {
		stack := m.EquipmentSlot(slot)
		item := registry.Item(stack.ItemID)
		if !stack.Empty() && (item.InTag(registry.ItemTagIDArrows) || item == registry.ItemFireworkRocket) {
			return stack, slot
		}
	}
	return protocol.ItemStack{}, -1
}

func (g *crossbowAttackGoal) loadCrossbow(t *tickView, stack protocol.ItemStack) bool {
	m := g.m
	ammo, slot := m.heldCrossbowAmmo()
	if slot < 0 {
		ammo = protocol.ItemStack{ItemID: int32(registry.ItemArrow), Count: 1}
	}
	drawn, spent := rules.CrossbowDraw(stack, ammo, false, m.crossbowEnchContext(t.w))
	if slot >= 0 && spent != 0 {
		ammo.Count -= spent
		if ammo.Count <= 0 {
			ammo = protocol.ItemStack{}
		}
		m.SetEquipment(slot, ammo)
	}
	if len(drawn) == 0 {
		return false
	}
	stack.SetChargedProjectiles(drawn)
	m.SetEquipment(g.chargeSlot, stack)
	return true
}

func (m *Mob) CrossbowLoaded() bool {
	stack := m.EquipmentSlot(m.weaponHoldingSlot(registry.ItemCrossbow))
	return isHeldWeapon(stack, registry.ItemCrossbow) && len(stack.ChargedProjectiles()) > 0
}

func (g *crossbowAttackGoal) wearCrossbow(t *tickView, slot int, stack protocol.ItemStack, firework bool) protocol.ItemStack {
	m := g.m
	worn, broke := rules.Wear(stack, rules.ProcessDurabilityChange(stack, rules.CrossbowWearPerShot(firework), m.Rand))
	m.SetEquipment(slot, worn)
	if broke {
		status := int32(protocol.EntityStatusBreakMainHand)
		if slot == protocol.EquipOffHand {
			status = protocol.EntityStatusBreakOffHand
		}
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobStatus, Status: status})
	}
	return worn
}

func spreadAim(x, y, z float64, angle float32) (float64, float64, float64) {
	if angle == 0 {
		return x, y, z
	}
	n := math.Sqrt(x*x + y*y + z*z)
	vx, vy, vz := x/n, y/n, z/n
	rx, ry, rz := -vz, 0.0, vx
	if rx*rx+ry*ry+rz*rz <= 1e-7 {
		rx, ry, rz = 1, 0, 0
	}
	ax, ay, az := rotateAxis(vx, vy, vz, math.Pi/2, rx, ry, rz)
	return rotateAxis(vx, vy, vz, float64(angle)*math.Pi/180, ax, ay, az)
}

func rotateAxis(vx, vy, vz, theta, ax, ay, az float64) (float64, float64, float64) {
	n := math.Sqrt(ax*ax + ay*ay + az*az)
	if n == 0 {
		return vx, vy, vz
	}
	ax, ay, az = ax/n, ay/n, az/n
	cos, sin := math.Cos(theta), math.Sin(theta)
	dot := ax*vx + ay*vy + az*vz
	cx, cy, cz := ay*vz-az*vy, az*vx-ax*vz, ax*vy-ay*vx
	return vx*cos + cx*sin + ax*dot*(1-cos),
		vy*cos + cy*sin + ay*dot*(1-cos),
		vz*cos + cz*sin + az*dot*(1-cos)
}

func (m *Mob) crossbowEnchContext(w World) *rules.EnchContext {
	return &rules.EnchContext{Victim: m.typeID(), Attacker: -1, DirectAttacker: -1, Rand: m.Rand,
		User:       rules.EnchUser{Riding: m.RidesVehicle, InWater: m.InWater()},
		Thundering: w.IsThundering(),
		CanSeeSky:  m.seesSkyAbove(w),
		Block:      registry.BlockOf(w.BlockAt(rules.BlockOf(m.X), rules.BlockOf(m.Y), rules.BlockOf(m.Z))),
	}
}
