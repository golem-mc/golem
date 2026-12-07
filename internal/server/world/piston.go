package world

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func pistonShift(x, y, z int32, d, n int) (int32, int32, int32) {
	delta := dirDelta[d]
	return x + delta[0]*int32(n), y + delta[1]*int32(n), z + delta[2]*int32(n)
}

func pistonStateOf(sticky bool, d int, extended bool) uint16 {
	return pistonStates[b2i(sticky)][d][b2i(extended)]
}

var pistonStates = func() (t [2][6][2]uint16) {
	for s, name := range [2]string{"minecraft:piston", "minecraft:sticky_piston"} {
		for d := range 6 {
			for e, ext := range [2]string{"false", "true"} {
				t[s][d][e], _ = registry.FindState(name, map[string]string{"facing": blocklogic.FaceName(d), "extended": ext})
			}
		}
	}
	return t
}()

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func pistonHeadStateOf(d int, sticky bool) uint16 {
	return pistonRideStates[0][d][b2i(sticky)]
}

var pistonRideStates = func() (t [2][6][2]uint16) {
	for d := range 6 {
		for s, typ := range [2]string{"normal", "sticky"} {
			t[0][d][s], _ = registry.FindState("minecraft:piston_head",
				map[string]string{"facing": blocklogic.FaceName(d), "type": typ, "short": "false"})
			t[1][d][s], _ = registry.FindState("minecraft:moving_piston",
				map[string]string{"facing": blocklogic.FaceName(d), "type": typ})
		}
	}
	return t
}()

func movingPistonStateOf(d int, sticky bool) uint16 {
	return pistonRideStates[1][d][b2i(sticky)]
}

var pistonHardBlocks = blocksNamed("minecraft:obsidian", "minecraft:crying_obsidian",
	"minecraft:respawn_anchor", "minecraft:reinforced_deepslate")

var pistonStickyBlocks = blockSet(registry.BlockSlimeBlock, registry.BlockHoneyBlock)

func pistonIsSticky(b registry.Block) bool { return pistonStickyBlocks[b] }

func pistonCanStickToEachOther(a, b registry.Block) bool {
	if a == registry.BlockHoneyBlock && b == registry.BlockSlimeBlock {
		return false
	}
	if a == registry.BlockSlimeBlock && b == registry.BlockHoneyBlock {
		return false
	}
	return pistonIsSticky(a) || pistonIsSticky(b)
}

func (p *Physics) pistonFittingBase(x, y, z int32, headFacing int, sticky bool) bool {
	state := p.w.BlockAt(x, y, z)
	block := registry.BlockOf(state)
	want := registry.BlockPiston
	if sticky {
		want = registry.BlockStickyPiston
	}
	if block == want {
		return facingOfState(state) == headFacing && registry.StateBool(state, registry.PropExtended)
	}
	return block == registry.BlockMovingPiston && facingOfState(state) == headFacing
}

func (p *Physics) pistonHeadCanSurvive(x, y, z int32, state uint16) bool {
	f := facingOfState(state)
	bx, by, bz := pistonShift(x, y, z, blocklogic.Opposite(f), 1)
	return p.pistonFittingBase(bx, by, bz, f, registry.StateValue(state, registry.PropType) == "sticky")
}

func (p *Physics) pistonPushable(state uint16, x, y, z int32, moveDir, pistonFacing int, allowDestroy bool) bool {
	if int(state) >= registry.StateCount {
		return false
	}
	minY, maxY := p.w.MinY(), p.w.MaxY()
	if y < minY || y >= maxY || !p.w.InBorder(x, z) {
		return false
	}
	b := registry.BlockOf(state)
	if airBlocks[b] {
		return true
	}
	if pistonHardBlocks[b] {
		return false
	}
	if moveDir == dirDown && y == minY || moveDir == dirUp && y == maxY-1 {
		return false
	}
	if pistonBlocks[b] && registry.StateBool(state, registry.PropExtended) {
		return false
	}
	if registry.PistonUnbreakableBlocks[b] || registry.PistonImmovableBlocks[b] {
		return false
	}
	if registry.PistonPushOnlyBlocks[b] {
		return moveDir == pistonFacing
	}
	if registry.PistonDestroyOnPushBlocks[b] {
		return allowDestroy
	}
	return !registry.PistonHasBlockEntityBlocks[b]
}

