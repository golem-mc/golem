package entity

import (
	"cmp"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type MobIdentities interface{ MobUUID(*Mob) uuid.UUID }

type wardenSuspect struct {
	uuid   uuid.UUID
	id     int32
	anger  int
	player bool
	mob    *Mob
}

func (m *Mob) WardenClientAnger() int { return m.Warden.clientAnger }

func (m *Mob) wardenSuspect(t *tickView, id int32) (wardenSuspect, Player, bool) {
	for _, p := range t.players {
		if p.EntityID == id {
			s, ok := m.wardenCheck(t, p, p.width(), nil)
			return s, p, ok
		}
	}
	o := t.mobByID(id)
	if o == nil {
		return wardenSuspect{}, Player{}, false
	}
	s, p, ok := m.wardenCheckMob(t, o)
	if ok && m.WardenIdentities != nil {
		s.uuid, p.UUID = m.WardenIdentities.MobUUID(o), m.WardenIdentities.MobUUID(o)
	}
	return s, p, ok
}

func (m *Mob) wardenCheckMob(t *tickView, o *Mob) (wardenSuspect, Player, bool) {
	if o == m || !o.Alive() || o.Type == TypeWarden {
		return wardenSuspect{}, Player{}, false
	}
	p := o.asTarget()
	s, ok := m.wardenCheck(t, p, o.BbWidth(), o)
	return s, p, ok
}

func (m *Mob) wardenCheck(t *tickView, p Player, width float64, o *Mob) (wardenSuspect, bool) {
	if !p.Huntable || p.Dead || p.Creative || p.Spectator || m.Team != "" && m.Team == p.Team {
		return wardenSuspect{}, false
	}
	hw := width / 2
	if !t.w.InBorderBox(p.X-hw, p.Z-hw, p.X+hw, p.Z+hw) {
		return wardenSuspect{}, false
	}
	return wardenSuspect{id: p.EntityID, uuid: p.UUID, player: o == nil, mob: o}, true
}

func (m *Mob) wardenSortAnger() {
	slices.SortStableFunc(m.Warden.anger, func(a, b wardenSuspect) int {
		if (a.anger >= 80) != (b.anger >= 80) {
			if a.anger >= 80 {
				return -1
			}
			return 1
		}
		if a.player != b.player {
			if a.player {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.anger, a.anger)
	})
}

func (m *Mob) wardenActiveAnger() int {
	highest := 0
	for _, s := range m.Warden.anger {
		if s.id == 0 {
			continue
		}
		if m.TargetID != 0 {
			if s.id == m.TargetID {
				return s.anger
			}
			continue
		}
		highest = max(highest, s.anger)
	}
	return highest
}

func (m *Mob) wardenAngerSound() registry.Sound {
	switch anger := m.wardenActiveAnger(); {
	case anger >= 80:
		return registry.SoundEntityWardenAngry
	case anger >= 40:
		return registry.SoundEntityWardenAgitated
	default:
		return registry.SoundEntityWardenAmbient
	}
}

func (m *Mob) wardenIncreaseAnger(t *tickView, id int32, amount int, sound bool) {
	s, p, ok := m.wardenSuspect(t, id)
	if m.NoAI || !ok {
		return
	}
	state := &m.Warden
	if state.digCooldown > 0 {
		state.digCooldown = wardenDigCooldown
	}
	found := false
	for i := range state.anger {
		old := &state.anger[i]
		if old.id == id || old.id == 0 && old.uuid == p.UUID {
			s.anger = min(150, old.anger+amount)
			if old.id == 0 {
				s.anger = old.anger + min(150, amount)
			}
			*old, found = s, true
			break
		}
	}
	if !found {
		s.anger = min(150, amount)
		state.anger = append(state.anger, s)
	}
	m.wardenSortAnger()
	if s.player && s.anger >= 80 {
		if target, _, valid := m.wardenSuspect(t, m.TargetID); !valid || !target.player {
			m.SetMetadataTargetID(0)
		}
	}
	if sound && state.Pose != protocol.PoseRoaring {
		sound := registry.SoundEntityWardenListening
		if m.wardenActiveAnger() >= 40 {
			sound = registry.SoundEntityWardenListeningAngry
		}
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: sound, Volume: 10, Pitch: 1})
	}
}

type wardenHurt struct {
	id     int32
	direct bool
}

func (m *Mob) noteWardenHurt(id int32, direct bool) {
	if m.Type == TypeWarden && !m.NoAI && !m.wardenUnderground() && id != 0 {
		m.Warden.hurt = append(m.Warden.hurt, wardenHurt{id, direct})
	}
}

func (m *Mob) wardenAngerTick(t *tickView) {
	state := &m.Warden
	if m.Age%20 != 0 {
		return
	}
	state.conversionDelay--
	convert := state.conversionDelay <= 0
	if convert {
		state.conversionDelay = 2
	}
	kept := state.anger[:0]
	for _, s := range state.anger {
		if s.id == 0 && convert {
			for _, p := range t.players {
				if p.UUID == s.uuid {
					s.id, s.player = p.EntityID, true
					break
				}
			}
			if s.id == 0 && m.WardenIdentities != nil {
				for _, o := range t.others {
					if m.WardenIdentities.MobUUID(o) == s.uuid {
						s.id, s.mob = o.ID, o
						break
					}
				}
			}
		}
		if s.id != 0 {
			resolved, _, valid := m.wardenSuspect(t, s.id)
			if !valid {
				present := t.mobByID(s.id) != nil
				for _, p := range t.players {
					present = present || p.EntityID == s.id
				}
				if present || s.mob != nil && !s.mob.Alive() {
					continue
				}
				s.id, s.mob = 0, nil
			} else {
				resolved.anger = s.anger
				s = resolved
			}
		}
		s.anger--
		if s.anger > 0 {
			kept = append(kept, s)
		}
	}
	state.anger = kept
	m.wardenSortAnger()
	m.SetMetadataWardenClientAnger(m.wardenActiveAnger())
}

func (m *Mob) wardenAngerFields(c mobCodec) {
	s := &m.Warden
	if c.load {
		s.anger = nil
		s.hurt = nil
		m.SetMetadataWardenClientAnger(0)
		s.conversionDelay = m.Rand.Intn(3)
	}
	c.field("anger", c.built(func() nbt.Tag {
		list := nbt.List{Elem: nbt.TypeCompound}
		for _, suspect := range s.anger {
			if suspect.uuid != uuid.Nil {
				entry := nbt.NewOrderedCompound(2)
				entry.Set("uuid", nbt.UUIDToIntArray(suspect.uuid))
				entry.Set("anger", nbt.Int(suspect.anger))
				list.Items = append(list.Items, entry)
			}
		}
		anger := nbt.NewOrderedCompound(1)
		if len(list.Items) > 0 {
			anger.Set("suspects", list)
		}
		return anger
	}), func(t nbt.Tag) {
		anger, _ := nbt.CompoundView(t)
		list, _ := nbt.Get[nbt.List](anger, "suspects")
		for _, item := range list.Items {
			entry, ok := nbt.CompoundView(item)
			if !ok {
				s.anger = nil
				return
			}
			id, validUUID := nbt.UUIDField(entry, "uuid")
			value, validInt := nbt.IntValue(entry["anger"])
			if !validUUID || !validInt || value < 0 {
				s.anger = nil
				return
			}
			s.anger = append(s.anger, wardenSuspect{uuid: id, anger: int(value)})
		}
	})
}
