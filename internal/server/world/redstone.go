package world

import (
	"strconv"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

const (
	dirDown = iota
	dirUp
	dirNorth
	dirSouth
	dirWest
	dirEast
	dirCount
)

var dirDelta = [dirCount][3]int32{
	{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0},
}

var updateNeighborOrder = [6]int{dirWest, dirEast, dirDown, dirUp, dirNorth, dirSouth}

var (
	isWire             = blockSet(registry.BlockRedstoneWire)
	isTorch            = blockSet(registry.BlockRedstoneTorch, registry.BlockRedstoneWallTorch)
	diodeBlocks        = blockSet(registry.BlockRepeater, registry.BlockComparator)
	isObserver         = blockSet(registry.BlockObserver)
	isLamp             = blockSet(registry.BlockRedstoneLamp)
	isRedstoneBlk      = blockSet(registry.BlockRedstoneBlock)
	isTntBlock         = blockSet(registry.BlockTnt)
	pistonBlocks       = blockSet(registry.BlockPiston, registry.BlockStickyPiston)
	isDispenser        = blockSet(registry.BlockDispenser)
	isDropper          = blockSet(registry.BlockDropper)
	isCommandBlock     = blockSet(registry.BlockCommandBlock, registry.BlockChainCommandBlock, registry.BlockRepeatingCommandBlock)
	isHopper           = blockSet(registry.BlockHopper)
	isBell             = blockSet(registry.BlockBell)
	isDaylightDetector = blockSet(registry.BlockDaylightDetector)
	isTripwire         = blockSet(registry.BlockTripwire)
	isTripHook         = blockSet(registry.BlockTripwireHook)
	isSpeleothem       = blockSet(registry.BlockPointedDripstone, registry.BlockSulfurSpike)
	shelfBlocks        = registry.BlocksOf(func(b registry.Block) bool { return b.Type() == registry.BlockTypeShelf })
)

var (
	isPressurePlate = signalSourcesInGroup(registry.GroupPressurePlate)
	isButton        = signalSourcesInGroup(registry.GroupButton)
	isDoorLike      = registry.BlocksOf(func(b registry.Block) bool {
		return b.InGroup(registry.GroupDoor) || b.InGroup(registry.GroupTrapdoor) || b.InGroup(registry.GroupFenceGate)
	})
	isBed = registry.BlocksInGroup(registry.GroupBed)
)

func init() {
	buildSignalKinds()
	buildReactKinds()
}

func signalSourcesInGroup(group registry.BlockGroup) *[registry.BlockCount]bool {
	return registry.BlocksOf(func(b registry.Block) bool {
		switch {
		case isWire[b], isTorch[b], diodeBlocks[b], isLamp[b], isRedstoneBlk[b]:
			return false
		}
		return b.IsRedstoneSignalSource() && b.InGroup(group)
	})
}

func blocksNamed(names ...string) *[registry.BlockCount]bool {
	t := new([registry.BlockCount]bool)
	for _, name := range names {
		b, ok := registry.BlockByName(name)
		if !ok {
			panic("world: unknown block " + name)
		}
		t[b] = true
	}
	return t
}

func atoiOr(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}

func stateIntOr(state uint16, prop registry.Prop, def int) int {
	if n, ok := registry.StateInt(state, prop); ok {
		return n
	}
	return def
}

func stateInTag(state uint16, t registry.BlockTagID) bool {
	return int(state) < registry.StateCount && registry.BlockOf(state).InTag(t)
}

func crafterFront(state uint16) int {
	front, _, _ := strings.Cut(registry.StateValue(state, registry.PropOrientation), "_")
	return registry.FacingIndex(front)
}

func facingOfState(state uint16) int { return registry.StateFacing(state) }

const redstoneTickEvent = 1<<5 | 1<<6 | 1<<7 | 2

const (
	torchTickDelay   = 2
	lampOffDelay     = 4
	plateTickDelay   = 20
	buttonTicksStone = 20
	buttonTicksWood  = 30
	torchBurnoutFuse = 160
	repeaterDelayMax = 4
	dispenserDelay   = 4

	crafterDelay = 4

	weightedPlateTickDelay = 10
)

func (p *Physics) redstoneAfterRemoval(x, y, z int32, oldState uint16, byPiston, entityReplaced bool, changes *[]BlockChange) {
	if int(oldState) >= registry.StateCount {
		return
	}
	oldBlock := registry.BlockOf(oldState)
	switch {
	case isWire[oldBlock]:
		p.wireAfterRemoval(x, y, z, oldState, changes)
	case isTorch[oldBlock]:
		p.redstoneWakeAround(x, y, z, changes)
	case railBlocks[oldBlock]:
		if !byPiston {
			if _, slope := ascendingTo[registry.StateValue(oldState, registry.PropShape)]; slope {
				p.wireWakeNeighbors(x, y+1, z, changes)
			}
			if oldBlock != registry.BlockRail {
				p.wireWakeNeighbors(x, y, z, changes)
				p.wireWakeNeighbors(x, y-1, z, changes)
			}
		}
	case isPressurePlate[oldBlock]:
		if !byPiston && plateCurrentSignal(oldBlock, oldState) > 0 {
			p.plateUpdateNeighbours(x, y, z, changes)
		}
	case isButton[oldBlock]:
		if !byPiston && registry.StatePowered(oldState) {
			p.buttonUpdateNeighbours(x, y, z, oldState, changes)
		}
	case oldBlock == registry.BlockLever:
		if !byPiston && registry.StatePowered(oldState) {
			p.levitateNeighbours(x, y, z, oldState, changes)
		}
	case isTripwire[oldBlock]:
		if !byPiston && registry.BlockOf(p.w.BlockAt(x, y, z)) != oldBlock {
			if state, ok := registry.WithBool(oldState, registry.PropPowered, true); ok {
				p.tripwireUpdateSource(x, y, z, state, changes, &p.effects)
			}
		}
	case oldBlock == registry.BlockLectern:
		if registry.BlockOf(p.w.BlockAt(x, y, z)) != oldBlock && registry.StatePowered(oldState) {
			p.wireWakeNeighbors(x, y-1, z, changes)
		}
	case isLightningRod(oldState):
		if registry.BlockOf(p.w.BlockAt(x, y, z)) != oldBlock && registry.StatePowered(oldState) {
			p.lightningRodUpdateNeighbours(x, y, z, facingOfState(oldState), changes)
		}
	case isSculkSensor(oldBlock):
		if registry.BlockOf(p.w.BlockAt(x, y, z)) != oldBlock && registry.StateValue(oldState, registry.PropSculkSensorPhase) == "active" {
			p.sculkUpdateNeighbours(x, y, z, changes)
		}
	case isTripHook[oldBlock]:
		if !byPiston && registry.BlockOf(p.w.BlockAt(x, y, z)) != oldBlock {
			p.tripHookOnRemoved(x, y, z, facingOfState(oldState), tripHookAttached(oldState), registry.StatePowered(oldState), changes, &p.effects)
		}
	case oldBlock == registry.BlockComparator:
		p.repeaterWakeFront(x, y, z, facingOfState(oldState), changes)
	case isObserver[oldBlock]:
		p.observerAfterRemoval(x, y, z, oldState, changes)
	case oldBlock == registry.BlockPistonHead:
		headFacing := facingOfState(oldState)
		bx, by, bz := pistonShift(x, y, z, blocklogic.Opposite(headFacing), 1)
		if p.pistonFittingBase(bx, by, bz, headFacing, registry.StateValue(oldState, registry.PropType) == "sticky") {
			p.breakWithDrop(bx, by, bz, changes)
		}
	case oldBlock == registry.BlockMovingPiston:
		if !entityReplaced {
			p.w.RemoveBlockEntity(x, y, z)
		}
		bx, by, bz := pistonShift(x, y, z, blocklogic.Opposite(facingOfState(oldState)), 1)
		if bs := p.w.BlockAt(bx, by, bz); pistonBlocks[registry.BlockOf(bs)] && registry.StateBool(bs, registry.PropExtended) {
			p.setBeforeShapes(bx, by, bz, airState, changes)
			p.shapeUpdateNeighbors(bx, by, bz, changes)
		}
	case shelfBlocks[oldBlock]:
		p.shelfPowerDownNeighbors(x, y, z, facingOfState(oldState), changes)
	}
}

func (p *Physics) redstoneOnPlace(x, y, z int32, oldState uint16, changes *[]BlockChange) {
	state := p.w.BlockAt(x, y, z)
	block := registry.BlockOf(state)
	switch {
	case isWire[block]:
		p.wireOnPlace(x, y, z, changes)
	case isTripwire[block]:
		if !isTripwire[registry.BlockOf(oldState)] {
			p.tripwireOnPlace(x, y, z, state, changes, &p.effects)
		}
	case isTorch[block]:
		p.redstoneWakeAround(x, y, z, changes)
	case block == registry.BlockTurtleEgg:
		p.turtleEggSparkles(x, y, z, &p.effects)
	case block == registry.BlockRepeater, block == registry.BlockComparator:
		p.repeaterWakeFront(x, y, z, facingOfState(state), changes)
	case isObserver[block]:
		p.observerOnPlace(x, y, z, state, changes)
	case pistonBlocks[block]:
		if registry.BlockOf(oldState) == block || p.w.BlockEntity(x, y, z) != nil {
			return
		}
		p.pistonCheckIfExtend(x, y, z, state, changes)
	case isHopper[block]:
		enabled := !p.hasNeighborSignal(x, y, z)
		if registry.StateEnabled(state) != enabled {
			want, _ := registry.WithBool(state, registry.PropEnabled, enabled)
			p.setClientShaped(x, y, z, want, changes)
		}
	case isCopperBulb(block):
		if registry.BlockOf(oldState) != block {
			p.copperBulbFlip(x, y, z, state, changes, false)
		}
	case block == registry.BlockComposter:
		p.composterOnPlace(x, y, z, state)
	case block == registry.BlockTarget:
		p.targetOnPlace(x, y, z, state, oldState, changes)
	case isSculkSensor(block):
		p.sculkOnPlace(x, y, z, state, oldState, changes)
	case isLightningRod(state):
		p.lightningRodOnPlace(x, y, z, state, oldState)
	case shelfBlocks[block]:
		if registry.StatePowered(state) {
			p.shelfPowerUp(x, y, z, oldState, changes)
		} else {
			p.shelfPowerDownNeighbors(x, y, z, facingOfState(state), changes)
		}
	}
}

func (p *Physics) CrafterPlacement(x, y, z int32) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.hasNeighborSignal(x, y, z)
}