func (p *Physics) pistonNeighborSignal(x, y, z int32, facing int) bool {
	for d := range 6 {
		if d == facing {
			continue
		}
		if p.signalAt(x, y, z, d) > 0 {
			return true
		}
	}
	ux, uy, uz := x, y+1, z
	for _, d := range updateNeighborOrder {
		if d == dirDown {
			continue
		}
		if p.signalAt(ux, uy, uz, d) > 0 {
			return true
		}
	}
	return false
}

type pistonResolver struct {
	p                      *Physics
	x, y, z                int32
	dir                    int
	pushDir                int
	extending              bool
	startX, startY, startZ int32
	toPush                 [][3]int32
	toDestroy              [][3]int32
}

func (p *Physics) newPistonResolver(x, y, z int32, dir int, extending bool) pistonResolver {
	pushDir := dir
	sx, sy, sz := pistonShift(x, y, z, dir, 1)
	if !extending {
		pushDir = blocklogic.Opposite(dir)
		sx, sy, sz = pistonShift(x, y, z, dir, 2)
	}
	return pistonResolver{p: p, x: x, y: y, z: z, dir: dir, pushDir: pushDir,
		extending: extending, startX: sx, startY: sy, startZ: sz}
}

func (r *pistonResolver) resolve() bool {
	r.toPush, r.toDestroy = nil, nil
	state := r.p.w.BlockAt(r.startX, r.startY, r.startZ)
	if !r.p.pistonPushable(state, r.startX, r.startY, r.startZ, r.pushDir, r.dir, false) {
		if r.extending {
			if registry.PistonDestroyOnPushBlocks[registry.BlockOf(state)] {
				r.toDestroy = append(r.toDestroy, [3]int32{r.startX, r.startY, r.startZ})
				return true
			}
		}
		return false
	}
	if !r.addBlockLine(r.startX, r.startY, r.startZ, r.pushDir) {
		return false
	}
	for i := 0; i < len(r.toPush); i++ {
		pos := r.toPush[i]
		if pistonIsSticky(registry.BlockOf(r.p.w.BlockAt(pos[0], pos[1], pos[2]))) && !r.addBranchingBlocks(pos) {
			return false
		}
	}
	return true
}

func (r *pistonResolver) addBlockLine(ox, oy, oz int32, direction int) bool {
	state := r.p.w.BlockAt(ox, oy, oz)
	block := registry.BlockOf(state)
	if airBlocks[block] {
		return true
	}
	if !r.p.pistonPushable(state, ox, oy, oz, r.pushDir, direction, false) {
		return true
	}
	if ox == r.x && oy == r.y && oz == r.z {
		return true
	}
	for _, pos := range r.toPush {
		if pos[0] == ox && pos[1] == oy && pos[2] == oz {
			return true
		}
	}
	numToMove := 1
	if numToMove+len(r.toPush) > 12 {
		return false
	}
	if pistonIsSticky(block) {
		bx, by, bz := pistonShift(ox, oy, oz, blocklogic.Opposite(r.pushDir), numToMove)
		prev := block
		for {
			cur := r.p.w.BlockAt(bx, by, bz)
			curBlock := registry.BlockOf(cur)
			if airBlocks[curBlock] {
				break
			}
			if !pistonCanStickToEachOther(prev, curBlock) {
				break
			}
			if !r.p.pistonPushable(cur, bx, by, bz, r.pushDir, blocklogic.Opposite(r.pushDir), false) {
				break
			}
			if bx == r.x && by == r.y && bz == r.z {
				break
			}
			numToMove++
			if numToMove+len(r.toPush) > 12 {
				return false
			}
			prev = curBlock
			if !pistonIsSticky(curBlock) {
				break
			}
			bx, by, bz = pistonShift(ox, oy, oz, blocklogic.Opposite(r.pushDir), numToMove)
		}
	}
	numMoved := 0
	for k := numToMove - 1; k >= 0; k-- {
		cx, cy, cz := pistonShift(ox, oy, oz, blocklogic.Opposite(r.pushDir), k)
		r.toPush = append(r.toPush, [3]int32{cx, cy, cz})
		numMoved++
	}
	for l := 1; ; l++ {
		qx, qy, qz := pistonShift(ox, oy, oz, r.pushDir, l)
		index := -1
		for i, pos := range r.toPush {
			if pos[0] == qx && pos[1] == qy && pos[2] == qz {
				index = i
				break
			}
		}
		if index > -1 {
			r.reorderListAtCollision(numMoved, index)
			for n := 0; n <= index+numMoved; n++ {
				pos := r.toPush[n]
				if pistonIsSticky(registry.BlockOf(r.p.w.BlockAt(pos[0], pos[1], pos[2]))) && !r.addBranchingBlocks(pos) {
					return false
				}
			}
			return true
		}
		qState := r.p.w.BlockAt(qx, qy, qz)
		qBlock := registry.BlockOf(qState)
		if airBlocks[qBlock] {
			return true
		}
		if !r.p.pistonPushable(qState, qx, qy, qz, r.pushDir, r.pushDir, true) ||
			qx == r.x && qy == r.y && qz == r.z {
			return false
		}
		if registry.PistonDestroyOnPushBlocks[qBlock] {
			r.toDestroy = append(r.toDestroy, [3]int32{qx, qy, qz})
			return true
		}
		if len(r.toPush) >= 12 {
			return false
		}
		r.toPush = append(r.toPush, [3]int32{qx, qy, qz})
		numMoved++
	}
}

