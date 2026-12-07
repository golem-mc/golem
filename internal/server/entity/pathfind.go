package entity

import (
	"math"
	"sync"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

type footprint struct {
	flatDistance                                                 bool
	fw, fh                                                       int32
	width, height                                                float64
	jumpHeight                                                   float64
	overFences                                                   bool
	floats                                                       bool
	maxFall                                                      int32
	fireMalus, nearFireMalus, lavaMalus                          float64
	waterMalus, waterBorderMalus                                 float64
	railMalus                                                    float64
	leavesMalus                                                  float64
	damageMalus, nearDamageMalus, cautiousMalus, powderSnowMalus float64
	trapdoorMalus                                                float64
	onPowderSnowMalus                                            float64
	openDoors                                                    bool

	amphibious bool

	lavaWalker bool

	leashed   bool
	home      Waypoint
	mobDistSq int64
}

const homeLeashSq = 1024

func (f *footprint) leashBlocks(x, y, z int32) bool {
	if !f.leashed {
		return false
	}
	d := homeDistSq(f.home, Waypoint{x, y, z})
	return d > homeLeashSq && d >= f.mobDistSq
}

func homeDistSq(a, b Waypoint) int64 {
	dx, dy, dz := int64(a.X-b.X), int64(a.Y-b.Y), int64(a.Z-b.Z)
	return dx*dx + dy*dy + dz*dz
}

func footprintOf(width, height float64) footprint {
	return footprint{
		fw:         int32(math.Floor(width + 1)),
		fh:         int32(math.Floor(height + 1)),
		width:      width,
		height:     height,
		jumpHeight: mobJumpHeight,
		maxFall:    defaultMaxFall,
		fireMalus:  16, nearFireMalus: 8, lavaMalus: -1,
		railMalus:   -1,
		leavesMalus: -1,
		damageMalus: -1, nearDamageMalus: 8, powderSnowMalus: -1,
		waterMalus: 8, waterBorderMalus: 8,
	}
}

type Waypoint struct{ X, Y, Z int32 }

type pathStep struct {
	dx, dy, dz int32
	cost       float64
}

const defaultMaxFall = 3

const maxPathFall = 64

var (
	pathStepsMu    sync.Mutex
	pathStepsCache = map[int32][]pathStep{}
)

// Leave the returned shared step list unchanged.
func pathStepsFor(maxFall int32, amphibious bool) []pathStep {
	maxFall = min(max(maxFall, 0), maxPathFall)
	key := maxFall
	if amphibious {
		key += maxPathFall + 1
	}
	pathStepsMu.Lock()
	defer pathStepsMu.Unlock()
	if steps, ok := pathStepsCache[key]; ok {
		return steps
	}
	diagonal := math.Sqrt2
	var steps []pathStep
	for _, horizontal := range []struct {
		dx, dz int32
		length float64
	}{
		{1, 0, 1}, {0, 1, 1}, {1, 1, diagonal},
		{-1, 0, 1}, {0, -1, 1}, {-1, -1, diagonal},
		{1, -1, diagonal}, {-1, 1, diagonal},
	} {
		for dy := int32(0); dy >= -maxFall; dy-- {
			steps = append(steps, pathStep{horizontal.dx, dy, horizontal.dz, horizontal.length + 0.1*float64(-dy)})
			if dy == 0 {
				steps = append(steps, pathStep{horizontal.dx, 1, horizontal.dz, horizontal.length + 0.4})
			}
		}
	}
	if amphibious {
		steps = append(steps, pathStep{0, 1, 0, 1}, pathStep{0, -1, 0, 1})
	}
	pathStepsCache[key] = steps
	return steps
}

func footprintClear(w World, f footprint, x, y, z int32) (clear, floored bool) {
	for dx := int32(0); dx < f.fw; dx++ {
		for dz := int32(0); dz < f.fw; dz++ {
			col, row := x+dx, z+dz
			for dy := int32(0); dy < f.fh; dy++ {
				if f.blocksBody(w.BlockAt(col, y+dy, row)) {
					return false, false
				}
			}
			if f.amphibious && rules.IsWater(w.BlockAt(col, y, row)) {
				floored = true
				continue
			}
			if rules.IsWater(w.BlockAt(col, y, row)) && rules.IsWater(w.BlockAt(col, y+1, row)) {
				return false, false
			}
			if !floored && floorsFeet(w.BlockAt(col, y-1, row)) {
				floored = true
			}
			if !floored && f.floats && rules.IsWater(w.BlockAt(col, y, row)) {
				floored = true
			}
			if !floored && f.lavaWalker && lavaSurface(w, col, y, row) {
				floored = true
			}
		}
	}
	return true, floored
}

var pathfindableOpenBlocks = registry.BlocksOf(func(b registry.Block) bool {
	switch b {
	case registry.BlockTurtleEgg, registry.BlockRepeater, registry.BlockComparator,
		registry.BlockDaylightDetector, registry.BlockSculkShrieker,
		registry.BlockAmethystCluster, registry.BlockLargeAmethystBud,
		registry.BlockMediumAmethystBud, registry.BlockSmallAmethystBud,
		registry.BlockMossCarpet, registry.BlockPaleMossCarpet,
		registry.BlockLadder, registry.BlockScaffolding, registry.BlockPitcherCrop,
		registry.BlockHoneyBlock:
		return true
	}
	return b.InTag(registry.TagIDWoolCarpets) || b.InTag(registry.TagIDCandles)
})

func pathfindableOpen(state uint16) bool {
	if int(state) >= registry.StateCount {
		return false
	}
	block := registry.BlockOf(state)
	if block == registry.BlockSnow {
		layers, _ := registry.StateInt(state, registry.PropLayers)
		return layers < 5
	}
	return pathfindableOpenBlocks[block]
}

func floorsFeet(state uint16) bool {
	return blockExtent(state) != 0 && !pathfindableOpen(state) || registry.BlockOf(state) == registry.BlockPowderSnow
}

func walkableAt(w World, f footprint, x, y, z int32) bool {
	clear, _ := footprintClear(w, f, x, y, z)
	return clear && (floorsFeet(w.BlockAt(x, y-1, z)) || f.lavaWalker && lavaSurface(w, x, y, z) ||
		f.amphibious && rules.IsWater(w.BlockAt(x, y, z)))
}

func lavaSurface(w World, x, y, z int32) bool {
	return rules.IsLavaSource(w.BlockAt(x, y, z)) && registry.BlockOf(w.BlockAt(x, y+1, z)) != registry.BlockLava
}

const (
	pathClear = iota
	pathFire
	pathNearFire
	pathLava
	pathWater
	pathRail
	pathCocoa
	pathPowderSnow
	pathDamageCautious
	pathDamaging
	pathNearDamaging
	pathTrapdoorTop
	pathOnTopOfPowderSnow
	pathWaterBorder
	pathBlockedType
	pathLeaves
	pathFence
	pathTrapdoor
	pathDoorOpen
	pathDoorWoodClosed
	pathDoorIronClosed
	pathStickyHoney
)

const bigMobsCloseToDanger = 4

func burningBlock(state uint16) bool {
	if state == 0 {
		return false
	}
	_, lit := rules.CampfireDamage(state)
	return rules.IsFire(state) || registry.BlockOf(state) == registry.BlockMagmaBlock || registry.BlockOf(state) == registry.BlockLavaCauldron || lit
}

func blockPathType(state uint16) int {
	if int(state) >= registry.StateCount {
		return pathClear
	}
	return int(blockPathTypes[state])
}

var blockPathTypes = func() *[registry.StateCount]uint8 {
	var types [registry.StateCount]uint8
	for state := range uint16(registry.StateCount) {
		types[state] = uint8(classifyBlockPathType(state))
	}
	return &types
}()

func classifyBlockPathType(state uint16) int {
	if state == 0 {
		return pathClear
	}
	if isTrapdoorPathType(state) {
		return pathTrapdoor
	}
	if registry.BlockOf(state) == registry.BlockPowderSnow {
		return pathPowderSnow
	}
	block := registry.BlockOf(state)
	switch block {
	case registry.BlockCactus, registry.BlockSweetBerryBush:
		return pathDamaging
	case registry.BlockHoneyBlock:
		return pathStickyHoney
	case registry.BlockCocoa:
		return pathCocoa
	case registry.BlockPointedDripstone, registry.BlockSulfurSpike, registry.BlockWitherRose:
		return pathDamageCautious
	}
	if registry.BlockOf(state) == registry.BlockLava {
		return pathLava
	}
	if burningBlock(state) {
		return pathFire
	}
	switch doorKindOf(state) {
	case doorOpen:
		return pathDoorOpen
	case doorWoodClosed:
		return pathDoorWoodClosed
	case doorIronClosed:
		return pathDoorIronClosed
	}
	switch block {
	case registry.BlockRail, registry.BlockPoweredRail, registry.BlockDetectorRail, registry.BlockActivatorRail:
		return pathRail
	}
	if block.InGroup(registry.GroupLeaves) {
		return pathLeaves
	}
	if block.InGroup(registry.GroupFence|registry.GroupWall) ||
		block.InGroup(registry.GroupFenceGate) && !registry.StateBool(state, registry.PropOpen) {
		return pathFence
	}
	if !landPathfindable(state) {
		return pathBlockedType
	}
	if rules.IsWater(state) {
		return pathWater
	}
	return pathClear
}

var pathTrapdoors = registry.BlocksInGroup(registry.GroupTrapdoor)

func pathBlocked(state uint16) bool {
	return blockPathType(state) == pathBlockedType
}

func isTrapdoorPathType(state uint16) bool {
	b := registry.BlockOf(state)
	return pathTrapdoors[b] || b == registry.BlockLilyPad || b == registry.BlockBigDripleaf
}

func positionPathType(w World, x, y, z int32) int {
	if t := blockPathType(w.BlockAt(x, y, z)); t != pathClear {
		return t
	}
	belowState := w.BlockAt(x, y-1, z)
	if pathTrapdoors[registry.BlockOf(belowState)] {
		return pathTrapdoorTop
	}
	below := blockPathType(belowState)
	if below == pathFire || below == pathDamageCautious || below == pathDamaging || below == pathStickyHoney {
		return below
	}
	if below == pathPowderSnow {
		return pathOnTopOfPowderSnow
	}
	if below == pathLava || blockExtent(w.BlockAt(x, y-1, z)) == 0 {
		return pathClear
	}
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			for dz := int32(-1); dz <= 1; dz++ {
				if dx == 0 && dz == 0 {
					continue
				}
				s := w.BlockAt(x+dx, y+dy, z+dz)
				switch blockPathType(s) {
				case pathDamaging:
					return pathNearDamaging
				case pathFire, pathLava:
					return pathNearFire
				case pathWater:
					return pathWaterBorder
				case pathDamageCautious:
					return pathDamageCautious
				}
			}
		}
	}
	return pathClear
}