func (p *Physics) ScheduleCrafter(x, y, z int32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.schedule(x, y, z, p.now+crafterDelay)
}

func (p *Physics) setCrafterTriggered(x, y, z int32, triggered bool) {
	if be := p.w.BlockEntity(x, y, z); be != nil && be.Kind == KindCrafter {
		be.Use(func(b *BlockEntity) {
			b.Triggered = int(boolByte(triggered))
			p.w.TouchEntity(b)
		})
	}
}

func (p *Physics) redstoneNeighborChanged(x, y, z int32, cur uint16, changes *[]BlockChange, placed, source bool) {
	kind := reactKindOf(cur)
	if placed {
		switch kind {
		case reactWire, reactTorch, reactRail, reactTNT, reactHopper, reactPiston:
		default:
			return
		}
	}
	switch kind {
	case reactWire:
		if !p.wireCanSurvive(x, y, z) {
			p.dropBlock(x, y, z, cur, changes)
			return
		}
		p.wireUpdatePower(x, y, z, cur, changes)
	case reactTorch:
		lit := registry.StateLit(cur)
		block := registry.BlockOf(cur)
		if lit == p.torchShouldBeLit(x, y, z, block, cur) && !p.willBlockTick(blockKey{x, y, z}, block) {
			p.schedulePriority(x, y, z, p.now+torchTickDelay, tickPriorityNormal)
		}
	case reactRail:
		if !canSurvive(p.w, x, y, z, cur) {
			p.dropBlock(x, y, z, cur, changes)
			return
		}
		p.railUpdatePowered(x, y, z, cur, changes)
		if source && registry.BlockOf(cur) == registry.BlockRail && p.railPotentialConnections(x, y, z) == 3 {
			if r, ok := p.railAround(x, y, z, cur); ok {
				r.updateDir(false, p.hasNeighborSignal(x, y, z), changes)
			}
		}
	case reactRepeater:
		if !canSurvive(p.w, x, y, z, cur) {
			p.dropBlock(x, y, z, cur, changes)
			return
		}
		facing := facingOfState(cur)
		if p.repeaterLocked(x, y, z, facing) {
			return
		}
		p.repeaterCheckTickOnNeighbor(x, y, z, registry.StatePowered(cur), repeaterDelayOf(cur), facing)
	case reactComparator:
		if !canSurvive(p.w, x, y, z, cur) {
			p.dropBlock(x, y, z, cur, changes)
			return
		}
		p.comparatorCheckTickOnNeighbor(x, y, z, cur, p.now)
	case reactLamp:
		lit := registry.StateLit(cur)
		if lit != p.hasNeighborSignal(x, y, z) {
			if lit {
				p.schedulePriority(x, y, z, p.now+lampOffDelay, tickPriorityNormal)
			} else if p.redstonePower(x, y, z, 0, 15) > 0 {
				p.setClientShaped(x, y, z, lampLit, changes)
			}
		}
	case reactTNT:
		if p.hasNeighborSignal(x, y, z) && p.w.TNTExplodes() && !p.tntPrimeVetoed(x, y, z) {
			p.setBeforeShapes(x, y, z, airState, changes)
			p.shapeUpdateNeighbors(x, y, z, changes)
			p.primeTNT(x, y, z)
		}
	case reactNoteBlock:
		p.noteBlockNeighborChanged(x, y, z, cur, changes, placed)
	case reactSkull:
		if !placed {
			if signal := p.hasNeighborSignal(x, y, z); registry.StatePowered(cur) != signal {
				want, _ := registry.WithBool(cur, registry.PropPowered, signal)
				p.setClientShaped(x, y, z, want, changes)
			}
		}
	case reactBigDripleaf:
		if !placed && p.hasNeighborSignal(x, y, z) {
			p.dripleafReset(x, y, z, cur, changes)
		}
	case reactPlateOrButton:
	case reactDoorLike:
		p.doorLikeNeighborChanged(x, y, z, registry.BlockOf(cur), cur, changes, p.effectsBuffer())
	case reactBell:
		powered := p.hasNeighborSignal(x, y, z)
		if registry.StatePowered(cur) != powered {
			if powered {
				p.ringBell(x, y, z, facingOfState(cur))
			}
			want, _ := registry.WithBool(cur, registry.PropPowered, powered)
			p.setClientShaped(x, y, z, want, changes)
		}
	case reactCopperBulb:
		if placed {
			return
		}
		p.copperBulbFlip(x, y, z, cur, changes, true)
	case reactShelf:
		if placed {
			return
		}
		powered := p.hasNeighborSignal(x, y, z)
		if registry.StatePowered(cur) != powered {
			want, _ := registry.WithBool(cur, registry.PropPowered, powered)
			if !powered {
				want, _ = registry.WithProp(want, registry.PropSideChain, "unconnected")
			}
			p.setShelfState(x, y, z, want, changes)
			if powered {
				p.shelfPowerUp(x, y, z, cur, changes)
			} else {
				p.shelfPowerDownNeighbors(x, y, z, facingOfState(cur), changes)
			}
			sound := registry.SoundBlockShelfDeactivate
			if powered {
				sound = registry.SoundBlockShelfActivate
			}
			p.effects = append(p.effects, Effect{
				SoundID: sound, X: x, Y: y, Z: z, Volume: 1, Pitch: 1,
				GameEvent: activateGameEvent(powered), GameEventAffected: want,
			})
		}
	case reactDispenser:
		powered := p.hasNeighborSignal(x, y, z) || p.hasNeighborSignal(x, y+1, z)
		triggered := registry.StateBool(cur, registry.PropTriggered)
		if powered && !triggered {
			p.schedulePriority(x, y, z, p.now+dispenserDelay, tickPriorityNormal)
			want, _ := registry.WithBool(cur, registry.PropTriggered, true)
			p.setClientShaped(x, y, z, want, changes)
		} else if !powered && triggered {
			want, _ := registry.WithBool(cur, registry.PropTriggered, false)
			p.setClientShaped(x, y, z, want, changes)
		}
	case reactCrafter:
		if placed {
			return
		}
		powered := p.hasNeighborSignal(x, y, z)
		triggered := registry.StateBool(cur, registry.PropTriggered)
		switch {
		case powered && !triggered:
			p.schedule(x, y, z, p.now+crafterDelay)
			want, _ := registry.WithBool(cur, registry.PropTriggered, true)
			p.setClientShaped(x, y, z, want, changes)
			p.setCrafterTriggered(x, y, z, true)
		case !powered && triggered:
			want, _ := registry.WithProps(cur, registry.PropValue{P: registry.PropTriggered, V: "false"}, registry.PropValue{P: registry.PropCrafting, V: "false"})
			p.setClientShaped(x, y, z, want, changes)
			p.setCrafterTriggered(x, y, z, false)
		}
	case reactCommandBlock:
		p.commandBlockPowerChanged(x, y, z, registry.BlockOf(cur), cur)
	case reactStructureBlock:
		p.structureBlockPowerChanged(x, y, z)
	case reactTestBlock:
		p.testBlockNeighborChanged(x, y, z, cur)
	case reactHopper:
		enabled := !p.hasNeighborSignal(x, y, z)
		if registry.StateEnabled(cur) != enabled {
			want, _ := registry.WithBool(cur, registry.PropEnabled, enabled)
			p.setClientShaped(x, y, z, want, changes)
		}
	case reactPiston:
		p.pistonCheckIfExtend(x, y, z, cur, changes)
	case reactPistonHead:
		if p.pistonHeadCanSurvive(x, y, z, cur) {
			bx, by, bz := pistonShift(x, y, z, blocklogic.Opposite(facingOfState(cur)), 1)
			p.redstoneNeighborChanged(bx, by, bz, p.w.BlockAt(bx, by, bz), changes, false, false)
		}
	}
}