func (r *pistonResolver) reorderListAtCollision(numMoved, index int) {
	head := append([][3]int32{}, r.toPush[:index]...)
	moved := append([][3]int32{}, r.toPush[len(r.toPush)-numMoved:]...)
	tail := append([][3]int32{}, r.toPush[index:len(r.toPush)-numMoved]...)
	r.toPush = append(append(head, moved...), tail...)
}

func (r *pistonResolver) addBranchingBlocks(root [3]int32) bool {
	rootBlock := registry.BlockOf(r.p.w.BlockAt(root[0], root[1], root[2]))
	for d := range 6 {
		if axisOf(d) == axisOf(r.pushDir) {
			continue
		}
		qx, qy, qz := pistonShift(root[0], root[1], root[2], d, 1)
		qBlock := registry.BlockOf(r.p.w.BlockAt(qx, qy, qz))
		if !pistonCanStickToEachOther(rootBlock, qBlock) {
			continue
		}
		if !r.addBlockLine(qx, qy, qz, d) {
			return false
		}
	}
	return true
}

func axisOf(d int) int {
	switch d {
	case dirDown, dirUp:
		return 0
	case dirWest, dirEast:
		return 1
	default:
		return 2
	}
}

func (p *Physics) pistonMoveBlocks(x, y, z int32, dir int, extending, sticky bool, changes *[]BlockChange) bool {
	fx, fy, fz := pistonShift(x, y, z, dir, 1)
	if !extending {
		if hs := p.w.BlockAt(fx, fy, fz); registry.BlockOf(hs) == registry.BlockPistonHead {
			p.writeBlock(fx, fy, fz, airState)
		}
	}
	r := p.newPistonResolver(x, y, z, dir, extending)
	if !r.resolve() {
		return false
	}
	states := make([]uint16, len(r.toPush))
	for i, pos := range r.toPush {
		states[i] = p.w.BlockAt(pos[0], pos[1], pos[2])
	}
	pushDir := dir
	if !extending {
		pushDir = blocklogic.Opposite(dir)
	}
	destroyed := make([]uint16, len(r.toDestroy))
	for j, pos := range slices.Backward(r.toDestroy) {
		x, y, z := pos[0], pos[1], pos[2]
		state := p.w.BlockAt(x, y, z)
		destroyed[j] = state
		tag, _ := p.w.BlockEntityTag(x, y, z)
		p.setClient(x, y, z, airState, changes)
		drop := Effect{BreakDrop: state, BreakTag: tag, X: x, Y: y, Z: z}
		if registry.BlockOf(state) == registry.BlockDecoratedPot {
			drop.PotLoot = p.rollPotLoot(x, y, z, tag)
		}
		p.w.RemoveBlockEntity(x, y, z)
		p.effects = append(p.effects, drop,
			Effect{GameEvent: registry.GameEventBlockDestroy, GameEventAffected: state, X: x, Y: y, Z: z})
	}
	dests := make(map[[3]int32]bool, len(r.toPush)+1)
	for _, pos := range r.toPush {
		dx, dy, dz := pistonShift(pos[0], pos[1], pos[2], pushDir, 1)
		dests[[3]int32{dx, dy, dz}] = true
	}
	if extending {
		dests[[3]int32{fx, fy, fz}] = true
	}
	for j, pos := range slices.Backward(r.toPush) {

		dx, dy, dz := pistonShift(pos[0], pos[1], pos[2], pushDir, 1)
		rideState := movingPistonStateOf(dir, false)
		p.writeBlock(dx, dy, dz, rideState)
		p.shapeUpdateNeighbors(dx, dy, dz, changes)
		p.rideCells = append(p.rideCells, [3]int32{dx, dy, dz})
		p.pistonRideCreate([3]int32{dx, dy, dz}, rideState, states[j], dir, extending, false)
	}
	if extending {
		rideState := movingPistonStateOf(dir, sticky)
		p.writeBlock(fx, fy, fz, rideState)
		p.shapeUpdateNeighbors(fx, fy, fz, changes)
		p.rideCells = append(p.rideCells, [3]int32{fx, fy, fz})
		p.pistonRideCreate([3]int32{fx, fy, fz}, rideState, pistonHeadStateOf(dir, sticky), dir, true, true)
	}
	for _, pos := range r.toPush {
		if dests[pos] {
			continue
		}
		p.setClientMoved(pos[0], pos[1], pos[2], airState, changes)
	}
	for _, pos := range r.toPush {
		if dests[pos] {
			continue
		}
		p.shapeUpdateNeighbors(pos[0], pos[1], pos[2], changes)
	}
	for j, pos := range slices.Backward(r.toDestroy) {

		p.redstoneAfterRemoval(pos[0], pos[1], pos[2], destroyed[j], false, false, changes)
		p.shapeUpdateNeighbors(pos[0], pos[1], pos[2], changes)
		p.wakeNeighbors(pos[0], pos[1], pos[2], destroyed[j], destroyed[j], changes, wakeWithShapePass)
	}
	for j, pos := range slices.Backward(r.toPush) {

		p.wakeNeighbors(pos[0], pos[1], pos[2], states[j], states[j], changes, wakeWithShapePass)
	}
	if extending {
		head := pistonHeadStateOf(dir, sticky)
		p.wakeNeighbors(fx, fy, fz, head, head, changes, wakeWithShapePass)
	}
	return true
}