func (f *footprint) malusOfType(t int) float64 {
	switch t {
	case pathStickyHoney:
		return 8
	case pathFire:
		return f.fireMalus
	case pathNearFire:
		return f.nearFireMalus
	case pathLava:
		return f.lavaMalus
	case pathWater:
		return f.waterMalus
	case pathWaterBorder:
		return f.waterBorderMalus
	case pathRail:
		return f.railMalus
	case pathLeaves:
		return f.leavesMalus
	case pathDamageCautious:
		return f.cautiousMalus
	case pathDamaging:
		return f.damageMalus
	case pathNearDamaging:
		return f.nearDamageMalus
	case pathTrapdoorTop:
		return f.trapdoorMalus
	case pathPowderSnow:
		return f.powderSnowMalus
	case pathOnTopOfPowderSnow:
		return f.onPowderSnowMalus
	}
	return 0
}

const (
	amphibiousWalkableMalus    = 6
	amphibiousWaterBorderMalus = 4
)

func amphibiousOpenWater(w World, x, y, z int32) bool {
	if state := w.BlockAt(x, y, z); !rules.IsWater(state) || registry.CollisionShapeFull(state) {
		return false
	}
	for _, d := range [6][3]int32{{1, 0, 0}, {-1, 0, 0}, {0, 1, 0}, {0, -1, 0}, {0, 0, 1}, {0, 0, -1}} {
		if pathBlocked(w.BlockAt(x+d[0], y+d[1], z+d[2])) {
			return false
		}
	}
	return true
}

