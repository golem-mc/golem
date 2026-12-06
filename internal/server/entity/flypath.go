package entity

import (
	"math"
	"sync"
)

const (
	flyPathWeight = 1.5
	flyNodeAbove  = 1.0
)

type flyMaluses struct {
	fire, fireNeighbour, water, waterBorder, cocoa, fence float64
	damaging, damagingNeighbour                           float64
	pathLength                                            int
}

var (
	beeFlight = flyMaluses{fire: -1, fireNeighbour: 16, water: -1, waterBorder: 16, cocoa: -1, fence: -1,
		damaging: -1, damagingNeighbour: 8, pathLength: 48}
	parrotFlight = flyMaluses{fire: -1, fireNeighbour: -1, water: 8, waterBorder: 8, cocoa: -1, fence: -1,
		damaging: -1, damagingNeighbour: 8, pathLength: 16}
	allayFlight = flyMaluses{fire: 16, fireNeighbour: 8, water: 8, waterBorder: 8, cocoa: 0, fence: -1,
		damaging: -1, damagingNeighbour: 8, pathLength: 48}
)

type flyStep struct {
	d    [3]int32
	need [][3]int32
}

var flySteps = buildFlySteps()

func buildFlySteps() []flyStep {
	order := [][3]int32{
		{0, 0, 1}, {-1, 0, 0}, {1, 0, 0}, {0, 0, -1}, {0, 1, 0}, {0, -1, 0},
		{0, 1, 1}, {-1, 1, 0}, {1, 1, 0}, {0, 1, -1},
		{0, -1, 1}, {-1, -1, 0}, {1, -1, 0}, {0, -1, -1},
		{1, 0, -1}, {1, 0, 1}, {-1, 0, -1}, {-1, 0, 1},
		{1, 1, -1}, {1, 1, 1}, {-1, 1, -1}, {-1, 1, 1},
		{1, -1, -1}, {1, -1, 1}, {-1, -1, -1}, {-1, -1, 1},
	}
	steps := make([]flyStep, len(order))
	for i, d := range order {
		steps[i].d = d
		for mask := 1; mask < 8; mask++ {
			var part [3]int32
			for axis := range 3 {
				if mask>>axis&1 == 1 {
					part[axis] = d[axis]
				}
			}
			if part != d && part != [3]int32{} {
				steps[i].need = append(steps[i].need, part)
			}
		}
	}
	return steps
}

func flyCellMalus(w World, f *flyMaluses, x, y, z int32) (malus float64, ok bool) {
	state := w.BlockAt(x, y, z)
	switch blockPathType(state) {
	case pathWater:
		return priced(f.water)
	case pathBlockedType, pathLeaves, pathTrapdoor, pathLava:
		return 0, false
	case pathFence:
		return priced(f.fence)
	case pathFire:
		return priced(f.fire)
	case pathDamaging:
		return priced(f.damaging)
	case pathCocoa:
		return priced(f.cocoa)
	case pathDamageCautious:
		return 0, true
	}
	if len(blockBoxes(state)) != 0 {
		return 0, false
	}
	below := w.BlockAt(x, y-1, z)
	switch blockPathType(below) {
	case pathFire, pathLava:
		return priced(f.fire)
	case pathDamaging:
		return priced(f.damaging)
	case pathCocoa:
		return priced(f.cocoa)
	case pathFence:
		return priced(f.fence)
	}
	if len(blockBoxes(below)) != 0 {
		malus++
	}
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			for dz := int32(-1); dz <= 1; dz++ {
				if dx == 0 && dz == 0 {
					continue
				}
				switch blockPathType(w.BlockAt(x+dx, y+dy, z+dz)) {
				case pathDamaging:
					return priced(f.damagingNeighbour)
				case pathFire, pathLava:
					return priced(f.fireNeighbour)
				case pathWater:
					return priced(f.waterBorder)
				case pathDamageCautious:
					return 0, true
				}
			}
		}
	}
	return malus, true
}

func priced(p float64) (float64, bool) {
	return max(p, 0), p >= 0
}

type flyNode struct {
	cell         Waypoint
	epoch        uint32
	g, h, walked float64
	from         *flyNode
	malus        float64
	evaluated    bool
	accepted     bool
	open, closed bool
	price        float64
}

type flySearch struct {
	nodeGrid[flyNode]
	w        World
	f        *flyMaluses
	to       Waypoint
	nodes    map[Waypoint]*flyNode
	open     frontier
	count    int
	best     *flyNode
	bestAway float64
}

var flySearchPool = sync.Pool{New: func() any { return &flySearch{nodes: map[Waypoint]*flyNode{}} }}

func (s *flySearch) nodeAt(c Waypoint) *flyNode {
	if n := s.inside(c); n != nil {
		if n.epoch != s.epoch {
			*n = flyNode{cell: c, epoch: s.epoch}
		}
		return n
	}
	n, seen := s.nodes[c]
	if !seen {
		n = &flyNode{cell: c}
		s.nodes[c] = n
	}
	return n
}