func (p *Physics) rollPotLoot(x, y, z int32, tag nbt.Compound) *[1]protocol.ItemStack {
	table, ok := nbt.Get[nbt.String](tag, "LootTable")
	if !ok || p.FillPistonPot == nil {
		return nil
	}
	seed, _ := nbt.LongValue(tag["LootTableSeed"])
	if pot := p.w.BlockEntity(x, y, z); pot != nil {
		pot.Use(func(b *BlockEntity) { b.LootTable = "" })
	}
	var slot [1]protocol.ItemStack
	// Loot listeners can reenter physics.
	p.mu.Unlock()
	defer p.mu.Lock()
	p.FillPistonPot(p.w, x, y, z, string(table), seed, slot[:])
	return &slot
}

func (p *Physics) pistonWriteBase(x, y, z int32, state, oldState uint16, changes *[]BlockChange) {
	p.setClientMoved(x, y, z, state, changes)
	p.wakeNeighbors(x, y, z, oldState, oldState, changes, wakeWithShapePass)
	p.shapeUpdateNeighbors(x, y, z, changes)
}

func (p *Physics) pistonRemoveFront(x, y, z int32, changes *[]BlockChange) {
	if p.w.BlockAt(x, y, z) == airState {
		return
	}
	p.w.RemoveBlockEntity(x, y, z)
	p.setMoved(x, y, z, airState, changes)
	p.shapeUpdateNeighbors(x, y, z, changes)
}

func (p *Physics) pistonRideCreate(pos [3]int32, rideState, movedState uint16, dir int, extending, isSource bool) {
	if !p.w.setPistonRide(pistonRide{
		x: pos[0], y: pos[1], z: pos[2],
		movedState:  movedState,
		dir:         int8(dir),
		extending:   extending,
		isSource:    isSource,
		createdTick: p.now,
	}) {
		return
	}
	if _, ok := p.rideSet[pos]; !ok {
		p.rides = append(p.rides, pos)
		p.rideSet[pos] = struct{}{}
	}
	p.schedulePistonFinalize(pos[0], pos[1], pos[2], p.now+2)
}

func (p *Physics) pistonLandedHooks(x, y, z int32, oldState uint16, changes *[]BlockChange) {
	for _, d := range updateShapeOrder {
		p.shapeUpdate(x, y, z, [3]int32{-d[0], -d[1], -d[2]}, changes)
	}
	p.redstoneOnPlace(x, y, z, oldState, changes)
	if registry.BlockOf(p.w.BlockAt(x, y, z)) == registry.BlockFrostedIce {
		p.schedule(x, y, z, p.now+frostedIcePlaceDelay(p.rng))
	}
}