func (f *footprint) cellTypeMalus(w World, x, y, z int32) float64 {
	if f.amphibious {
		if state := w.BlockAt(x, y, z); rules.IsWater(state) && !registry.CollisionShapeFull(state) {
			if amphibiousOpenWater(w, x, y, z) {
				return 0
			}
			return amphibiousWaterBorderMalus
		}
		t := positionPathType(w, x, y, z)
		if t == pathWaterBorder {
			return amphibiousWaterBorderMalus
		}
		if below := w.BlockAt(x, y-1, z); t == pathClear && floorsFeet(below) && !isTrapdoorPathType(below) {
			return amphibiousWalkableMalus
		}
		return f.malusOfType(t)
	}
	return f.malusOfType(positionPathType(w, x, y, z))
}

func cellMalus(w World, f footprint, x, y, z int32) float64 {
	highest := 0.0
	for dx := int32(0); dx < f.fw; dx++ {
		for dy := int32(0); dy < f.fh; dy++ {
			for dz := int32(0); dz < f.fw; dz++ {
				if f.leashBlocks(x+dx, y+dy, z+dz) {
					return -1
				}
				m := f.cellTypeMalus(w, x+dx, y+dy, z+dz)
				if m < 0 {
					return m
				}
				highest = max(highest, m)
			}
		}
	}
	if f.fw > 1 && f.cellTypeMalus(w, x, y, z) < highest && bigMobsCloseToDanger < highest {
		return bigMobsCloseToDanger
	}
	return highest
}

func traversableAt(w World, f footprint, x, y, z int32) bool {
	clear, floored := footprintClear(w, f, x, y, z)
	return clear && floored
}

func (m *Mob) walkableCell(w World, x, z float64) bool {
	c := cellAt(x, math.Floor(m.Y), z)
	if c.Y <= w.MinY() || positionPathType(w, c.X, c.Y, c.Z) != pathClear {
		return false
	}
	below := blockPathType(w.BlockAt(c.X, c.Y-1, c.Z))
	return below != pathClear && below != pathWater && below != pathLava
}

func pathOpen(w World, f footprint, x, y, z int32) bool {
	for dy := range f.fh {
		state := w.BlockAt(x, y+dy, z)
		if blockExtent(state) != 0 && (f.leavesMalus < 0 || blockPathType(state) != pathLeaves) {
			return false
		}
	}
	return true
}

const mobJumpHeight = 1.125

var pathFences = registry.BlocksOf(func(b registry.Block) bool {
	return b.InTag(registry.TagIDFences) || b.InTag(registry.TagIDWalls) || b.InGroup(registry.GroupFenceGate)
})

func floorAt(w World, f footprint, cell Waypoint) float64 {
	if (f.floats || f.amphibious) && rules.IsWater(w.BlockAt(cell.X, cell.Y, cell.Z)) {
		return float64(cell.Y) + 0.5
	}
	if f.lavaWalker && lavaSurface(w, cell.X, cell.Y, cell.Z) {
		return float64(cell.Y) + striderLiquidTop
	}
	return float64(cell.Y-1) + blockExtent(w.BlockAt(cell.X, cell.Y-1, cell.Z))
}

type pathEvaluator struct {
	World
	footprint
	scratch     *pathScratch
	source      Waypoint
	sourceFloor float64
	sourceKnown bool
}

func (e *pathEvaluator) floorFrom(c Waypoint) float64 {
	if e.sourceKnown && e.source == c {
		return e.sourceFloor
	}
	return e.loadSourceFloor(c)
}

func (e *pathEvaluator) loadSourceFloor(c Waypoint) float64 {
	if e.scratch == nil {
		return floorAt(e.World, e.footprint, c)
	}
	n := e.geometry(c)
	v := e.floorCell(c, n)
	if n != nil {
		e.source, e.sourceFloor, e.sourceKnown = c, v, true
	}
	return v
}

func (e *pathEvaluator) geometry(c Waypoint) *pathCell {
	if e.scratch != nil {
		return e.scratch.geometry(c)
	}
	return nil
}

func (e *pathEvaluator) floorCell(c Waypoint, n *pathCell) float64 {
	if n == nil || n.geometryFlags&floorKnown == 0 {
		return e.loadFloor(c, n)
	}
	return n.floor
}

func (e *pathEvaluator) loadFloor(c Waypoint, n *pathCell) float64 {
	v := floorAt(e.World, e.footprint, c)
	if n != nil {
		n.floor = v
		n.geometryFlags |= floorKnown
	}
	return v
}

func (e *pathEvaluator) traversable(c Waypoint) bool {
	return e.traversableCell(c, e.geometry(c))
}

func (e *pathEvaluator) traversableCell(c Waypoint, n *pathCell) bool {
	if n == nil || n.geometryFlags&traversableKnown == 0 {
		return e.loadTraversable(c, n)
	}
	return n.geometryFlags&traversableValue != 0
}

func (e *pathEvaluator) loadTraversable(c Waypoint, n *pathCell) bool {
	v := traversableAt(e.World, e.footprint, c.X, c.Y, c.Z)
	if n != nil {
		if v {
			n.geometryFlags |= traversableValue
		}
		n.geometryFlags |= traversableKnown
	}
	return v
}

