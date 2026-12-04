package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

const TypeRavager = registry.EntityTypeRavager

const (
	ravagerAttackTicks = 10
	ravagerStunTicks   = 40
	ravagerRoarTicks   = 20
	ravagerRoarAt      = 10
	ravagerRoarReach   = 4.0
	ravagerRoarDamage  = 6.0
	ravagerWalkPace    = 0.3
	ravagerHuntPace    = 0.35
	ravagerPaceBlend   = 0.1
	ravagerStunOdds    = 0.5
	ravagerThrow       = 4.0
	ravagerLift        = 0.2
	ravagerLeafReach   = 0.2
	ravagerShove       = 0.05
)

var leaves = registry.BlockTagOf("minecraft:leaves")

func IsLeaves(state uint16) bool { return registry.BlockOf(state).InTag(leaves) }

func init() {
	kinds[TypeRavager] = &kind{
		maxHeadYRot: 45,
		name:        "Ravager", width: 1.95, height: 2.2,
		maxHealth: 100, speed: ravagerWalkPace, hostile: true, followRange: 32,
		attackDamage: 12, attackKnockback: 1.5, knockbackResist: 0.75, stepHeight: 1,
		sounds: MobSounds{
			Ambient: registry.SoundEntityRavagerAmbient,
			Hurt:    registry.SoundEntityRavagerHurt,
			Death:   registry.SoundEntityRavagerDeath,
			Step:    registry.SoundEntityRavagerStep,
		},
	}
	mobTracking[TypeRavager] = tracking{rangeChunks: 10, updateInterval: 3}
}

type ravagerState struct {
	attack, stun, roar int
	pace               float64
}

func (m *Mob) RavagerTicks() (attack, stun, roar int) {
	return m.ravager.attack, m.ravager.stun, m.ravager.roar
}

func (m *Mob) SetRavagerTicks(attack, stun, roar int) {
	m.ravager.attack, m.ravager.stun, m.ravager.roar = attack, stun, roar
}

func (m *Mob) ravagerImmobile() bool {
	r := &m.ravager
	return m.Type == TypeRavager && (r.attack > 0 || r.stun > 0 || r.roar > 0)
}

func ravagerGoals(m *Mob) []goalEntry {
	// The ravager uses generic melee reach without vanilla's 0.05 horizontal inset.
	m.ravager.pace = ravagerWalkPace
	goals := append([]goalEntry{newFloatGoal(m)}, illagerTargets(m, false)...)
	return withRaidGoals(m, append(goals,
		goalEntry{&meleeAttackGoal{m: m, followUnseen: true, pace: 1,
			swingStatus: protocol.EntityStatusRavagerAttack, swingSound: registry.SoundEntityRavagerAttack,
			onSwing: func() { m.ravager.attack = ravagerAttackTicks }}, 4, GoalMove | GoalLook, goalEveryTick},
		goalEntry{&randomStroll{m: m, pace: 0.4}, 5, GoalMove, goalAlternateTicks},
		goalEntry{&lookAtPlayer{m: m, reach: 6}, 6, GoalLook, goalBrainTicks},
		goalEntry{&lookAtMob{m: m}, 10, GoalLook, goalAlternateTicks},
	))
}

func (m *Mob) ravagerStep(t *tickView) {
	r := &m.ravager
	if !m.Alive() {
		return
	}
	if m.ravagerImmobile() {
		r.pace = 0
	} else {
		want := ravagerWalkPace
		if m.TargetID != 0 {
			want = ravagerHuntPace
		}
		r.pace += (want - r.pace) * ravagerPaceBlend
	}
	if m.horizontalCollision && t.w.MobGriefing() {
		m.ravagerTrample(t)
	}
	if r.roar > 0 {
		r.roar--
		if r.roar == ravagerRoarAt {
			m.ravagerRoar(t)
		}
	}
	if r.attack > 0 {
		r.attack--
	}
	if r.stun > 0 {
		r.stun--
		if r.stun == 0 {
			t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: registry.SoundEntityRavagerRoar, Volume: 1, Pitch: 1})
			r.roar = ravagerRoarTicks
		}
	}
}

