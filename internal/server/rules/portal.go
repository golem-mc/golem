package rules

import (
	"iter"
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	portalMaxWidth  = 21
	portalMinWidth  = 2
	portalMinHeight = 3
)

var (
	ObsidianState  = registry.MustState("minecraft:obsidian", nil)
	FireState      = registry.MustState("minecraft:fire", nil)
	NetherPortalX  = registry.MustState("minecraft:nether_portal", nil)
	NetherPortalZ  = registry.MustState("minecraft:nether_portal", map[string]string{"axis": "z"})
	EndPortalState = registry.MustState("minecraft:end_portal", nil)
)

func IsPortalState(state uint16) bool {
	return state == NetherPortalX || state == NetherPortalZ
}

func portalAxisOf(state uint16) (dx, dz int32, ok bool) {
	switch state {
	case NetherPortalX:
		return 1, 0, true
	case NetherPortalZ:
		return 0, 1, true
	}
	return 0, 0, false
}

func PortalShape(w BlockReader, dx, dz, x, y, z int32, allowAir bool) ([][3]int32, bool) {
	interior := func(state uint16) bool {
		if isAirState(state) {
			return allowAir
		}
		if IsPortalState(state) {
			return true
		}

		return IsFire(state)
	}
	if !interior(w.BlockAt(x, y, z)) {
		return nil, false
	}

	left, right := int32(0), int32(0)
	for left < portalMaxWidth-1 && interior(w.BlockAt(x-dx*(left+1), y, z-dz*(left+1))) {
		left++
	}
	for right < portalMaxWidth-1 && interior(w.BlockAt(x+dx*(right+1), y, z+dz*(right+1))) {
		right++
	}

	down, up := int32(0), int32(0)
	for down < portalMaxWidth-1 && interior(w.BlockAt(x, y-down-1, z)) {
		down++
	}
	for up < portalMaxWidth-1 && interior(w.BlockAt(x, y+up+1, z)) {
		up++
	}
	width, height := left+right+1, down+up+1
	if width < portalMinWidth || width > portalMaxWidth || height < portalMinHeight || height > portalMaxWidth {
		return nil, false
	}

	cells := make([][3]int32, 0, width*height)
	for i := -left; i <= right; i++ {
		cx, cz := x+dx*i, z+dz*i
		for j := -down; j <= up; j++ {
			if !interior(w.BlockAt(cx, y+j, cz)) {
				return nil, false
			}
			cells = append(cells, [3]int32{cx, y + j, cz})

			if j == -down && w.BlockAt(cx, y+j-1, cz) != ObsidianState {
				return nil, false
			}
			if j == up && w.BlockAt(cx, y+j+1, cz) != ObsidianState {
				return nil, false
			}
		}
	}

	for j := -down; j <= up; j++ {
		if w.BlockAt(x-dx*(left+1), y+j, z-dz*(left+1)) != ObsidianState {
			return nil, false
		}
		if w.BlockAt(x+dx*(right+1), y+j, z+dz*(right+1)) != ObsidianState {
			return nil, false
		}
	}
	return cells, true
}

func LightPortal(w BlockReader, dimensionType string, x, y, z int32) ([]world.BlockChange, bool) {
	if dimensionType != world.DimensionType && dimensionType != world.NetherType {
		return nil, false
	}
	for _, state := range [2]uint16{NetherPortalX, NetherPortalZ} {
		dx, dz, _ := portalAxisOf(state)
		interior, ok := PortalShape(w, dx, dz, x, y, z, true)
		if !ok {
			continue
		}
		lit := make([]world.BlockChange, len(interior))
		for i, cell := range interior {
			lit[i] = world.BlockChange{X: cell[0], Y: cell[1], Z: cell[2], State: state}
		}
		return lit, true
	}
	return nil, false
}

var portalSteps = [6][3]int32{{1, 0, 0}, {-1, 0, 0}, {0, 1, 0}, {0, -1, 0}, {0, 0, 1}, {0, 0, -1}}