func (e *pathEvaluator) columnOpen(c Waypoint) bool {
	if e.scratch != nil {
		if n := e.scratch.geometry(c); n != nil {
			if n.geometryFlags&columnOpenKnown == 0 {
				if pathOpen(e.World, e.footprint, c.X, c.Y, c.Z) {
					n.geometryFlags |= columnOpenValue
				}
				n.geometryFlags |= columnOpenKnown
			}
			return n.geometryFlags&columnOpenValue != 0
		}
	}
	return pathOpen(e.World, e.footprint, c.X, c.Y, c.Z)
}

func (e *pathEvaluator) stepTaken(from Waypoint, s pathStep) bool {
	w, f := e.World, &e.footprint
	to := Waypoint{from.X + s.dx, from.Y + s.dy, from.Z + s.dz}
	if s.dx == 0 && s.dz == 0 {
		return amphibiousOpenWater(w, to.X, to.Y, to.Z) && e.traversable(to)
	}
	fromFloor := e.floorFrom(from)
	var geometry *pathCell
	if e.scratch != nil {
		geometry = e.scratch.geometryInside(to)
	}
	toFloor := e.floorCell(to, geometry)
	if toFloor-fromFloor > f.jumpHeight {
		return false
	}
	if !e.traversableCell(to, geometry) {
		return false
	}
	if s.dy == 1 && !f.overFences {
		if fenceAtLevel(w, *f, to.X, to.Y-1, to.Z) {
			return false
		}
	}
	if s.dy < -defaultMaxFall && !dropColumnOpen(w, *f, from, to) {
		return false
	}
	if s.dy == 1 && powderSnowAtLevel(w, *f, to.X, from.Y, to.Z) {
		return false
	}
	if s.dy == 1 && f.width < 1.0 {
		top := int32(math.Floor(toFloor + f.height - 0.002))
		for y := from.Y + f.fh; y <= top; y++ {
			if blockExtent(w.BlockAt(from.X, y, from.Z)) != 0 {
				return false
			}
		}
	}
	if s.dx != 0 && s.dz != 0 {
		if f.openDoors && doorInFootprint(w, *f, to.X, to.Y, to.Z) {
			return false
		}
		if !e.columnOpen(Waypoint{from.X + s.dx, from.Y, from.Z}) || !e.columnOpen(Waypoint{from.X, from.Y, from.Z + s.dz}) {
			return false
		}
		if s.dy != 0 &&
			(!e.columnOpen(Waypoint{from.X + s.dx, from.Y + s.dy, from.Z}) || !e.columnOpen(Waypoint{from.X, from.Y + s.dy, from.Z + s.dz})) {
			return false
		}
	}
	return true
}

func fenceAtLevel(w World, f footprint, x, y, z int32) bool {
	for dx := int32(0); dx < f.fw; dx++ {
		for dz := int32(0); dz < f.fw; dz++ {
			state := w.BlockAt(x+dx, y, z+dz)
			if pathFences[registry.BlockOf(state)] && !registry.StateBool(state, registry.PropOpen) {
				return true
			}
		}
	}
	return false
}

func powderSnowAtLevel(w World, f footprint, x, y, z int32) bool {
	snow := false
	for dx := int32(0); dx < f.fw; dx++ {
		for dy := int32(0); dy < f.fh; dy++ {
			for dz := int32(0); dz < f.fw; dz++ {
				state := w.BlockAt(x+dx, y+dy, z+dz)
				if f.blocksBody(state) {
					return false
				}
				snow = snow || registry.BlockOf(state) == registry.BlockPowderSnow
			}
		}
	}
	return snow
}

func dropColumnOpen(w World, f footprint, from, to Waypoint) bool {
	for y := to.Y + f.fh; y < from.Y+f.fh; y++ {
		if blockExtent(w.BlockAt(to.X, y, to.Z)) != 0 {
			return false
		}
	}
	return true
}

type openCell struct {
	cell  Waypoint
	price float64
	order int
}

type frontier []openCell

func (f frontier) Less(i, j int) bool {
	return f[i].price < f[j].price || f[i].price == f[j].price && f[i].order < f[j].order
}
func (f frontier) Swap(i, j int) { f[i], f[j] = f[j], f[i] }

func (m *Mob) maxPathLength() float64 {
	return max(16, m.followRange(), m.kind().pathLength)
}

// The caller must pass empty scratch space.
func (s *pathScratch) search(w World, f footprint, from Waypoint, targets []Waypoint, maxRange, reachRange int32) ([]Waypoint, int) {
	limit := max(maxRange, 16) * 16
	if !s.tiny {
		s.blocks.World = w
		w = &s.blocks
	}
	s.prepare(from, maxRange)
	evaluator := pathEvaluator{World: w, footprint: f}
	if s.side != 0 {
		evaluator.scratch = s
	}
	s.visit(from, from, 0)
	open := &s.open
	open.push(openCell{cell: from, price: f.nearestRemaining(from, targets)})
	var counter int
	startStandable := evaluator.traversable(from)
	best, bestAway := from, nearestDistance(from, targets)
	if !startStandable {
		bestAway = math.Inf(1)
	}
	steps := pathStepsFor(f.maxFall, f.amphibious)
	for opened := 0; len(*open) > 0; opened++ {
		if opened > int(limit) {
			break
		}
		node := open.pop().cell
		if node != from || startStandable {
			for i, to := range targets {
				if manhattan(node, to) <= reachRange {
					return s.reconstruct(from, best), i
				}
			}
		}
		columnBlocked := false
		walked, _ := s.cost(node)
		for _, step := range steps {
			next := Waypoint{node.X + step.dx, node.Y + step.dy, node.Z + step.dz}
			if step.dy < -defaultMaxFall {
				if step.dy == -defaultMaxFall-1 {
					columnBlocked = !dropColumnOpen(w, f, node, next)
				} else if !columnBlocked {
					columnBlocked = blockExtent(w.BlockAt(next.X, next.Y+f.fh, next.Z)) != 0
				}
				if columnBlocked {
					continue
				}
			}
			if chebyshev(from, next) > maxRange {
				continue
			}
			if !evaluator.stepTaken(node, step) {
				continue
			}
			malus := s.malus(w, &f, next)
			if malus < 0 && s.malus(w, &f, node) >= 0 {
				continue
			}
			cost := step.cost
			if f.flatDistance {
				cost = 1
				if step.dx != 0 && step.dz != 0 {
					cost = math.Sqrt2
				}
			}
			price := walked + cost + max(malus, 0)
			if !s.visit(next, node, price) {
				continue
			}
			if away := nearestDistance(next, targets); away < bestAway {
				best, bestAway = next, away
			}
			counter++
			open.push(openCell{cell: next, price: price + f.nearestRemaining(next, targets), order: counter})
		}
	}
	return s.reconstruct(from, best), -1
}

