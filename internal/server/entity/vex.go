package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const TypeVex = registry.EntityTypeVex

const (
	vexLifeBeat     = 20
	vexBoxSize      = (0.4 + 0.8 + 0.4) / 3
	vexNear         = 9.0
	vexChargeMin    = 4.0
	vexChargeRoll   = 7
	vexWanderRoll   = 7
	vexWanderPace   = 0.25
	vexPull         = 0.05
	vexStarveDamage = 1.0
	vexSwordChance  = 0
)

func init() {
	kinds[TypeVex] = &kind{
		name: "Vex", width: 0.4, height: 0.8, eyeHeight: 0.51875,
		maxHealth: 14, speed: 0.7, hostile: true, fireImmune: true,
		attackDamage: 4,
		sounds: MobSounds{
			Ambient: registry.SoundEntityVexAmbient,
			Hurt:    registry.SoundEntityVexHurt,
			Death:   registry.SoundEntityVexDeath,
		},
	}
	mobTracking[TypeVex] = tracking{rangeChunks: 8, updateInterval: 3}
}

type vexState struct {
	charging   bool
	limited    bool
	lifeTicks  int
	bound      Waypoint
	boundSet   bool
	ownerID    int32
	ownerUUID  uuid.UUID
	wanted     bool
	wx, wy, wz float64
	pace       float64
}

func (m *Mob) VexCharging() bool { return m.vex.charging }

func (m *Mob) VexOwnerID() int32 { return m.vex.ownerID }

func (m *Mob) VexOwnerUUID() uuid.UUID { return m.vex.ownerUUID }

func (m *Mob) VexLife() (ticks int, limited bool) { return m.vex.lifeTicks, m.vex.limited }

func (m *Mob) VexBound() (x, y, z int32, ok bool) {
	return m.vex.bound.X, m.vex.bound.Y, m.vex.bound.Z, m.vex.boundSet
}

func (m *Mob) SetVexLife(ticks int) {
	m.vex.limited = true
	m.vex.lifeTicks = ticks
}

func (m *Mob) SetVexBound(x, y, z int32) {
	m.vex.bound = Waypoint{x, y, z}
	m.vex.boundSet = true
}

func (m *Mob) SetVexOwner(id int32) { m.vex.ownerID = id }

func (m *Mob) SetVexOwnerUUID(id uuid.UUID) { m.vex.ownerUUID = id }

func (m *Mob) finalizeVex(local rules.LocalDifficulty) {
	m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{ItemID: int32(registry.ItemIronSword), Count: 1})
	m.DropChances[0] = vexSwordChance
	m.rollSpawnEnchantments(m.equipmentDice(), local)
}

func vexGoals(m *Mob) []Goal {
	return []Goal{
		newFloatGoal(m),
		&hurtByGoal{m: m, priority: 1, alertOthers: true, ignore: isRaiderType},
		&vexCopyOwnerTargetGoal{m: m},
		&nearestTargetGoal{m: m, priority: 3},
		&vexChargeGoal{m: m},
		&vexWanderGoal{m: m},
		&lookAtPlayer{m: m, priority: 9, reach: 3, chance: 1},
		&lookAtMob{m: m, priority: 10},
	}
}

func (m *Mob) vexWant(x, y, z, pace float64) {
	v := &m.vex
	v.wanted, v.wx, v.wy, v.wz, v.pace = true, x, y, z, pace
}

func (m *Mob) vexMoveStep(t *tickView) {
	v := &m.vex
	if v.wanted {
		dx, dy, dz := v.wx-m.X, v.wy-m.Y, v.wz-m.Z
		length := math.Sqrt(dx*dx + dy*dy + dz*dz)
		if length < vexBoxSize {
			v.wanted = false
			m.VX, m.VY, m.VZ = m.VX*0.5, m.VY*0.5, m.VZ*0.5
		} else {
			pull := v.pace * vexPull / length
			m.VX += dx * pull
			m.VY += dy * pull
			m.VZ += dz * pull
			if p := m.targetIn(t); p != nil {
				m.Yaw = float32(yawToward(p.X-m.X, p.Z-m.Z))
			} else {
				m.Yaw = float32(yawToward(m.VX, m.VZ))
			}
		}
	}
	m.jumpStep(t.w)
	m.jump = false
	m.SetPos(m.X+m.VX, m.Y+m.VY, m.Z+m.VZ)
	m.OnGround = false
	switch {
	case m.InWater():
		m.VX *= flyWaterDrag
		m.VY *= flyWaterDrag
		m.VZ *= flyWaterDrag
	case m.InLava():
		m.VX *= flyLavaDrag
		m.VY *= flyLavaDrag
		m.VZ *= flyLavaDrag
	default:
		m.VX *= airDrag
		m.VY *= verticalDrag
		m.VZ *= airDrag
	}
}

func (m *Mob) vexLifeStep(t *tickView) {
	v := &m.vex
	if !v.limited {
		return
	}
	v.lifeTicks--
	if v.lifeTicks <= 0 {
		v.lifeTicks = vexLifeBeat
		if hurt := m.plainHurt(vexStarveDamage, rules.DamageTypeStarve, false); hurt.BodyHurt {
			m.noteLastDamage(rules.DamageTypeStarve)
			if !hurt.Softened {
				t.events = append(t.events, MobEvent{Mob: m, Kind: MobBurned, DamageType: rules.DamageTypeStarve})
			}
		}
	}
}

