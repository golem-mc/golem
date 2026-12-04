package entity

import (
	"github.com/golem-mc/golem/registry"
)

const TypePufferfish = registry.EntityTypePufferfish

func init() {
	kinds[TypePufferfish] = &kind{
		name: "Pufferfish", width: 0.7, height: 0.7, eyeHeight: 0.455,
		maxHealth: 3, speed: 0.7, water: true,
		sounds: MobSounds{
			Hurt:  registry.SoundEntityPufferFishHurt,
			Death: registry.SoundEntityPufferFishDeath,
		},
		ambientInterval: 120,
	}
	mobTracking[TypePufferfish] = tracking{rangeChunks: 4, updateInterval: 3}
}

const (
	PuffSmall = 0
	PuffMid   = 1
	PuffFull  = 2
)

const (
	puffFullAfter   = 40
	puffDeflateFull = 60
	puffDeflateMid  = 100
	puffScanGrow    = 2.0
	puffStingGrow   = 0.3
)

var puffScale = [3]float64{0.5, 0.7, 1.0}

type pufferState struct {
	state                   int
	inflateCounter, deflate int
}

func (m *Mob) PuffState() int { return m.puffer.state }

func (m *Mob) SetPuffState(s int) { m.SetMetadataPufferState(max(0, min(s, PuffFull))) }

func scaryTo(o *Mob) bool {
	return o.Alive() && !registry.EntityType(o.TypeID()).InTag(registry.EntityTypeTagIDNotScaryForPufferfish)
}

const maxShulkerShell = 3

func (g *pushGrid) pufferQueryBox(reach AABB) AABB {
	if g.shellWide > 0 {
		return reach.Inflate(maxShulkerShell)
	}
	return reach
}

func (m *Mob) scaryIn(window SectionWindow, reach AABB, o *Mob) bool {
	return o != m && window.holds(o) && o.mobBox().Crosses(reach) && scaryTo(o)
}

func NewSectionWindowOf(box AABB) SectionWindow {
	b := box.Bounds()
	return NewSectionWindow(b[0], b[3], b[1], b[4], b[2], b[5])
}

func (m *Mob) anyScaryMob(t *tickView, grow float64) bool {
	reach := m.mobBox().Inflate(grow)
	window := NewSectionWindowOf(reach)
	if g := m.push; g != nil {
		return g.anyInBox(g.pufferQueryBox(reach), window, func(o *Mob) bool {
			return m.scaryIn(window, reach, o)
		})
	}
	for _, o := range t.others {
		if m.scaryIn(window, reach, o) {
			return true
		}
	}
	return false
}

func (m *Mob) scaryPlayerNear(t *tickView, grow float64) bool {
	box := m.mobBox()
	for i := range t.players {
		p := &t.players[i]
		if p.Creative || p.Spectator {
			continue
		}
		pw, ph, _ := p.box()
		if p.X+pw/2 > box.minX-grow && p.X-pw/2 < box.maxX+grow &&
			p.Z+pw/2 > box.minZ-grow && p.Z-pw/2 < box.maxZ+grow &&
			p.Y+ph > box.minY-grow && p.Y < box.maxY+grow {
			return true
		}
	}
	return false
}

func (m *Mob) setPuff(state int, sound registry.Sound, events []MobEvent) []MobEvent {
	m.SetMetadataPufferState(state)
	return append(events, MobEvent{Mob: m, Kind: MobSounded, SoundID: sound,
		Volume: m.SoundVolume(), Pitch: m.VoicePitch()})
}

func (m *Mob) pufferStep(t *tickView, events []MobEvent) []MobEvent {
	p := &m.puffer
	if p.inflateCounter > 0 {
		if p.state == PuffSmall {
			events = m.setPuff(PuffMid, registry.SoundEntityPufferFishBlowUp, events)
		} else if p.inflateCounter > puffFullAfter && p.state == PuffMid {
			events = m.setPuff(PuffFull, registry.SoundEntityPufferFishBlowUp, events)
		}
		p.inflateCounter++
	} else if p.state != PuffSmall {
		if p.deflate > puffDeflateFull && p.state == PuffFull {
			events = m.setPuff(PuffMid, registry.SoundEntityPufferFishBlowOut, events)
		} else if p.deflate > puffDeflateMid && p.state == PuffMid {
			events = m.setPuff(PuffSmall, registry.SoundEntityPufferFishBlowOut, events)
		}
		p.deflate++
	}
	return m.pufferStings(t, events)
}

func (m *Mob) pufferStings(t *tickView, events []MobEvent) []MobEvent {
	p := &m.puffer
	if p.state == PuffSmall {
		return events
	}
	damage := float64(1 + p.state)
	reach := m.mobBox().Inflate(puffStingGrow)
	window := NewSectionWindowOf(reach)
	others := t.others
	if g := m.push; g != nil {
		others = g.gatherBox(g.pufferQueryBox(reach))
		sortSnapshot(others)
	}
	for _, o := range others {
		if m.scaryIn(window, reach, o) {
			events = append(events, MobEvent{Mob: m, Kind: MobAttackedPlayer, Damage: damage,
				Player: o.asTarget(), Touch: true, Puff: p.state})
		}
	}
	return events
}

type pufferGoal struct{ m *Mob }

func (g *pufferGoal) Priority() int    { return 1 }
func (g *pufferGoal) Flags() GoalFlags { return 0 }

func (g *pufferGoal) CanStart(t *tickView) bool {
	return g.m.scaryPlayerNear(t, puffScanGrow) || g.m.anyScaryMob(t, puffScanGrow)
}

func (g *pufferGoal) Start(*tickView) {
	g.m.puffer.inflateCounter, g.m.puffer.deflate = 1, 0
}

func (g *pufferGoal) ShouldContinue(t *tickView) bool { return g.CanStart(t) }
func (g *pufferGoal) Tick(*tickView)                  {}
func (g *pufferGoal) Stop(*tickView)                  { g.m.puffer.inflateCounter = 0 }
func (g *pufferGoal) RequiresEveryTick() bool         { return false }

func pufferfishGoals(m *Mob) []Goal {
	return []Goal{
		&fishPanicGoal{m: m},
		&pufferGoal{m: m},
		&fishAvoidGoal{m: m},
		&fishSwimGoal{m: m},
	}
}
