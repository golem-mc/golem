package raid

import (
	"math"
	"math/rand"
)

type Raids struct {
	level  Level
	raids  map[int]*Raid
	nextID int
	tick   int
	dirty  bool
}

func New(level Level) *Raids {
	return &Raids{level: level, raids: map[int]*Raid{}, nextID: 1, dirty: true}
}

func (rs *Raids) Dirty() bool { return rs.dirty }

func (rs *Raids) MarkSaved() { rs.dirty = false }

func (rs *Raids) All() map[int]*Raid { return rs.raids }

func (rs *Raids) Tick(enabled bool) {
	rs.tick++
	for id, r := range rs.raids {
		if !enabled {
			r.Stop()
		}
		if r.isStopped() {
			delete(rs.raids, id)
			rs.dirty = true
			continue
		}
		r.Tick()
		rs.dirty = true
	}
	if rs.tick%200 == 0 {
		rs.dirty = true
	}
}

func (rs *Raids) RaidAt(p Pos) *Raid {
	var best *Raid
	bestDist := float64(validRadiusSqr)
	for _, r := range rs.raids {
		if d := r.center.distSqr(p); r.active && d < bestDist {
			best, bestDist = r, d
		}
	}
	return best
}

func (rs *Raids) CreateOrExtend(p Player, omen int, at Pos, pois []Pos) *Raid {
	if p.Spectator {
		return nil
	}
	center := at
	if len(pois) > 0 {
		var sx, sy, sz float64
		for _, q := range pois {
			sx, sy, sz = sx+float64(q.X), sy+float64(q.Y), sz+float64(q.Z)
		}
		n := float64(len(pois))
		center = Pos{int(math.Floor(sx / n)), int(math.Floor(sy / n)), int(math.Floor(sz / n))}
	}
	r := rs.RaidAt(center)
	if r == nil {
		r = newRaid(rs.level, rs, center, rand.Int63())
		r.note(Trigger, 0, p.UUID)
	}
	if !r.started && !rs.contains(r) {
		rs.nextID++
		rs.raids[rs.nextID] = r
		r.id = rs.nextID
	}
	if !r.started || r.omenLevel < MaxOmenLevel {
		r.AbsorbOmen(p.UUID, omen, true)
	}
	rs.dirty = true
	return r
}

func (rs *Raids) Discard(r *Raid) {
	for id, o := range rs.raids {
		if o == r {
			delete(rs.raids, id)
			rs.dirty = true
		}
	}
}

func (rs *Raids) contains(r *Raid) bool {
	for _, o := range rs.raids {
		if o == r {
			return true
		}
	}
	return false
}

func CanJoin(raider Raider, canJoinRaid bool) bool {
	return raider.Alive() && canJoinRaid && raider.NoActionTicks() <= maxNoActionTicks
}

func (rs *Raids) Get(id int) *Raid { return rs.raids[id] }

func (r *Raid) ID() int { return r.id }

func (rs *Raids) IDOf(r *Raid) int {
	for id, o := range rs.raids {
		if o == r {
			return id
		}
	}
	return 0
}

func BadOmenTurns(difficulty uint8, inVillage bool, at *Raid) bool {
	return difficulty != difficultyPeaceful && inVillage && (at == nil || at.omenLevel < MaxOmenLevel)
}

func RaidOmenDue(remaining int32) bool { return remaining <= 1 }