func (p *Physics) pistonEventTick(x, y, z int32, state uint16, event uint8, changes *[]BlockChange) {
	block := registry.BlockOf(state)
	if !pistonBlocks[block] {
		return
	}
	sticky := block == registry.BlockStickyPiston
	typ := int(event&3) - 1
	eventDir := int(event >> 2)
	p.pistonTriggerEvent(x, y, z, sticky, eventDir, typ, changes)
}

func (p *Physics) pistonTriggerEvent(x, y, z int32, sticky bool, eventDir, typ int, changes *[]BlockChange) bool {
	dir := facingOfState(p.w.BlockAt(x, y, z))
	powered := p.pistonNeighborSignal(x, y, z, dir)
	if typ != 0 && powered {
		p.setClient(x, y, z, pistonStateOf(sticky, dir, true), changes)
		return false
	}
	if typ == 0 && !powered {
		return false
	}
	if p.listens(HookPiston) && p.pistonVetoed(x, y, z, dir, typ, sticky) {
		return false
	}
	if typ == 0 {
		if !p.pistonMoveBlocks(x, y, z, dir, true, sticky, changes) {
			return false
		}
		p.pistonWriteBase(x, y, z, pistonStateOf(sticky, dir, true), pistonStateOf(sticky, dir, false), changes)
		p.effects = append(p.effects, Effect{
			SoundID: registry.SoundBlockPistonExtend,
			X:       x, Y: y, Z: z, Volume: 0.5,
			Pitch:             p.rng.Float32()*0.25 + 0.6,
			HasBlockAction:    true,
			BlockAction:       0,
			BlockActionData:   uint8(eventDir),
			BlockActionBlock:  pistonBlockID(sticky),
			GameEvent:         GameEventBlockActivate,
			GameEventAffected: pistonStateOf(sticky, dir, true),
		})
		return true
	}
	fx, fy, fz := pistonShift(x, y, z, dir, 1)
	if _, ok := p.w.pistonRideAt(fx, fy, fz); ok {
		p.pistonForceFinalize(fx, fy, fz, changes)
	}
	movingState := movingPistonStateOf(dir, sticky)
	p.writeBlock(x, y, z, movingState)
	p.pistonRideCreate([3]int32{x, y, z}, movingState, pistonStateOf(sticky, eventDir, false), dir, false, true)
	p.wakeNeighbors(x, y, z, movingState, movingState, changes, wakeWithShapePass)
	p.shapeUpdateNeighbors(x, y, z, changes)
	if sticky {
		abort := false
		tx, ty, tz := pistonShift(x, y, z, dir, 2)
		ts := p.w.BlockAt(tx, ty, tz)
		if registry.BlockOf(ts) == registry.BlockMovingPiston {
			if r, ok := p.w.pistonRideAt(tx, ty, tz); ok &&
				r.extending && int(r.dir) == dir {
				p.pistonForceFinalize(tx, ty, tz, changes)
				abort = true
			}
		}
		if !abort {
			if typ == 1 {
				tState := p.w.BlockAt(tx, ty, tz)
				if !airBlocks[registry.BlockOf(tState)] && p.pistonPushable(tState, tx, ty, tz, blocklogic.Opposite(dir), dir, false) &&
					p.pistonPullable(registry.BlockOf(tState)) {
					p.pistonMoveBlocks(x, y, z, dir, false, sticky, changes)
				} else {
					p.pistonRemoveFront(fx, fy, fz, changes)
				}
			} else {
				p.pistonRemoveFront(fx, fy, fz, changes)
			}
		}
	} else {
		p.pistonRemoveFront(fx, fy, fz, changes)
	}
	p.effects = append(p.effects, Effect{
		SoundID: registry.SoundBlockPistonContract,
		X:       x, Y: y, Z: z, Volume: 0.5,
		Pitch:             p.rng.Float32()*0.15 + 0.6,
		HasBlockAction:    true,
		BlockAction:       uint8(typ),
		BlockActionData:   uint8(eventDir),
		BlockActionBlock:  pistonBlockID(sticky),
		GameEvent:         GameEventBlockDeactivate,
		GameEventAffected: movingState,
	})
	return true
}

func (p *Physics) pistonPullable(b registry.Block) bool {
	return pistonBlocks[b] || (!registry.PistonImmovableBlocks[b] &&
		!registry.PistonDestroyOnPushBlocks[b] && !registry.PistonPushOnlyBlocks[b])
}

func pistonBlockID(sticky bool) int32 {
	if sticky {
		return protocol.BlockStickyPiston
	}
	return protocol.BlockPiston
}