func CollapsedPortal(w BlockReader, x, y, z int32) []world.BlockChange {
	visited := map[[3]int32]bool{}
	queue := [][3]int32{{x, y, z}}
	var cleared []world.BlockChange
	for len(queue) > 0 {
		cell := queue[0]
		queue = queue[1:]
		if visited[cell] {
			continue
		}
		visited[cell] = true
		if !IsPortalState(w.BlockAt(cell[0], cell[1], cell[2])) {
			continue
		}
		cleared = append(cleared, world.BlockChange{X: cell[0], Y: cell[1], Z: cell[2], State: airState})
		for _, step := range portalSteps {
			queue = append(queue, [3]int32{cell[0] + step[0], cell[1] + step[1], cell[2] + step[2]})
		}
	}
	return cleared
}

func CollapsingPortals(w BlockReader, x, y, z int32) [][3]int32 {
	changed := w.BlockAt(x, y, z)
	var collapsing [][3]int32
	for _, step := range portalSteps {
		px, py, pz := x+step[0], y+step[1], z+step[2]
		dx, dz, isPortal := portalAxisOf(w.BlockAt(px, py, pz))
		if !isPortal {
			continue
		}
		alongAxis := step[1] != 0 || (step[0] != 0 && dx != 0) || (step[2] != 0 && dz != 0)
		if !alongAxis || IsPortalState(changed) || changed == ObsidianState {
			continue
		}
		if _, ok := PortalShape(w, dx, dz, px, py, pz, false); !ok {
			collapsing = append(collapsing, [3]int32{px, py, pz})
		}
	}
	return collapsing
}

const (
	portalSearchOverworld = 128
	portalSearchNether    = 16
)

func NetherPortalExit(inNether bool, x, y, z float64) (toNether bool, at world.SpawnPos, radius int32) {

	scale, radius := 1.0/8, int32(portalSearchNether)
	if inNether {
		scale, radius = 8, portalSearchOverworld
	}
	at = world.SpawnPos{X: int32(math.Floor(x * scale)), Y: int32(math.Floor(y)), Z: int32(math.Floor(z * scale))}
	return !inNether, at, radius
}

type PortalSearch struct {
	At     world.SpawnPos
	Radius int32

	InBorder func(x, z int32) bool

	best  world.SpawnPos
	bestY int32
	dist  int64
	found bool
}

func (s *PortalSearch) Chunks() iter.Seq[world.ChunkPos] {
	return func(yield func(world.ChunkPos) bool) {
		minX, maxX := world.ChunkOf(float64(s.At.X-s.Radius)), world.ChunkOf(float64(s.At.X+s.Radius))
		minZ, maxZ := world.ChunkOf(float64(s.At.Z-s.Radius)), world.ChunkOf(float64(s.At.Z+s.Radius))
		for cx := minX; cx <= maxX; cx++ {
			for cz := minZ; cz <= maxZ; cz++ {
				if !yield(world.ChunkPos{X: cx, Z: cz}) {
					return
				}
			}
		}
	}
}

func (s *PortalSearch) ScanChunk(w BlockReader, pos world.ChunkPos, minY, maxY int32) {
	var sections world.SectionMask
	indexed, hasIndex := w.(interface {
		PortalSections(world.ChunkPos) world.SectionMask
	})
	if hasIndex {
		sections = indexed.PortalSections(pos)
		if sections == 0 {
			return
		}
	}
	baseX, baseZ := pos.X*16, pos.Z*16
	for lz := range int32(16) {
		z := baseZ + lz
		dz := int64(z - s.At.Z)
		if dz < -int64(s.Radius) || dz > int64(s.Radius) {
			continue
		}
		for lx := range int32(16) {
			x := baseX + lx
			dx := int64(x - s.At.X)
			if dx < -int64(s.Radius) || dx > int64(s.Radius) || (s.InBorder != nil && !s.InBorder(x, z)) {
				continue
			}
			foot := minY
			for y := minY; y <= maxY; y++ {
				if hasIndex && !sections.Has(y) {

					y = min(y|15, maxY)
					foot = y + 1
					continue
				}
				if !IsPortalState(w.BlockAt(x, y, z)) {
					foot = y + 1
					continue
				}
				dy := int64(y - s.At.Y)
				d := dx*dx + dy*dy + dz*dz
				if !s.found || d < s.dist || (d == s.dist && y < s.bestY) {
					s.best, s.bestY, s.dist, s.found = world.SpawnPos{X: x, Y: foot, Z: z}, y, d, true
				}
			}
		}
	}
}

func (s *PortalSearch) Found() (world.SpawnPos, bool) {
	return s.best, s.found
}