func (p *Physics) effectsBuffer() *[]Effect {
	return &p.effects
}

func (p *Physics) ringBell(x, y, z int32, dir int) {
	p.effects = append(p.effects, Effect{
		SoundID: registry.SoundBlockBellUse, GameEvent: gameEventBlockChange,
		X: x, Y: y, Z: z, Volume: 2,
		Pitch:            1,
		HasBlockAction:   true,
		BlockAction:      1,
		BlockActionData:  uint8(dir),
		BlockActionBlock: protocol.BlockBell,
	})
}

func (p *Physics) shapeUpdate(x, y, z int32, d [3]int32, changes *[]BlockChange) {
	if !p.chainStart(x, y, z) {
		return
	}
	p.shapeUpdateBody(x, y, z, d, changes)
	p.chainEnd()
}

func (p *Physics) shapeUpdateBody(x, y, z int32, d [3]int32, changes *[]BlockChange) {
	state := p.w.BlockAt(x, y, z)
	if state == airState {
		return
	}
	block := registry.BlockOf(state)
	if block == registry.BlockWater || block == registry.BlockBubbleColumn {
		p.bubbleShapeUpdate(x, y, z, state, blocklogic.Opposite(directionOf(d)))
		return
	}
	if !currentBlockUpdateDispatch().shape[block] {
		return
	}
	if block.IsCrossCollision() || block.IsWall() {
		p.connectingShapeUpdate(x, y, z, d, state, block, changes)
		return
	}
	if plantBodyBlocks[block] {
		toward := blocklogic.Opposite(directionOf(d))
		if toward != directionOf(growingPlantOf(block).dir) {
			return
		}
		next := plantBodyShapeUpdate(p.rng, state, toward, p.w.BlockAt(x-d[0], y-d[1], z-d[2]))
		if next != state {
			p.setClientShaped(x, y, z, next, changes)
		}
		return
	}
	if block == registry.BlockFarmland || block == registry.BlockDirtPath {
		if d == [3]int32{0, -1, 0} {
			p.soilShapeUpdate(x, y, z, block)
		}
		return
	}
	if block == registry.BlockBambooSapling {
		if blocklogic.Opposite(directionOf(d)) == dirUp && registry.BlockOf(p.w.BlockAt(x, y+1, z)) == registry.BlockBamboo {
			p.setClientShaped(x, y, z, registry.BlockBamboo.DefaultState(), changes)
		}
		return
	}
	if block == registry.BlockCreakingHeart {
		p.schedule(x, y, z, p.now+1)
		return
	}
	if block == registry.BlockPotentSulfur {
		p.potentSulfurShapeUpdate(x, y, z, state, changes)
		return
	}
	if isSpeleothem[block] {
		p.speleothemShapeUpdate(x, y, z, d, state, changes)
		return
	}
	if isWire[block] {
		p.wireUpdateShape(x, y, z, state, blocklogic.Opposite(directionOf(d)), changes)
		return
	}
	if block.InTag(registry.TagIDCampfires) {
		p.campfireShapeUpdate(x, y, z, d, state, changes)
		return
	}
	if block == registry.BlockRepeater {
		p.repeaterShapeUpdate(x, y, z, d, state, changes)
		return
	}
	if isObserver[block] {
		if !registry.StatePowered(state) {
			if vd := blocklogic.Opposite(directionOf(d)); vd == facingOfState(state) {
				p.schedulePriority(x, y, z, p.now+observerDelay, tickPriorityNormal)
			}
		}
		return
	}
	if block.IsLeaves() {
		from := [3]int32{x - d[0], y - d[1], z - d[2]}
		if p.listens(HookPhysics) && p.physicsVetoed(x, y, z, from) {
			return
		}
		p.leafShapeUpdate(x, y, z, state, p.w.BlockAt(from[0], from[1], from[2]))
		return
	}
	if block == registry.BlockPistonHead {
		if directionOf(d) == facingOfState(state) && !p.pistonHeadCanSurvive(x, y, z, state) {
			p.breakWithDrop(x, y, z, changes)
		}
		return
	}
	if isTripwire[block] {
		if vd := blocklogic.Opposite(directionOf(d)); vd != dirUp && vd != dirDown {
			connected := blocklogic.TripwireConnects(p.w.BlockAt(x+dirDelta[vd][0], y, z+dirDelta[vd][2]), vd)
			if connected != registry.StateBool(state, blocklogic.SideProp(vd)) {
				np, _ := registry.WithBool(state, blocklogic.SideProp(vd), connected)
				p.setClientShaped(x, y, z, np, changes)
			}
		}
		return
	}
	if block == registry.BlockNoteBlock {
		p.noteBlockShapeUpdate(x, y, z, d, state, changes)
		return
	}
	if block == registry.BlockBell {
		p.bellShapeUpdate(x, y, z, d, state, changes)
		return
	}
	if block == registry.BlockChorusPlant {
		p.chorusPlantShapeUpdate(x, y, z, d, changes)
		return
	}
	if block == registry.BlockPaleHangingMoss {
		if next := hangingMossShapeUpdate(state, p.w.BlockAt(x, y-1, z)); next != state {
			p.setClientShaped(x, y, z, next, changes)
		}
		return
	}
	if isDoublePlantHalf(block, state) {
		if p.listens(HookPhysics) && p.physicsVetoed(x, y, z, [3]int32{x - d[0], y - d[1], z - d[2]}) {
			return
		}
		p.doublePlantUpdate(x, y, z, block, state, [3]int32{-d[0], -d[1], -d[2]}, changes)
		return
	}
	if block == registry.BlockAttachedMelonStem || block == registry.BlockAttachedPumpkinStem {
		if next, ok := attachedStemShape(state, [3]int32{-d[0], -d[1], -d[2]}, p.w.BlockAt(x-d[0], y-d[1], z-d[2])); ok {
			p.setClientShaped(x, y, z, next, changes)
			return
		}
	}
	if survivalOf[state].watch != 0 && !railBlocks[block] && !isDoorLike[block] {
		toward := blocklogic.Opposite(directionOf(d))
		if block == registry.BlockComparator {
			if toward == dirDown && !canSurvive(p.w, x, y, z, state) {
				p.popBlock(x, y, z, state, changes)
			}
			return
		}
		if p.supportCheck(x, y, z, state, toward, changes, true) {
			return
		}
	}
	if isDoorLike[block] {
		p.doorLikeShapeUpdate(x, y, z, d, changes)
	}
	if isBed[block] {
		p.bedShapeUpdate(x, y, z, d, changes)
	}
	if IsChestBlock(block) {
		next := p.chestShapeUpdate(x, y, z, state, d)
		if block.InTag(registry.TagIDCopperChests) {
			next = p.copperChestShapeUpdate(x, y, z, next, d)
		}
		p.setShaped(x, y, z, next, changes)
	}
}