func (s *pathScratch) reconstruct(from, end Waypoint) []Waypoint {
	var path []Waypoint
	for at := end; at != from; {
		path = append(path, at)
		if s.side != 0 {
			at = s.cell(at).parent
		} else {
			at = s.cameFrom[at]
		}
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return path
}

func chebyshev(from, to Waypoint) int32 {
	dx, dy, dz := to.X-from.X, to.Y-from.Y, to.Z-from.Z
	widest := max(dx, -dx)
	widest = max(widest, dy, -dy)
	widest = max(widest, dz, -dz)
	return widest
}

func manhattan(a, b Waypoint) int32 {
	return max(a.X-b.X, b.X-a.X) + max(a.Y-b.Y, b.Y-a.Y) + max(a.Z-b.Z, b.Z-a.Z)
}

func distanceTo(a, b Waypoint) float64 {
	dx, dy, dz := float64(a.X-b.X), float64(a.Y-b.Y), float64(a.Z-b.Z)
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}

func remaining(from, to Waypoint) float64 {
	dx := max(to.X-from.X, from.X-to.X)
	dz := max(to.Z-from.Z, from.Z-to.Z)
	flat := float64(max(dx, dz)) + math.Sqrt2*float64(min(dx, dz))
	height := max(to.Y-from.Y, from.Y-to.Y)
	return flat + float64(height)
}

func (f *footprint) remaining(from, to Waypoint) float64 {
	if f.flatDistance {
		to.Y = from.Y
	}
	return remaining(from, to)
}

func (f *footprint) nearestRemaining(from Waypoint, targets []Waypoint) float64 {
	nearest := f.remaining(from, targets[0])
	for _, to := range targets[1:] {
		nearest = min(nearest, f.remaining(from, to))
	}
	return nearest
}

func nearestDistance(from Waypoint, targets []Waypoint) float64 {
	nearest := distanceTo(from, targets[0])
	for _, to := range targets[1:] {
		nearest = min(nearest, distanceTo(from, to))
	}
	return nearest
}

func walkableNear(w World, f footprint, x, y, z float64) (Waypoint, bool) {
	col := int32(math.Floor(x))
	row := int32(math.Floor(z))
	for r := int32(0); r <= 3; r++ {
		for dx := -r; dx <= r; dx++ {
			for dz := -r; dz <= r; dz++ {
				if max(max(dx, -dx), max(dz, -dz)) != r {
					continue
				}
				for _, dy := range [9]int32{0, -1, 1, -2, 2, -3, 3, -4, 4} {
					cell := Waypoint{col + dx, int32(math.Floor(y)) + dy, row + dz}
					if walkableAt(w, f, cell.X, cell.Y, cell.Z) {
						return cell, true
					}
				}
			}
		}
	}
	return Waypoint{}, false
}

type mobNav struct {
	path             []Waypoint
	waterFree        bool
	origin           Waypoint
	passed           []Waypoint
	speedFactor      float64
	end              Waypoint
	reach            int32
	lastRecompute    int64
	delayedRecompute bool

	avoidSun bool

	doorOps []DoorOp

	navTick                int64
	lastStuckCheck         int64
	stuckX, stuckY, stuckZ float64

	swim bool

	timeoutNode  Waypoint
	timeoutArmed bool
	timeoutTimer int64
	timeoutLimit float64

	climbTo  Waypoint
	climbSet bool

	flyActive        bool
	flyX, flyY, flyZ float64
	flyTimeout       int
	flyReached       bool

	flyFloatDuration int
}

func (n *mobNav) advance() {
	n.passed = append(n.passed, n.path[0])
	n.path = n.path[1:]
}

func (n *mobNav) prevNode() Waypoint {
	if len(n.passed) > 0 {
		return n.passed[len(n.passed)-1]
	}
	return n.origin
}

const (
	stuckCheckInterval  = 100
	stuckDistanceFactor = 0.25
)

const navReach = 1

func (m *Mob) navOf() *Mob {
	if v := m.Vehicle; v != nil && v.controllingPassenger() == m {
		return v.navOf()
	}
	return m
}

func (m *Mob) canUpdatePath() bool {
	o := m.navOf()
	return o.OnGround || o.InWater() || o.InLava()
}

func (m *Mob) createPath(w World, x, y, z float64) ([]Waypoint, Waypoint, bool) {
	o := m.navOf()
	if o.Type == TypeDolphin {
		return o.createSwimPath(w, x, y, z, 0)
	}
	if !o.canUpdatePath() || o.Y < float64(w.MinY()) {
		return nil, Waypoint{}, false
	}
	end := cellAt(x, y, z)
	foot := o.pathFootprint(w)
	target, ok := walkableNear(w, foot, x, y, z)
	if !ok {
		return nil, end, true
	}
	path, _ := m.tickPaths.findPath(w, foot, o.cell(), target, int32(o.maxPathLength()), 0)
	return o.trimForSun(w, raiseCauldronNodes(w, path)), end, true
}

func (m *Mob) setFireMaluses(f *footprint) {
	if m.nav.waterFree || waterFreeKind(m) {
		f.waterMalus = 0
	}
	if m.kind().fireAverse {
		f.fireMalus, f.nearFireMalus = -1, 16
	}
	if m.Type == TypeSniffer {
		f.waterMalus = -1
		if m.OnFire() || m.InWater() {
			f.waterMalus = 0
		}
	}
	if m.Type == TypeCopperGolem {
		f.nearDamageMalus = 16
	}
	if m.Type == TypeBreeze {
		f.fireMalus, f.trapdoorMalus = -1, -1
	}
	if m.Type == TypeEnderman {
		f.waterMalus = -1
	}
	if m.Type == TypeBlaze {
		f.waterMalus, f.lavaMalus, f.nearFireMalus, f.fireMalus = -1, 8, 0, 0
	}
	f.lavaWalker = m.kind().walksOnLava
	if m.Type == TypeStrider {
		f.fireMalus, f.nearFireMalus, f.lavaMalus, f.waterMalus = 0, 0, 0, -1
	}
	if m.Type == TypeWarden {
		f.railMalus, f.damageMalus, f.powderSnowMalus = 0, 8, 8
		f.lavaMalus, f.nearFireMalus, f.fireMalus = 8, 0, 0
	}
	switch m.Type {
	case TypeRavager:
		f.leavesMalus = 0
	case TypeWitherSkeleton:
		f.lavaMalus = 8
	case TypeZombifiedPiglin:
		f.lavaMalus = 8
	case TypeCreaking:
		f.damageMalus, f.powderSnowMalus = 8, 8
		f.lavaMalus, f.fireMalus, f.nearFireMalus = 8, 0, 0
	case TypeFox:
		f.damageMalus, f.nearDamageMalus = 0, 0
	case TypeCopperGolem:
		f.nearDamageMalus = 16
	case TypeSniffer:
		f.cautiousMalus, f.onPowderSnowMalus = -1, -1
	case TypeGoat, TypeWolf:
		f.onPowderSnowMalus = -1
	}
}

func cellAt(x, y, z float64) Waypoint {
	return Waypoint{int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))}
}