type PortalSiteWorld interface {
	BlockAt(x, y, z int32) uint16

	MotionBlockingHeight(x, z int32) int32
}

type PortalBorder interface {
	ContainsBlock(x, z int32) bool
	ClampBlock(x, z int32) (int32, int32)
}

const (
	PortalBuildRadius = 16
	PortalBuildMargin = 2
)

func BuildNetherPortal(w PortalSiteWorld, border PortalBorder, origin world.SpawnPos, radius int32, axis [2]int32, minY, maxPlaceableY int32) (corner world.SpawnPos, changes []world.BlockChange, ok bool) {
	dx, dz := axis[0], axis[1]
	cwx, cwz := -dz, dx
	canReplace := func(x, y, z int32) bool { return canPortalReplace(w.BlockAt(x, y, z)) }

	hostsFrame := func(x, y, z, offset int32) bool {
		for width := int32(-1); width < 3; width++ {
			fx, fz := x+dx*width+cwx*offset, z+dz*width+cwz*offset
			if !registry.IsSolid(w.BlockAt(fx, y-1, fz)) {
				return false
			}
			for height := range int32(4) {
				if !canReplace(fx, y+height, fz) {
					return false
				}
			}
		}
		return true
	}

	var full, partial world.SpawnPos
	fullDist, partialDist := int64(-1), int64(-1)
	for x, z := range spiralAround(origin.X, origin.Z, radius) {
		if !border.ContainsBlock(x, z) || !border.ContainsBlock(x+dx, z+dz) {
			continue
		}

		for y := min(maxPlaceableY, w.MotionBlockingHeight(x, z)+1); y >= minY; y-- {
			if !canReplace(x, y, z) {
				continue
			}
			firstEmpty := y
			for y > minY && canReplace(x, y-1, z) {
				y--
			}

			if gap := firstEmpty - y; y+4 > maxPlaceableY || gap > 0 && gap < 3 {
				continue
			}
			if !hostsFrame(x, y, z, 0) {
				continue
			}
			ex, ey, ez := int64(x-origin.X), int64(y-origin.Y), int64(z-origin.Z)
			d := ex*ex + ey*ey + ez*ez
			at := world.SpawnPos{X: x, Y: y, Z: z}
			if hostsFrame(x, y, z, -1) && hostsFrame(x, y, z, 1) && (fullDist == -1 || fullDist > d) {
				full, fullDist = at, d
			}
			if fullDist == -1 && (partialDist == -1 || partialDist > d) {
				partial, partialDist = at, d
			}
		}
	}
	if fullDist == -1 && partialDist != -1 {
		full, fullDist = partial, partialDist
	}

	changes = make([]world.BlockChange, 0, 30)
	if fullDist == -1 {
		maxStart, minStart := maxPlaceableY-9, max(minY+1, 70)
		if maxStart < minStart {
			return world.SpawnPos{}, nil, false
		}
		x, z := border.ClampBlock(origin.X-dx, origin.Z-dz)
		full = world.SpawnPos{X: x, Y: min(max(origin.Y, minStart), maxStart), Z: z}

		for _, box := range [2]int32{-1, 1} {
			for width := range int32(2) {
				for height := int32(-1); height < 3; height++ {
					state := airState
					if height < 0 {
						state = ObsidianState
					}
					changes = append(changes, world.BlockChange{
						X: full.X + width*dx + box*cwx, Y: full.Y + height, Z: full.Z + width*dz + box*cwz, State: state,
					})
				}
			}
		}
	}
	for width := int32(-1); width < 3; width++ {
		for height := int32(-1); height < 4; height++ {
			if width != -1 && width != 2 && height != -1 && height != 3 {
				continue
			}
			changes = append(changes, world.BlockChange{X: full.X + width*dx, Y: full.Y + height, Z: full.Z + width*dz, State: ObsidianState})
		}
	}
	portal := NetherPortalX
	if dz != 0 {
		portal = NetherPortalZ
	}
	for width := range int32(2) {
		for height := range int32(3) {
			changes = append(changes, world.BlockChange{X: full.X + width*dx, Y: full.Y + height, Z: full.Z + width*dz, State: portal})
		}
	}
	return full, changes, true
}

func canPortalReplace(state uint16) bool {
	return IsReplaceableState(state) && !world.HoldsFluid(state)
}