func (p *Physics) connectingShapeUpdate(x, y, z int32, d [3]int32, state uint16, block registry.Block, changes *[]BlockChange) {
	if registry.StateBool(state, registry.PropWaterlogged) {
		p.scheduleFluid(x, y, z)
	}
	toward := blocklogic.Opposite(directionOf(d))
	side := faceProps[toward]
	if block.IsWall() {
		if toward != dirDown {
			next := registry.WallStateForNeighbor(p.w, block, state, x, y, z, side)
			p.setClientShaped(x, y, z, next, changes)
		}
		return
	}
	if toward >= dirNorth {
		neighbour := p.w.BlockAt(x-d[0], y-d[1], z-d[2])
		connects := registry.ConnectsToCross(block, neighbour, side)
		prop := facePropIDs[toward]
		if registry.StateBool(state, prop) != connects {
			next, _ := registry.WithBool(state, prop, connects)
			p.setClientShaped(x, y, z, next, changes)
		}
	}
}

func (p *Physics) speleothemShapeUpdate(x, y, z int32, d [3]int32, state uint16, changes *[]BlockChange) {
	tip := dirIndex(registry.StateValue(state, registry.PropVerticalDirection))
	toward := blocklogic.Opposite(directionOf(d))
	if toward != dirUp && toward != dirDown {
		return
	}
	if tip == dirDown && p.fallBooked[blockKey{x, y, z}] {
		return
	}
	if next := speleothemShapeState(p.w, state, toward, x, y, z); next != state {
		p.setClientShaped(x, y, z, next, changes)
	}
}

