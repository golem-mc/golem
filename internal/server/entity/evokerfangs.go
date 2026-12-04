package entity

import (
	"slices"

	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const (
	FangsWidth          = 0.5
	FangsHeight         = 0.8
	FangsTracking       = 6
	FangsUpdateInterval = 2
	FangsDamage         = 6.0
	// fangsLife is lifeTicks, counted down after the warmup.
	fangsLife   = 22
	fangsBiteAt = -8
	FangsReach  = 0.2
)

type EvokerFangs struct {
	ID int32
	Place
	Yaw     float32
	OwnerID int32
	Dead    bool

	warmup    int
	life      int
	sentSpike bool
}

func NewEvokerFangs(id int32, x, y, z, radians float64, warmup int, ownerID int32) *EvokerFangs {
	return &EvokerFangs{ID: id, X: x, Y: y, Z: z, Yaw: float32(radians * 57.295776), OwnerID: ownerID,
		warmup: warmup, life: fangsLife}
}

func (f *EvokerFangs) Warmup() int { return f.warmup }

func (f *EvokerFangs) SetLife(ticks int) { f.life = ticks }

func (f *EvokerFangs) SetWarmup(ticks int) { f.warmup = ticks }

func (f *EvokerFangs) Tick() (spike, bite bool) {
	f.warmup--
	if f.warmup >= 0 {
		return false, false
	}
	bite = f.warmup == fangsBiteAt
	if !f.sentSpike {
		f.sentSpike = true
		spike = true
	}
	f.life--
	if f.life < 0 {
		f.Dead = true
	}
	return spike, bite
}

func (f *EvokerFangs) BiteBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	half := FangsWidth/2 + FangsReach
	return f.X - half, f.Y, f.Z - half, f.X + half, f.Y + FangsHeight, f.Z + half
}

type AllianceMember struct {
	Mob    *Mob
	Player uuid.UUID
	Team   string
}

func (m *Mob) EvokerFangsDirectAlly(victim *Mob, ownerID uuid.UUID) bool {
	return m.Type == TypeEvoker && (teamOrIllagerAlly(m.Team, victim.Team, true, victim.Type) ||
		victim.Type == TypeVex && ownerID != uuid.Nil && victim.VexOwnerUUID() == ownerID)
}

func FangsAllied(owner, victim AllianceMember, lookup func(uuid.UUID) AllianceMember) bool {
	if owner == (AllianceMember{}) || victim == (AllianceMember{}) {
		return false
	}
	return sameAllianceMember(owner, victim) || owner.considersAlly(victim, lookup) || victim.considersAlly(owner, lookup)
}

func sameAllianceMember(a, b AllianceMember) bool {
	return a.Mob != nil && a.Mob == b.Mob || a.Player != uuid.Nil && a.Player == b.Player
}

func (a AllianceMember) considersAlly(b AllianceMember, lookup func(uuid.UUID) AllianceMember) bool {
	if a.Mob != nil && a.Mob.Tamable.Tame {
		if root := a.rootOwner(lookup); root != (AllianceMember{}) {
			a = root
		}
	}
	if sameAllianceMember(a, b) || a.teamOrIllagerAlly(b) {
		return true
	}
	if a.Mob == nil {
		return false
	}
	if a.Mob.Type == TypeEvoker && b.Mob != nil && b.Mob.Type == TypeVex {
		root := b.rootOwner(lookup)
		return root != (AllianceMember{}) && (sameAllianceMember(a, root) || a.teamOrIllagerAlly(root))
	}
	return a.Mob.AllayLikesPlayer(b.Player)
}

func (a AllianceMember) teamOrIllagerAlly(b AllianceMember) bool {
	kind := registry.EntityTypePlayer
	if b.Mob != nil {
		kind = b.Mob.Type
	}
	return teamOrIllagerAlly(a.Team, b.Team, a.Mob != nil && IsIllagerType(a.Mob.Type), kind)
}

func teamOrIllagerAlly(aTeam, bTeam string, illager bool, kind MobType) bool {
	if aTeam != "" || bTeam != "" {
		return aTeam != "" && aTeam == bTeam
	}
	return illager && kind.InTag(registry.EntityTypeTagIDIllagerFriends)
}

func (a AllianceMember) rootOwner(lookup func(uuid.UUID) AllianceMember) AllianceMember {
	var seen []*Mob
	for a.Mob != nil {
		id, ownable := a.Mob.ownerReference()
		if !ownable {
			break
		}
		if id == uuid.Nil || slices.Contains(seen, a.Mob) {
			return AllianceMember{}
		}
		seen = append(seen, a.Mob)
		a = lookup(id)
	}
	return a
}

func (m *Mob) ownerReference() (uuid.UUID, bool) {
	switch {
	case m.Type == TypeVex:
		return m.VexOwnerUUID(), true
	case m.Type == TypeWolf || m.Type == TypeCat || m.Type == TypeParrot || IsNautilus(m.Type):
		return m.Tamable.Owner, true
	case IsEquine(m.Type):
		return m.Horse.Owner, true
	default:
		return uuid.Nil, false
	}
}

func (f *EvokerFangs) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	half := FangsWidth / 2
	return f.X - half, f.Y, f.Z - half, f.X + half, f.Y + FangsHeight, f.Z + half
}
