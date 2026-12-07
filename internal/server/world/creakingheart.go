package world

import (
	mrand "math/rand"

	"github.com/golem-mc/golem/registry"
)

func (w *World) CreakingActive(x, y, z int32) bool {
	return w.environmentAtBlock(envCreakingActive, x, y, z) != 0
}

func CreakingHeartHasRequiredLogs(w *World, state uint16, x, y, z int32) bool {
	if _, _, ok := registry.BlockStateName(state); !ok {
		return false
	}
	axis := registry.StateValue(state, registry.PropAxis)
	var step [3]int32
	switch axis {
	case "x":
		step = [3]int32{1, 0, 0}
	case "z":
		step = [3]int32{0, 0, 1}
	default:
		step = [3]int32{0, 1, 0}
	}
	for _, d := range [2]int32{1, -1} {
		neighbour := w.BlockAt(x+step[0]*d, y+step[1]*d, z+step[2]*d)
		if !registry.BlockOf(neighbour).InTag(registry.TagIDPaleOakLogs) ||
			registry.StateValue(neighbour, registry.PropAxis) != axis {
			return false
		}
	}
	return true
}

func CreakingHeartNextState(w *World, state uint16, x, y, z int32, linked bool) (uint16, bool) {
	if registry.BlockOf(state) != registry.BlockCreakingHeart {
		return state, false
	}
	want := "uprooted"
	if linked || CreakingHeartHasRequiredLogs(w, state, x, y, z) {
		want = "dormant"
		if w.CreakingActive(x, y, z) {
			want = "awake"
		}
	}
	if registry.StateValue(state, registry.PropCreakingHeartState) == want {
		return state, false
	}
	next, ok := registry.WithProp(state, registry.PropCreakingHeartState, want)
	if !ok {
		return state, false
	}
	return next, true
}

func CreakingHeartRootedState(w *World, state uint16, x, y, z int32) (uint16, bool) {
	if registry.BlockOf(state) != registry.BlockCreakingHeart {
		return state, false
	}
	if registry.StateValue(state, registry.PropCreakingHeartState) != "uprooted" || !CreakingHeartHasRequiredLogs(w, state, x, y, z) {
		return state, false
	}
	want := "dormant"
	if w.CreakingActive(x, y, z) {
		want = "awake"
	}
	next, ok := registry.WithProp(state, registry.PropCreakingHeartState, want)
	if !ok {
		return state, false
	}
	return next, true
}

func CreakingHeartPlacedState(w *World, state uint16, x, y, z int32) uint16 {
	next, _ := CreakingHeartRootedState(w, state, x, y, z)
	return next
}

func (p *Physics) creakingHeartTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if next, changed := CreakingHeartRootedState(p.w, state, x, y, z); changed {
		p.setShaped(x, y, z, next, changes)
	}
}

const (
	creakingSpawnAttempts = 5
	creakingSpawnRangeXZ  = 16
	creakingSpawnRangeY   = 8
	creakingWidth         = 0.9
	creakingHeight        = 2.7
)

func CreakingSpawnSpot(w *World, rng *mrand.Rand, x, y, z int32) (sx, sy, sz float64, ok bool) {
	for range creakingSpawnAttempts {
		cx := x + int32(rng.Intn(2*creakingSpawnRangeXZ+1)) - creakingSpawnRangeXZ
		cz := z + int32(rng.Intn(2*creakingSpawnRangeXZ+1)) - creakingSpawnRangeXZ
		if !w.ChunkLoadedAt(cx, cz) {
			continue
		}
		cy := y + creakingSpawnRangeY
		above := w.BlockAt(cx, cy, cz)
		for range 2*creakingSpawnRangeY + 1 {
			cy--
			here := w.BlockAt(cx, cy, cz)
			if CollisionTop(above) == 0 && !registry.BlockOf(here).InTag(registry.TagIDLeaves) &&
				registry.CollisionTopFull(here) {
				fx, fy, fz := float64(cx)+0.5, float64(cy+1), float64(cz)+0.5
				if !w.BoxCollides(fx-creakingWidth/2, fy, fz-creakingWidth/2,
					fx+creakingWidth/2, fy+creakingHeight, fz+creakingWidth/2) {
					return fx, fy, fz, true
				}
				break
			}
			above = here
		}
	}
	return 0, 0, 0, false
}

const (
	creakingResinDepth = 2
	creakingResinCount = 64
)

func CreakingResinSpread(w *World, rng *mrand.Rand, x, y, z int32) (rx, ry, rz int32, state uint16, ok bool) {
	type node struct {
		x, y, z int32
		depth   int
	}
	dirs := [6][3]int32{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}}
	shuffled := func() [6]int {
		order := [6]int{0, 1, 2, 3, 4, 5}
		rng.Shuffle(6, func(i, j int) { order[i], order[j] = order[j], order[i] })
		return order
	}
	isLog := func(cx, cy, cz int32) bool {
		return registry.BlockOf(w.BlockAt(cx, cy, cz)).InTag(registry.TagIDPaleOakLogs)
	}
	queue := []node{{x, y, z, 0}}
	seen := map[[3]int32]bool{}
	count := 0
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		if seen[[3]int32{n.x, n.y, n.z}] {
			continue
		}
		seen[[3]int32{n.x, n.y, n.z}] = true
		if isLog(n.x, n.y, n.z) {
			for _, i := range shuffled() {
				d := dirs[i]
				nx, ny, nz := n.x+d[0], n.y+d[1], n.z+d[2]
				if next, found := resinFace(w.BlockAt(nx, ny, nz), facePropIDs[i^1]); found {
					return nx, ny, nz, next, true
				}
			}
		}
		count++
		if count >= creakingResinCount {
			break
		}
		if n.depth >= creakingResinDepth {
			continue
		}
		for _, i := range shuffled() {
			d := dirs[i]
			if nx, ny, nz := n.x+d[0], n.y+d[1], n.z+d[2]; isLog(nx, ny, nz) {
				queue = append(queue, node{nx, ny, nz, n.depth + 1})
			}
		}
	}
	return 0, 0, 0, 0, false
}

func resinFace(cell uint16, face registry.Prop) (uint16, bool) {
	state := registry.BlockResinClump.DefaultState()
	switch {
	case IsKnownAirState(cell):
	case bubbleWaterSource(cell):
		state, _ = registry.WithBool(state, registry.PropWaterlogged, true)
	case registry.BlockOf(cell) == registry.BlockResinClump:
		state = cell
	default:
		return 0, false
	}
	if registry.StateBool(state, face) {
		return 0, false
	}
	return registry.WithBool(state, face, true)
}