func directionOf(d [3]int32) int {
	switch {
	case d[1] == -1:
		return dirDown
	case d[1] == 1:
		return dirUp
	case d[2] == -1:
		return dirNorth
	case d[2] == 1:
		return dirSouth
	case d[0] == -1:
		return dirWest
	default:
		return dirEast
	}
}

func (p *Physics) redstoneTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	block := registry.BlockOf(state)
	switch {
	case block == registry.BlockComposter:
		p.composterTick(x, y, z, state, changes)
	case isTorch[block]:
		p.torchTick(x, y, z, block, state, changes, &p.effects)
	case block == registry.BlockRepeater:
		p.repeaterTick(x, y, z, state, changes)
	case block == registry.BlockComparator:
		p.comparatorTick(x, y, z, state, facingOfState(state), changes)
	case isObserver[block]:
		p.observerTick(x, y, z, state, changes)
	case isLamp[block]:
		p.lampTick(x, y, z, state, changes)
	case isPressurePlate[block]:
		p.plateTick(x, y, z, block, state, changes, &p.effects)
	case isButton[block]:
		p.buttonTick(x, y, z, block, state, changes, &p.effects)
	case isTripHook[block]:
		p.tripHookTick(x, y, z, state, changes, &p.effects)
	case isTripwire[block]:
		p.tripwireTick(x, y, z, state, changes, &p.effects)
	case block == registry.BlockDetectorRail:
		p.detectorRailTick(x, y, z, changes)
	case block == registry.BlockTarget:
		p.targetTick(x, y, z, state, changes)
	case block == registry.BlockBigDripleaf:
		p.dripleafTick(x, y, z, state, changes)
	case block == registry.BlockLectern:
		p.lecternSetPowered(x, y, z, state, false, changes)
	case isDispenser[block], isDropper[block]:
		p.dispenses = append(p.dispenses, Dispense{
			X: x, Y: y, Z: z, Dir: facingOfState(state),
		})
	case block == registry.BlockCrafter:
		p.dispenses = append(p.dispenses, Dispense{
			X: x, Y: y, Z: z, Dir: crafterFront(state),
		})
	case isCommandBlock[block]:
		p.commandBlockTick(x, y, z, state)
	case block == registry.BlockMovingPiston:
		p.eventDelay = 1
		p.handlingTick = false
		p.movingPistonFinalize(x, y, z, changes)
		p.handlingTick = true
		p.eventDelay = 0
	}
}

func (p *Physics) primeTNT(x, y, z int32) {
	p.wakePrimes = append(p.wakePrimes, TNTPrime{X: x, Y: y, Z: z, Asked: p.listens(HookTNTPrime)})
}

func (p *Physics) tntPrimeVetoed(x, y, z int32) bool {
	if !p.listens(HookTNTPrime) {
		return false
	}
	d := HookDecision{Kind: HookTNTPrime, X: x, Y: y, Z: z, Old: p.w.BlockAt(x, y, z)}
	return p.ask(&d)
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func (p *Physics) breakWithDrop(x, y, z int32, changes *[]BlockChange) {
	state := p.w.BlockAt(x, y, z)
	if state == airState {
		return
	}
	column := [2]uint16{p.w.BlockAt(x, y-1, z), p.w.BlockAt(x, y+1, z)}
	before := len(*changes)
	p.setBeforeShapes(x, y, z, RemovalLeaves(state), changes)
	if len(*changes) == before {
		return
	}
	p.shapeUpdateNeighbors(x, y, z, changes)
	e := destroyBlockEffect(state, nil, x, y, z)
	e.BreakColumn = &column
	p.effects = append(p.effects, e)
}