type vexChargeGoal struct{ m *Mob }

func (g *vexChargeGoal) Priority() int    { return 4 }
func (g *vexChargeGoal) Flags() GoalFlags { return GoalMove }

func (g *vexChargeGoal) CanStart(t *tickView) bool {
	p := g.m.targetIn(t)
	if p == nil || g.m.vex.wanted || g.m.Rand.Intn(reducedTickDelay(vexChargeRoll)) != 0 {
		return false
	}
	return Dist2(g.m.X, g.m.Y, g.m.Z, p.X, p.Y, p.Z) > vexChargeMin
}

func (g *vexChargeGoal) ShouldContinue(t *tickView) bool {
	return g.m.vex.wanted && g.m.vex.charging && g.m.targetIn(t) != nil
}

func (g *vexChargeGoal) Start(t *tickView) {
	m := g.m
	if p := m.targetIn(t); p != nil {
		m.vexWant(p.X, p.Y+p.eyeHeight(), p.Z, 1.0)
	}
	m.SetMetadataVexCharging(true)
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: registry.SoundEntityVexCharge, Volume: 1, Pitch: 1})
}

func (g *vexChargeGoal) Stop(*tickView) { g.m.SetMetadataVexCharging(false) }

func (g *vexChargeGoal) RequiresEveryTick() bool { return true }

func (g *vexChargeGoal) Tick(t *tickView) {
	m := g.m
	p := m.targetIn(t)
	if p == nil {
		return
	}
	if vexTouches(m, p) {
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobAttackedPlayer, Damage: m.attackDamage(), Player: *p})
		m.SetMetadataVexCharging(false)
		return
	}
	if Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z) < vexNear {
		m.vexWant(p.X, p.Y+p.eyeHeight(), p.Z, 1.0)
	}
}

func vexTouches(m *Mob, p *Player) bool {
	const vexHalf = 0.2
	pw, ph, _ := p.box()
	return m.X-vexHalf < p.X+pw/2 && m.X+vexHalf > p.X-pw/2 &&
		m.Y < p.Y+ph && m.Y+0.8 > p.Y &&
		m.Z-vexHalf < p.Z+pw/2 && m.Z+vexHalf > p.Z-pw/2
}

type vexWanderGoal struct{ m *Mob }

func (g *vexWanderGoal) Priority() int    { return 8 }
func (g *vexWanderGoal) Flags() GoalFlags { return GoalMove }

func (g *vexWanderGoal) CanStart(*tickView) bool {
	return !g.m.vex.wanted && g.m.Rand.Intn(reducedTickDelay(vexWanderRoll)) == 0
}

func (g *vexWanderGoal) ShouldContinue(*tickView) bool { return false }

func (g *vexWanderGoal) Start(*tickView) {}

func (g *vexWanderGoal) Stop(*tickView) {}

func (g *vexWanderGoal) RequiresEveryTick() bool { return false }

func (g *vexWanderGoal) Tick(t *tickView) {
	m := g.m
	origin := m.cell()
	if m.vex.boundSet {
		origin = m.vex.bound
	}
	for range 3 {
		x := origin.X + int32(m.Rand.Intn(15)) - 7
		y := origin.Y + int32(m.Rand.Intn(11)) - 5
		z := origin.Z + int32(m.Rand.Intn(15)) - 7
		if !world.IsAirState(t.w.BlockAt(x, y, z)) {
			continue
		}
		m.vexWant(float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, vexWanderPace)
		break
	}
}

type vexCopyOwnerTargetGoal struct{ m *Mob }

func (g *vexCopyOwnerTargetGoal) Priority() int    { return 2 }
func (g *vexCopyOwnerTargetGoal) Flags() GoalFlags { return GoalTarget }

func (g *vexCopyOwnerTargetGoal) ownerTarget(t *tickView) int32 {
	if g.m.vex.ownerID == 0 {
		return 0
	}
	owner := t.mobByID(g.m.vex.ownerID)
	if owner == nil || !owner.Alive() {
		return 0
	}
	return owner.TargetID
}

func (g *vexCopyOwnerTargetGoal) CanStart(t *tickView) bool {
	id := g.ownerTarget(t)
	if id == 0 {
		return false
	}
	saved := g.m.TargetID
	g.m.SetMetadataTargetID(id)
	ok := g.m.targetIn(t) != nil
	g.m.SetMetadataTargetID(saved)
	return ok
}

func (g *vexCopyOwnerTargetGoal) Start(t *tickView) { g.m.SetMetadataTargetID(g.ownerTarget(t)) }

func (g *vexCopyOwnerTargetGoal) ShouldContinue(t *tickView) bool {
	return g.m.targetIn(t) != nil && g.m.inFollowRange(g.m.targetIn(t))
}

func (g *vexCopyOwnerTargetGoal) Tick(*tickView) {}

func (g *vexCopyOwnerTargetGoal) Stop(*tickView) { g.m.SetMetadataTargetID(0) }

func (g *vexCopyOwnerTargetGoal) RequiresEveryTick() bool { return false }