func (m *Mob) seekTo(w World, x, y, z float64, speedFactor float64, reachRange int32) bool {
	o := m.navOf()
	if IsNautilus(o.Type) || o.Type == TypeTadpole || o.Type == TypeDolphin {
		return o.swimTo(w, x, y, z, speedFactor)
	}
	if o.kind().flying {
		if o.kind().flyPath != nil {
			held, _ := o.seekToFlyPath(w, x, y, z, speedFactor, reachRange, 1)
			return held
		}
		o.seekToFly(x, y, z, speedFactor)
		return true
	}
	o.nav.speedFactor = speedFactor
	end := cellAt(x, y, z)
	if o.is(TypeSpider) {
		o.nav.climbTo, o.nav.climbSet = end, true
	}
	if len(o.nav.path) > 0 && o.nav.end == end {
		o.nav.lastStuckCheck = o.nav.navTick
		o.nav.stuckX, o.nav.stuckY, o.nav.stuckZ = o.X, o.Y, o.Z
		return true
	}
	o.nav.path = nil
	foot := o.pathFootprint(w)
	target, ok := walkableNear(w, foot, x, y, z)
	if !ok {
		return false
	}
	path, reached := m.tickPaths.findPath(w, foot, o.cell(), target, int32(o.maxPathLength()), reachRange)
	if len(path) == 0 && !reached {
		return false
	}
	o.moveTo(o.trimForSun(w, raiseCauldronNodes(w, path)), end, speedFactor)
	o.nav.reach = reachRange
	return true
}

func (m *Mob) recomputePath(w World) {
	o := m.navOf()
	if o.nav.navTick-o.nav.lastRecompute > 20 && o.canUpdatePath() {
		end, reach, pace := o.nav.end, o.nav.reach, o.nav.speedFactor
		o.nav.path = nil
		m.seekTo(w, float64(end.X)+0.5, float64(end.Y), float64(end.Z)+0.5, pace, reach)
		o.nav.lastRecompute = o.nav.navTick
		o.nav.delayedRecompute = false
	} else {
		o.nav.delayedRecompute = true
	}
}

func (h Mobs) BlocksChanged(w World, cells []Waypoint, paths *MobPathScratch) {
	if len(cells) == 0 {
		return
	}
	for _, m := range h {
		if m.navOf() != m {
			continue
		}
		if m.nav.delayedRecompute || len(m.nav.path) == 0 || m.nav.swim || m.kind().flying {
			continue
		}
		end := m.nav.path[len(m.nav.path)-1]
		mx := (float64(end.X) + m.X) / 2
		my := (float64(end.Y) + m.Y) / 2
		mz := (float64(end.Z) + m.Z) / 2
		n := float64(len(m.nav.path))
		for _, c := range cells {
			dx, dy, dz := float64(c.X)+0.5-mx, float64(c.Y)+0.5-my, float64(c.Z)+0.5-mz
			if dx*dx+dy*dy+dz*dz < n*n {
				m.tickPaths = paths
				m.recomputePath(w)
				m.tickPaths = nil
				break
			}
		}
	}
}

func (m *Mob) pathFootprint(w World) footprint {
	foot := footprintOf(m.BbWidth(), m.BbHeight())
	foot.jumpHeight = max(mobJumpHeight, m.stepHeight())
	foot.overFences = IsCamel(m.Type)
	foot.floats = m.canFloat
	foot.flatDistance = m.Type == TypeWarden
	foot.amphibious = m.usesAmphibiousNavigation()
	foot.openDoors = m.canOpenDoors()
	foot.maxFall = m.maxFallDistance(w)
	m.setFireMaluses(&foot)
	m.setRailMalus(w, &foot)
	m.setHomeLeash(&foot)
	return foot
}