func (s *flySearch) node(c Waypoint) *flyNode {
	n := s.nodeAt(c)
	if !n.evaluated {
		n.evaluated = true
		n.malus, n.accepted = flyCellMalus(s.w, s.f, c.X, c.Y, c.Z)
	}
	return n
}

func (s *flySearch) accepted(c Waypoint, d [3]int32) *flyNode {
	n := s.node(Waypoint{c.X + d[0], c.Y + d[1], c.Z + d[2]})
	if !n.accepted {
		return nil
	}
	return n
}

func (s *flySearch) consider(n *flyNode, away float64) {
	if away < s.bestAway {
		s.best, s.bestAway = n, away
	}
}

func (s *flySearch) push(n *flyNode) {
	s.count++
	n.open = true
	n.price = n.g + n.h
	s.open.push(openCell{cell: n.cell, price: n.price, order: s.count})
}

func (s *flySearch) pop() *flyNode {
	for len(s.open) > 0 {
		top := s.open.pop()
		if n := s.nodeAt(top.cell); !n.closed && n.price == top.price {
			return n
		}
	}
	return nil
}

func flyPathFind(w World, f *flyMaluses, from, to Waypoint, reach int32, budget int) ([]Waypoint, bool) {
	length := float64(f.pathLength)
	s := flySearchPool.Get().(*flySearch)
	s.w, s.f, s.to, s.bestAway = w, f, to, math.Inf(1)
	s.prepare(from, nodeGridMaxRange)
	start := s.nodeAt(from)
	start.evaluated, start.accepted = true, true
	start.h = distanceTo(from, to)
	s.consider(start, start.h)
	s.push(start)
	reached := false
	for visited := 1; visited < budget; visited++ {
		cur := s.pop()
		if cur == nil {
			break
		}
		cur.closed = true
		if manhattan(cur.cell, to) <= reach {
			reached = true
			break
		}
		if distanceTo(cur.cell, from) >= length {
			continue
		}
	steps:
		for _, st := range flySteps {
			n := s.accepted(cur.cell, st.d)
			if n == nil || n.closed {
				continue
			}
			for _, d := range st.need {
				if s.accepted(cur.cell, d) == nil {
					continue steps
				}
			}
			dist := distanceTo(cur.cell, n.cell)
			walked := cur.walked + dist
			g := cur.g + dist + n.malus
			if walked >= length || n.open && g >= n.g {
				continue
			}
			n.from, n.g, n.walked = cur, g, walked
			away := distanceTo(n.cell, to)
			s.consider(n, away)
			n.h = away * flyPathWeight
			s.push(n)
		}
	}
	var path []Waypoint
	for n := s.best; n != nil && n != start; n = n.from {
		path = append(path, n.cell)
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	keep := len(s.nodes) <= scratchKeep
	clear(s.nodes)
	s.open = s.open[:0]
	s.w, s.f, s.best, s.count = nil, nil, nil, 0
	if keep {
		flySearchPool.Put(s)
	}
	return path, reached
}

func (m *Mob) seekToFlyPath(w World, x, y, z, speedFactor float64, reach int32, nodeFactor float64) (held, reached bool) {
	o := m.navOf()
	o.nav.speedFactor = speedFactor
	end := cellAt(x, y, z)
	if len(o.nav.path) > 0 && o.nav.end == end {
		return true, o.nav.flyReached
	}
	feet := cellAt(o.X, o.Y+0.5, o.Z)
	f := m.kind().flyPath
	if o.nav.waterFree {
		free := *f
		free.water = 0
		f = &free
	}
	path, reached := flyPathFind(w, f, feet, end, reach, int(float64(f.pathLength*16)*nodeFactor))
	o.nav.flyReached = reached
	o.moveTo(path, end, speedFactor)
	return len(path) > 0, reached
}

func (m *Mob) flightOn() bool {
	o := m.navOf()
	return o.nav.flyActive || len(o.nav.path) > 0
}

func (m *Mob) flyFollowPath() {
	o := m.navOf()
	if len(o.nav.path) == 0 || m.Bee.mem.pollinating {
		return
	}
	o.nav.navTick++
	node := o.nav.path[0]
	reach := m.BbWidth() / 2
	if m.BbWidth() <= 0.75 {
		reach = 0.75 - m.BbWidth()/2
	}
	if math.Abs(o.X-(float64(node.X)+0.5)) < reach && math.Abs(o.Z-(float64(node.Z)+0.5)) < reach &&
		math.Abs(o.Y-float64(node.Y)) < flyNodeAbove {
		o.nav.advance()
	}
	if len(o.nav.path) > 0 {
		o.stuckStep()
	}
	if len(o.nav.path) == 0 {
		o.nav.flyActive = false
		return
	}
	next := o.nav.path[0]
	o.nav.flyActive = true
	o.nav.flyTimeout = flyOrderMin
	o.nav.flyX, o.nav.flyY, o.nav.flyZ = float64(next.X)+0.5, float64(next.Y), float64(next.Z)+0.5
}