func (p *Physics) pistonCheckIfExtend(x, y, z int32, state uint16, changes *[]BlockChange) {
	dir := facingOfState(state)
	extended := registry.StateBool(state, registry.PropExtended)
	typ := 0
	if p.pistonNeighborSignal(x, y, z, dir) {
		if extended {
			return
		}
		r := p.newPistonResolver(x, y, z, dir, true)
		if !r.resolve() {
			return
		}
	} else {
		if !extended {
			return
		}
		typ = 1
		tx, ty, tz := pistonShift(x, y, z, dir, 2)
		ts := p.w.BlockAt(tx, ty, tz)
		if registry.BlockOf(ts) == registry.BlockMovingPiston && facingOfState(ts) == dir {
			if r, ok := p.w.pistonRideAt(tx, ty, tz); ok &&
				r.extending && int(r.dir) == dir &&
				p.now >= r.createdTick+2 && p.handlingTick {
				typ = 2
			}
		}
	}
	p.schedulePistonEvent(x, y, z, int8(dir), uint8(typ))
}

func (p *Physics) movingPistonFinalize(x, y, z int32, changes *[]BlockChange) {
	r, ok := p.w.pistonRideAt(x, y, z)
	if !ok {
		return
	}
	if p.now < r.createdTick+2 {
		p.schedulePistonFinalize(x, y, z, r.createdTick+2)
		return
	}
	movedState := r.movedState
	rideState := p.w.BlockAt(x, y, z)
	p.w.RemoveBlockEntity(x, y, z)
	if registry.BlockOf(rideState) != registry.BlockMovingPiston {
		return
	}
	if int(movedState) < registry.StateCount && registry.BlockOf(movedState) == registry.BlockAir {
		p.writeBlock(x, y, z, airState)
		return
	}
	finalState, _ := registry.WithBool(movedState, registry.PropWaterlogged, false)
	p.setClientMoved(x, y, z, finalState, changes)
	p.pistonLandedHooks(x, y, z, rideState, changes)
	p.wakeNeighbors(x, y, z, rideState, rideState, changes, wakeWithShapePass)
	p.shapeUpdateNeighbors(x, y, z, changes)
	p.updateAsNeighbor(x, y, z, changes, false, rideState, finalState, [3]int32{})
}

func (p *Physics) pistonForceFinalize(x, y, z int32, changes *[]BlockChange) {
	r, ok := p.w.pistonRideAt(x, y, z)
	if !ok {
		return
	}
	if p.now >= r.createdTick+3 {
		return
	}
	rideState := p.w.BlockAt(x, y, z)
	p.w.RemoveBlockEntity(x, y, z)
	if registry.BlockOf(rideState) != registry.BlockMovingPiston {
		return
	}
	p.cancelPistonFinalize(x, y, z)
	finalState := uint16(airState)
	if !r.isSource {
		finalState = r.movedState
	}
	p.setClientMoved(x, y, z, finalState, changes)
	if !r.isSource {
		p.pistonLandedHooks(x, y, z, rideState, changes)
	}
	p.wakeNeighbors(x, y, z, rideState, rideState, changes, wakeWithShapePass)
	p.shapeUpdateNeighbors(x, y, z, changes)
	p.updateAsNeighbor(x, y, z, changes, false, rideState, finalState, [3]int32{})
}

func (p *Physics) pistonVetoed(x, y, z int32, dir, typ int, sticky bool) bool {
	d := HookDecision{Kind: HookPiston, X: x, Y: y, Z: z, Old: p.w.BlockAt(x, y, z), Dir: dir, Extending: typ == 0}
	if typ == 0 {
		r := p.newPistonResolver(x, y, z, dir, true)
		if !r.resolve() {
			return false
		}
		d.Blocks = append(append(d.Blocks, r.toPush...), r.toDestroy...)
	} else if sticky && typ == 1 {
		tx, ty, tz := pistonShift(x, y, z, dir, 2)
		ts := p.w.BlockAt(tx, ty, tz)
		if !airBlocks[registry.BlockOf(ts)] && p.pistonPushable(ts, tx, ty, tz, blocklogic.Opposite(dir), dir, false) &&
			p.pistonPullable(registry.BlockOf(ts)) {
			d.Blocks = [][3]int32{{tx, ty, tz}}
		}
	}
	return p.ask(&d)
}

func (p *Physics) TakeRideCells() [][3]int32 {
	out := p.rideCells
	p.rideCells = nil
	return out
}