func (m *Mob) setHomeLeash(f *footprint) {
	if m.Type == TypeCreaking && m.Creaking.bound {
		f.leashed, f.home = true, m.Creaking.home
		f.mobDistSq = homeDistSq(f.home, cellAt(m.X, m.Y, m.Z))
	}
}

func (m *Mob) setRailMalus(w World, f *footprint) {
	c := m.cell()
	if blockPathType(w.BlockAt(c.X, c.Y, c.Z)) == pathRail || blockPathType(w.BlockAt(c.X, c.Y-1, c.Z)) == pathRail {
		f.railMalus = 0
	}
}

func (m *Mob) moveTo(path []Waypoint, end Waypoint, speedFactor float64) {
	o := m.navOf()
	o.nav.speedFactor = speedFactor
	o.nav.path = path
	o.nav.origin = o.cell()
	o.nav.passed = o.nav.passed[:0]
	o.nav.end = end
	o.nav.reach = 0
	o.nav.swim = false
	o.nav.timeoutArmed, o.nav.timeoutTimer, o.nav.timeoutLimit = false, 0, 0
	o.nav.lastStuckCheck = o.nav.navTick
	o.nav.stuckX, o.nav.stuckY, o.nav.stuckZ = o.X, o.Y, o.Z
}

func (m *Mob) navDone() bool {
	o := m.navOf()
	return len(o.nav.path) == 0 && !o.nav.flyActive
}

func (m *Mob) stopSeeking() {
	o := m.navOf()
	o.nav.path = nil
	o.nav.flyActive = false
}

func waypointPoint(node Waypoint, width float64) (x, z float64) {
	offset := math.Floor(width+1) * 0.5
	return float64(node.X) + offset, float64(node.Z) + offset
}

func (m *Mob) atWaypoint(dx, dz float64) bool {
	w := float32(m.BbWidth())
	reach := 0.75 - w/2
	if w > 0.75 {
		reach = w / 2
	}
	return math.Abs(dx) < float64(reach) && math.Abs(dz) < float64(reach)
}

const groundVerticalReach = 1.0

func (m *Mob) usesAmphibiousNavigation() bool {
	return m.Type == TypeTurtle || m.Type == TypeAxolotl || m.Type == TypeFrog || m.Type == TypeDrowned
}

func (m *Mob) groundNavigationY(w World) float64 {
	if !m.canFloat || !m.InWater() {
		return math.Floor(m.Y + 0.5)
	}
	feet := m.cell()
	for y := feet.Y; y <= feet.Y+16; y++ {
		if !rules.IsWater(w.BlockAt(feet.X, y, feet.Z)) {
			return float64(y)
		}
	}
	return float64(feet.Y)
}

func (m *Mob) cutsPathCorner(w World, waterBound bool) bool {
	if len(m.nav.path) < 2 {
		return false
	}
	amphibious := m.usesAmphibiousNavigation()
	var y float64
	if waterBound || amphibious {
		y = m.Y + m.BbHeight()*0.5
	} else {
		y = m.groundNavigationY(w)
	}
	cur, next := m.nav.path[0], m.nav.path[1]
	toCur := vec3{float64(cur.X) + 0.5 - m.X, float64(cur.Y) - y, float64(cur.Z) + 0.5 - m.Z}
	curSq := toCur.x*toCur.x + toCur.y*toCur.y + toCur.z*toCur.z
	if curSq >= 4 {
		return false
	}
	if (waterBound || amphibious && (m.InWater() || m.InLava())) && m.swimMovesDirectly(w, y) {
		return waterBound || m.canCutCorner(w, cur)
	}
	toNext := vec3{float64(next.X) + 0.5 - m.X, float64(next.Y) - y, float64(next.Z) + 0.5 - m.Z}
	nextSq := toNext.x*toNext.x + toNext.y*toNext.y + toNext.z*toNext.z
	if nextSq >= curSq && curSq >= 0.5 {
		return false
	}
	a, b := toCur.normalize(), toNext.normalize()
	return a.x*b.x+a.y*b.y+a.z*b.z < 0 && (waterBound || m.canCutCorner(w, cur))
}

func (m *Mob) canCutCorner(w World, node Waypoint) bool {
	switch positionPathType(w, node.X, node.Y, node.Z) {
	case pathNearFire, pathNearDamaging:
		return false
	case pathWaterBorder:
		if m.Type == TypeFrog {
			return false
		}
	case pathWater:
		if m.Type == TypeFrog && !amphibiousOpenWater(w, node.X, node.Y, node.Z) {
			return false
		}
	}
	if m.canOpenDoors() {
		width, height := m.footprintCells()
		return !doorInFootprint(w, footprint{fw: width, fh: height}, node.X, node.Y, node.Z)
	}
	return true
}

func closerToCentre(c Waypoint, pos [3]float64, distance float64) bool {
	return Dist2(float64(c.X)+0.5, float64(c.Y)+0.5, float64(c.Z)+0.5, pos[0], pos[1], pos[2]) < distance*distance
}

