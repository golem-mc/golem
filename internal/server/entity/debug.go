package entity

import (
	"fmt"
	"reflect"
)

type DebugBee struct {
	Hive             *[3]int32
	Flower           *[3]int32
	TravelTicks      int32
	BlacklistedHives [][3]int32
}

type DebugBreeze struct {
	AttackTarget *int32
	JumpTarget   *[3]int32
}

type DebugGoal struct {
	Priority int32
	Running  bool
	Name     string
}

type DebugPath struct {
	Reached         bool
	NextNodeIndex   int32
	Target          Waypoint
	Nodes           []Waypoint
	MaxNodeDistance float32
}

type DebugBrain struct {
	Name          string
	Profession    string
	XP            int32
	Health        float32
	MaxHealth     float32
	Inventory     string
	WantsGolem    bool
	AngerLevel    int32
	Activities    []string
	Behaviors     []string
	Memories      []string
	Gossips       []string
	POIs          [][3]int32
	PotentialPOIs [][3]int32
}

func (m *Mob) DebugBee() (DebugBee, bool) {
	if m.Type != TypeBee {
		return DebugBee{}, false
	}
	b := &m.Bee.mem
	out := DebugBee{TravelTicks: int32(b.stayOut)}
	if b.hasHive {
		h := b.hive
		out.Hive = &h
	}
	if b.hasFlower {
		f := b.flower
		out.Flower = &f
	}
	if len(b.blacklist) > 0 {
		out.BlacklistedHives = append([][3]int32(nil), b.blacklist...)
	}
	return out, true
}

func (m *Mob) DebugBreeze() (DebugBreeze, bool) {
	if m.Type != TypeBreeze {
		return DebugBreeze{}, false
	}
	var out DebugBreeze
	if m.TargetID != 0 {
		id := m.TargetID
		out.AttackTarget = &id
	}
	if m.Breeze.hasJumpTarget {
		jt := [3]int32{m.Breeze.jumpTarget.X, m.Breeze.jumpTarget.Y, m.Breeze.jumpTarget.Z}
		out.JumpTarget = &jt
	}
	return out, true
}

func (m *Mob) DebugGoals() []DebugGoal {
	if len(m.ai.goals) == 0 {
		return nil
	}
	out := make([]DebugGoal, 0, len(m.ai.goals))
	for _, g := range m.ai.goals {
		name := ""
		if g.Goal != nil {
			t := reflect.TypeOf(g.Goal)
			if t.Kind() == reflect.Pointer {
				t = t.Elem()
			}
			name = t.Name()
		}
		out = append(out, DebugGoal{
			Priority: int32(g.priority),
			Running:  m.ai.isRunning(g.Goal),
			Name:     name,
		})
	}
	return out
}

func (m *Mob) DebugPath() (DebugPath, bool) {
	if len(m.nav.path) == 0 {
		return DebugPath{}, false
	}
	nodes := make([]Waypoint, len(m.nav.path))
	copy(nodes, m.nav.path)
	target := m.nav.end
	if target == (Waypoint{}) {
		target = nodes[len(nodes)-1]
	}
	maxDist := float32(0.5)
	if m.kin != nil && m.kin.width > 0.75 {
		maxDist = float32(m.kin.width / 2)
	}
	return DebugPath{
		Target:          target,
		Nodes:           nodes,
		MaxNodeDistance: maxDist,
	}, true
}

func (m *Mob) DebugBrain() (DebugBrain, bool) {
	switch m.Type {
	case TypeVillager, TypeWarden, TypePiglin, TypePiglinBrute, TypeHoglin, TypeZoglin,
		TypeAxolotl, TypeFrog, TypeGoat, TypeAllay, TypeBreeze, TypeCamel, TypeSniffer,
		TypeArmadillo, TypeCreaking, TypeHappyGhast, TypeCopperGolem:
	default:
		return DebugBrain{}, false
	}
	out := DebugBrain{
		Name:       fmt.Sprintf("%s#%d", m.Type.Name(), m.ID),
		Health:     float32(m.Health),
		MaxHealth:  float32(m.MaxHealth),
		AngerLevel: -1,
	}
	switch m.Type {
	case TypeVillager:
		out.Profession = m.Villager.Profession
		out.XP = m.VillagerXp
		if m.vb.home != nil {
			out.POIs = append(out.POIs, [3]int32{m.vb.home.X, m.vb.home.Y, m.vb.home.Z})
		}
		if m.vb.jobSite != nil {
			out.POIs = append(out.POIs, [3]int32{m.vb.jobSite.X, m.vb.jobSite.Y, m.vb.jobSite.Z})
		}
		if m.vb.meetingPoint != nil {
			out.POIs = append(out.POIs, [3]int32{m.vb.meetingPoint.X, m.vb.meetingPoint.Y, m.vb.meetingPoint.Z})
		}
		if m.vb.potentialJobSite != nil {
			out.PotentialPOIs = append(out.PotentialPOIs, [3]int32{m.vb.potentialJobSite.X, m.vb.potentialJobSite.Y, m.vb.potentialJobSite.Z})
		}
	case TypeWarden:
		out.AngerLevel = int32(m.Warden.clientAnger)
	}
	return out, true
}