func spiralAround(cx, cz, radius int32) iter.Seq2[int32, int32] {
	return func(yield func(x, z int32) bool) {
		dirs := [4][2]int32{{1, 0}, {0, 1}, {-1, 0}, {0, -1}}
		x, z := cx, cz+1
		leg, legSize, legIndex := int32(-1), int32(0), int32(0)
		for {
			d := dirs[(leg+4)%4]
			x, z = x+d[0], z+d[1]
			if legIndex >= legSize {
				if leg >= 4*radius {
					return
				}
				leg++
				legIndex, legSize = 0, leg/2+1
			}
			legIndex++
			if !yield(x, z) {
				return
			}
		}
	}
}

func NearestPOI(w BlockReader, pos world.ChunkPos, sections world.SectionMask, minY, maxY, x, y, z int32, types []string, maxDistSqr int64) (world.SpawnPos, string, int64, bool) {
	baseX, baseZ := pos.X*16, pos.Z*16
	var best world.SpawnPos
	var bestType string
	bestDist, found := maxDistSqr, false
	for by := minY; by <= maxY; by++ {
		if !sections.Has(by) {
			by |= 15
			continue
		}
		dy := int64(by - y)
		for lz := range int32(16) {
			dz := int64(baseZ + lz - z)
			for lx := range int32(16) {
				dx := int64(baseX + lx - x)
				d := dx*dx + dy*dy + dz*dz
				if d > bestDist || found && d == bestDist {
					continue
				}
				state := w.BlockAt(baseX+lx, by, baseZ+lz)
				if !registry.IsPOI(state) {
					continue
				}
				if typ := POITypeOf(state); slices.Contains(types, typ) {
					best, bestType, bestDist, found = world.SpawnPos{X: baseX + lx, Y: by, Z: baseZ + lz}, typ, d, true
				}
			}
		}
	}
	return best, bestType, bestDist, found
}

const PortalTransitionTime = 0

type PortalKind uint8

const (
	PortalNone PortalKind = iota
	PortalNether
	PortalEnd
)

type EntityPortal struct {
	Cooldown int
	Inside   int
	Kind     PortalKind
}

func PortalKindOfBlock(state uint16) (PortalKind, bool) {
	switch {
	case IsPortalState(state):
		return PortalNether, true
	case state == EndPortalState:
		return PortalEnd, true
	}
	return PortalNone, false
}

func NetherPortalAxis(state uint16) [2]int32 {
	if dx, dz, ok := portalAxisOf(state); ok {
		return [2]int32{dx, dz}
	}
	return [2]int32{1, 0}
}

func (p *EntityPortal) Step(state uint16, transitionTime, cooldown int) (PortalKind, bool) {
	if p.Cooldown > 0 {
		p.Cooldown--
	}
	kind, standing := PortalKindOfBlock(state)
	if !standing {
		if p.Inside > 0 {
			if p.Inside = PortalDecay(p.Inside); p.Inside == 0 {
				p.Kind = PortalNone
			}
		}
		return PortalNone, false
	}
	if p.Cooldown > 0 {
		p.Cooldown = cooldown
		p.Inside, p.Kind = 0, PortalNone
		return PortalNone, false
	}
	if kind != p.Kind {
		p.Kind, p.Inside = kind, 0
	}
	p.Inside++
	if p.Inside >= transitionTime {
		p.Inside, p.Kind = 0, PortalNone
		p.Cooldown = cooldown
		return kind, true
	}
	return PortalNone, false
}

func PortalDecay(inside int) int {
	return max(0, inside-4)
}

func PlayerPortalWait(gameMode int32, inVehicle bool, delay func(rule world.GameRuleIndex) int32) int32 {
	if inVehicle {
		return 0
	}
	rule := world.RulePlayersNetherPortalDefaultDelay
	if gameMode == protocol.GameModeCreative || gameMode == protocol.GameModeSpectator {
		rule = world.RulePlayersNetherPortalCreativeDelay
	}
	return max(0, delay(rule))
}

func PortalTurn(kind PortalKind, sourceAxis, exitAxis [2]int32, yaw float32) float32 {
	if kind == PortalEnd {
		return 90 - yaw
	}
	if sourceAxis != exitAxis {
		return 90
	}
	return 0
}