func (m *Mob) ravagerTrample(t *tickView) {
	minX, minY, minZ, maxX, maxY, maxZ := m.BlastBox()
	broke := false
	for x := int32(math.Floor(minX - ravagerLeafReach)); x <= int32(math.Floor(maxX+ravagerLeafReach)); x++ {
		for y := int32(math.Floor(minY - ravagerLeafReach)); y <= int32(math.Floor(maxY+ravagerLeafReach)); y++ {
			for z := int32(math.Floor(minZ - ravagerLeafReach)); z <= int32(math.Floor(maxZ+ravagerLeafReach)); z++ {
				if IsLeaves(t.w.BlockAt(x, y, z)) {
					t.events = append(t.events, MobEvent{Mob: m, Kind: MobBrokeBlock, X: float64(x), Y: float64(y), Z: float64(z)})
					broke = true
				}
			}
		}
	}
	if !broke && m.OnGround {
		m.jump = true
	}
}

func (m *Mob) ravagerRoar(t *tickView) {
	minX, minY, minZ, maxX, maxY, maxZ := m.BlastBox()
	minX, minY, minZ = minX-ravagerRoarReach, minY-ravagerRoarReach, minZ-ravagerRoarReach
	maxX, maxY, maxZ = maxX+ravagerRoarReach, maxY+ravagerRoarReach, maxZ+ravagerRoarReach
	for i := range t.players {
		p := &t.players[i]
		pw, ph, _ := p.box()
		if p.Dead || p.Spectator ||
			p.X+pw/2 <= minX || p.X-pw/2 >= maxX ||
			p.Z+pw/2 <= minZ || p.Z-pw/2 >= maxZ ||
			p.Y+ph <= minY || p.Y >= maxY {
			continue
		}
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobAttackedPlayer, Damage: ravagerRoarDamage, Player: *p, Roar: true})
	}
	for _, o := range t.others {
		if o == m || !o.Alive() || o.Type == TypeRavager {
			continue
		}
		oMinX, oMinY, oMinZ, oMaxX, oMaxY, oMaxZ := o.BlastBox()
		if oMaxX <= minX || oMinX >= maxX || oMaxZ <= minZ || oMinZ >= maxZ || oMaxY <= minY || oMinY >= maxY {
			continue
		}
		vx, vy, vz := RavagerThrow(o.X-m.X, o.Z-m.Z)
		if IsIllagerType(o.Type) {
			o.Push(vx, vy, vz)
			continue
		}
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobAttackedPlayer, Damage: ravagerRoarDamage, Player: o.asTarget(), Roar: true, Throw: [3]float64{vx, vy, vz}})
	}
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobStatus, Status: protocol.EntityStatusRavagerRoar},
		MobEvent{Mob: m, Kind: MobActed, X: m.X, Y: m.Y, Z: m.Z})
}

func RavagerThrow(dx, dz float64) (vx, vy, vz float64) {
	d := math.Max(dx*dx+dz*dz, 0.001)
	return dx / d * ravagerThrow, ravagerLift, dz / d * ravagerThrow
}

func RavagerShove(dx, dz float64) (vx, vz float64) {
	d := math.Max(math.Abs(dx), math.Abs(dz))
	if d < 0.01 {
		return 0, 0
	}
	d = math.Sqrt(d)
	return dx / d * math.Min(1/d, 1) * ravagerShove, dz / d * math.Min(1/d, 1) * ravagerShove
}

func (m *Mob) RavagerShielded() (stunned, handled bool) {
	if m.Type != TypeRavager || m.ravager.roar != 0 {
		return false, false
	}
	if m.Rand.Float64() < ravagerStunOdds {
		m.ravager.stun = ravagerStunTicks
		return true, true
	}
	return false, true
}