func (m *Mob) navigate(w World) {
	o := m.navOf()
	if o.riderWalk.set {
		o.walk.dirX, o.walk.dirZ = o.riderWalk.dirX, o.riderWalk.dirZ
		o.walk.speed = o.riderWalk.speed
		o.riderWalk.set = false
	}
	o.nav.navTick++
	if o.nav.delayedRecompute {
		m.recomputePath(w)
	}
	if len(o.nav.path) > 0 {
		node := o.nav.path[0]
		centreX, centreZ := float64(node.X)+0.5, float64(node.Z)+0.5
		reached := o.atWaypoint(centreX-o.X, centreZ-o.Z) && math.Abs(o.Y-float64(node.Y)) < groundVerticalReach
		if reached || o.cutsPathCorner(w, false) {
			o.nav.advance()
		}
	}
	if len(o.nav.path) == 0 {
		if !o.nav.climbSet {
			return
		}
		c, pos := o.nav.climbTo, [3]float64{o.X, o.Y, o.Z}
		if closerToCentre(c, pos, o.BbWidth()) ||
			o.Y > float64(c.Y) && closerToCentre(Waypoint{c.X, int32(math.Floor(o.Y)), c.Z}, pos, o.BbWidth()) {
			o.nav.climbSet = false
			return
		}
		dx, dz := float64(c.X)-o.X, float64(c.Z)-o.Z
		length := math.Hypot(dx, dz)
		if length < 1e-9 {
			return
		}
		o.walk.dirX, o.walk.dirZ = dx/length, dz/length
		o.walk.speed = o.pathSpeed()
		o.Yaw = float32(yawToward(o.walk.dirX, o.walk.dirZ))
		return
	}

	feet := o.cell()
	if o.OnGround || rules.IsWater(w.BlockAt(feet.X, feet.Y, feet.Z)) {
		o.stuckStep()
		if len(o.nav.path) == 0 {
			return
		}
	}

	centreX, centreZ := waypointPoint(o.nav.path[0], o.BbWidth())
	dx := centreX - o.X
	dz := centreZ - o.Z
	distance := math.Hypot(dx, dz)
	o.walk.dirX, o.walk.dirZ = 0, 0
	if distance > 1e-9 {
		o.walk.dirX, o.walk.dirZ = dx/distance, dz/distance
	}
	o.walk.speed = o.pathSpeed()
	o.Yaw = float32(yawToward(o.walk.dirX, o.walk.dirZ))
	o.turtleSwimDrive(centreX, centreZ)

	if o.OnGround {
		node := o.nav.path[0]
		floor := float64(node.Y-1) + blockExtent(w.BlockAt(node.X, node.Y-1, node.Z))
		cellY := math.Floor(o.Y)
		here := w.BlockAt(int32(math.Floor(o.X)), int32(cellY), int32(math.Floor(o.Z)))
		top := blockExtent(here)
		if floor-o.Y > o.stepHeight() && dx*dx+dz*dz < math.Max(1.0, o.BbWidth()) ||
			top > 0 && o.Y < cellY+top && !registry.BlockOf(here).InTag(registry.TagIDDoors) && !registry.BlockOf(here).InTag(registry.TagIDFences) {
			o.jump = true
		}
	}
}

func (m *Mob) stuckStep() {
	m.stuckStepAt(m.navOf().pathSpeed())
}

func (m *Mob) stuckStepAt(speed float64) {
	o := m.navOf()
	if o.nav.navTick-o.nav.lastStuckCheck > stuckCheckInterval {
		f := speed
		if f < 1.0 {
			f *= f
		}
		threshold := f * stuckCheckInterval * stuckDistanceFactor
		dx, dy, dz := o.X-o.nav.stuckX, o.Y-o.nav.stuckY, o.Z-o.nav.stuckZ
		madeWay := dx*dx+dy*dy+dz*dz >= threshold*threshold
		o.nav.lastStuckCheck = o.nav.navTick
		o.nav.stuckX, o.nav.stuckY, o.nav.stuckZ = o.X, o.Y, o.Z
		if !madeWay {
			o.nav.path = nil
			return
		}
	}
	node := o.nav.path[0]
	if o.nav.timeoutArmed && node == o.nav.timeoutNode {
		o.nav.timeoutTimer++
	} else {
		o.nav.timeoutNode = node
		o.nav.timeoutArmed = true
		dx := o.X - (float64(node.X) + 0.5)
		dy := o.Y - float64(node.Y)
		dz := o.Z - (float64(node.Z) + 0.5)
		if speed > 0 {
			o.nav.timeoutLimit = math.Sqrt(dx*dx+dy*dy+dz*dz) / speed * 20
		} else {
			o.nav.timeoutLimit = 0
		}
	}
	if o.nav.timeoutLimit > 0 && float64(o.nav.timeoutTimer) > o.nav.timeoutLimit*3 {
		o.nav.timeoutArmed, o.nav.timeoutTimer, o.nav.timeoutLimit = false, 0, 0
		o.nav.path = nil
	}
}

func (m *Mob) maxFallDistance(w World) int32 {
	if m.TargetID == 0 {
		return defaultMaxFall
	}
	if m.Type == TypeCreeper {
		return int32(math.Floor(m.Health - 1 + 3))
	}
	sacrifice := int32(float32(m.Health) - float32(m.HealthCap())*0.33)
	sacrifice -= (3 - int32(w.Difficulty())) * 4
	return defaultMaxFall + max(sacrifice, 0)
}

func (m *Mob) moveControl(w World) {
	if m.Type == TypeDolphin {
		m.dolphinMoveControl(w)
	} else if IsNautilus(m.Type) {
		m.nautilusMoveControl(w)
	} else if m.Type == TypeTadpole {
		_, m.tadpole.up = m.smoothSwimMoveControl(w, 0.02, 0.1)
		if m.InWater() {
			m.VY += 0.005
		}
	} else if m.Type == TypeAxolotl {
		m.axolotlMoveControl(w)
	} else if m.Type == TypeFrog {
		m.frog.speed, m.frog.up = m.smoothSwimMoveControl(w, float64(float32(0.02)), float64(float32(0.1)))
		if m.InWater() {
			m.VY += 0.005
		}
	} else if m.Type == TypeDrowned && m.nav.swim {
		m.swimNavTickAt(w, m.Pace()*meleePace)
	} else if !m.Sleeping {
		m.navigate(w)
	}
}

func waterFreeKind(m *Mob) bool {
	switch m.Type {
	case TypeAxolotl, TypeTurtle, TypeChicken, TypeDrowned, TypeDolphin:
		return true
	}
	return m.kind().water || m.IsGuardian() || IsNautilus(m.Type)
}
