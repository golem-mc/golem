package world

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

const comparatorDelay = 2

func (p *Physics) comparatorSignal(x, y, z int32, state uint16, d int) int {
	if d != blocklogic.Opposite(facingOfState(state)) {
		return 0
	}
	if !registry.StatePowered(state) {
		return 0
	}
	return p.comparatorOutput(x, y, z)
}

func (p *Physics) comparatorOutput(x, y, z int32) int {
	be := p.w.BlockEntity(x, y, z)
	if be == nil || be.Kind != KindComparator {
		return 0
	}
	out := 0
	be.Use(func(b *BlockEntity) { out = b.Output })
	return out
}

// Call after releasing the block entity lock, since a comparator reads its input.
func (p *Physics) NotifyBlockEntityChanged(x, y, z int32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.w.comparatorBlocks.Load() != 0 && !IsKnownAirState(p.w.BlockAt(x, y, z)) {
		p.analogOutputChanged(x, y, z, p.w.timeWorld().worldAge.Load())
	}
}

func (p *Physics) analogOutputChanged(x, y, z int32, tick int64) {
	for _, d := range []int{dirNorth, dirSouth, dirEast, dirWest} {
		nx, nz := x+dirDelta[d][0], z+dirDelta[d][2]
		state := p.w.BlockAt(nx, y, nz)
		if p.wakeReadingComparator(nx, y, nz, state, tick) {
			continue
		}
		if p.w.conductorState(nx, y, nz, state) {
			nx, nz = nx+dirDelta[d][0], nz+dirDelta[d][2]
			p.wakeReadingComparator(nx, y, nz, p.w.BlockAt(nx, y, nz), tick)
		}
	}
}

var shulkerBoxBlocks = registry.BlocksOf(func(b registry.Block) bool { return b.Type() == registry.BlockTypeShulkerBox })

func isFullnessContainer(block registry.Block) bool {
	switch block {
	case registry.BlockDecoratedPot, registry.BlockFurnace, registry.BlockBlastFurnace,
		registry.BlockSmoker, registry.BlockBrewingStand, registry.BlockBarrel,
		registry.BlockDispenser, registry.BlockDropper, registry.BlockHopper,
		registry.BlockShulkerBox:
		return true
	}
	return IsChestBlock(block) || shulkerBoxBlocks[block]
}

func readsOwnContainer(block registry.Block) bool {
	switch block {
	case registry.BlockJukebox, registry.BlockChiseledBookshelf, registry.BlockCrafter,
		registry.BlockCreakingHeart, registry.BlockCopperGolemStatue:
		return true
	}
	return block.InGroup(registry.GroupShelf | registry.GroupCopperGolemStatue)
}

func (p *Physics) containerRemoved(x, y, z int32, oldState, newState uint16) {
	block := registry.BlockOf(oldState)
	if registry.BlockOf(newState) == block {
		return
	}
	if isFullnessContainer(block) || readsOwnContainer(block) {
		p.analogOutputChanged(x, y, z, p.now)
	}
}

func (p *Physics) wakeReadingComparator(x, y, z int32, state uint16, tick int64) bool {
	if registry.BlockOf(state) != registry.BlockComparator {
		return false
	}
	p.comparatorCheckTickOnNeighbor(x, y, z, state, tick)
	return true
}

func (p *Physics) comparatorInput(x, y, z int32, f int) int {
	ix, iy, iz := x+dirDelta[f][0], y+dirDelta[f][1], z+dirDelta[f][2]
	istate := p.w.BlockAt(ix, iy, iz)
	if out, ok := p.analogOutputOf(istate, ix, iy, iz, blocklogic.Opposite(f)); ok {
		return out
	}
	in := p.diodeInput(ix, iy, iz, istate, blocklogic.Opposite(f))
	if in < 15 && p.w.conductorState(ix, iy, iz, istate) {
		jx, jy, jz := ix+dirDelta[f][0], iy+dirDelta[f][1], iz+dirDelta[f][2]
		jstate := p.w.BlockAt(jx, jy, jz)
		out, ok := p.analogOutputOf(jstate, jx, jy, jz, blocklogic.Opposite(f))
		if frame, found := p.entityOutputAt(int32(f), jx, jy, jz); found || ok {
			return max(frame, out)
		}
	}
	return in
}

var copperGolemPoseSignal = map[string]int{"standing": 1, "sitting": 2, "running": 3, "star": 4}

func (p *Physics) analogOutputOf(state uint16, x, y, z int32, d int) (int, bool) {
	block := registry.BlockOf(state)
	switch {
	case block == registry.BlockComposter:
		return stateIntOr(state, registry.PropLevel, 0), true
	case block == registry.BlockCake:
		return (7 - stateIntOr(state, registry.PropBites, 0)) * 2, true
	case block.InTag(registry.TagIDCandleCakes):
		return 14, true
	case block == registry.BlockWaterCauldron, block == registry.BlockPowderSnowCauldron:
		return stateIntOr(state, registry.PropLevel, 0), true
	case block == registry.BlockCauldron:
		return 0, true
	case block == registry.BlockLavaCauldron:
		return 3, true
	case block == registry.BlockBeehive, block == registry.BlockBeeNest:
		return stateIntOr(state, registry.PropHoneyLevel, 0), true
	case block == registry.BlockRespawnAnchor:
		return stateIntOr(state, registry.PropCharges, 0) * 15 / 4, true
	case isSculkSensor(block):
		if be := p.w.BlockEntity(x, y, z); be != nil && registry.StateValue(state, registry.PropSculkSensorPhase) == "active" {
			n := 0
			be.Use(func(b *BlockEntity) { n = b.SculkFrequency })
			return n, true
		}
		return 0, true
	case block == registry.BlockCreakingHeart:
		if be := p.w.BlockEntity(x, y, z); be != nil && be.Kind == KindCreakingHeart &&
			registry.StateValue(state, registry.PropCreakingHeartState) != "uprooted" {
			n := 0
			be.Use(func(b *BlockEntity) { n = b.CreakingOutput })
			return n, true
		}
		return 0, true
	case block.InGroup(registry.GroupCopperGolemStatue):
		return copperGolemPoseSignal[registry.StateValue(state, registry.PropCopperGolemPose)], true
	case isCopperBulb(block):
		if registry.StateLit(state) {
			return 15, true
		}
		return 0, true
	case block == registry.BlockEndPortalFrame:
		if registry.StateBool(state, registry.PropEye) {
			return 15, true
		}
		return 0, true
	case block == registry.BlockDetectorRail:
		if registry.StatePowered(state) && p.railCarts != nil {
			if sig, ok := p.railCarts.CartContainerSignal(detectorRailSearchBox(x, y, z)); ok {
				return sig, true
			}
		}
		return 0, true
	case block == registry.BlockLectern:
		if !registry.StateBool(state, registry.PropHasBook) {
			return 0, true
		}
		be := p.w.BlockEntity(x, y, z)
		if be == nil || be.Kind != KindLectern {
			return 14, true
		}
		out := 0
		be.Use(func(b *BlockEntity) { out = b.LecternSignal() })
		return out, true
	case block == registry.BlockCrafter:
		be := p.w.BlockEntity(x, y, z)
		if be == nil || be.Kind != KindCrafter {
			return 0, true
		}
		out := 0
		be.Use(func(b *BlockEntity) {
			for i := range b.Slots {
				if b.SlotDisabled(i) || !b.Slots[i].Empty() {
					out++
				}
			}
		})
		return out, true
	case block == registry.BlockJukebox:
		be := p.w.BlockEntity(x, y, z)
		if be == nil || be.Kind != KindJukebox {
			return 0, true
		}
		out := 0
		be.Use(func(b *BlockEntity) { out = b.JukeboxComparatorOutput() })
		return out, true
	case shelfBlocks[block]:
		if d != blocklogic.Opposite(facingOfState(state)) {
			return 0, true
		}
		be := p.w.BlockEntity(x, y, z)
		if be == nil || be.Kind != KindShelf {
			return 0, true
		}
		out := 0
		be.Use(func(b *BlockEntity) {
			for i := range b.Slots {
				if !b.Slots[i].Empty() {
					out |= 1 << i
				}
			}
		})
		return out, true
	case block == registry.BlockChiseledBookshelf:
		be := p.w.BlockEntity(x, y, z)
		if be == nil || be.Kind != KindChiseledBookshelf {
			return 0, true
		}
		out := 0
		be.Use(func(b *BlockEntity) { out = b.LastInteractedSlot + 1 })
		return out, true
	case isCommandBlock[block]:
		be := p.w.BlockEntity(x, y, z)
		if be == nil || be.Kind != KindCommandBlock {
			return 0, true
		}
		out := 0
		be.Use(func(b *BlockEntity) { out = b.SuccessCount })
		return out, true
	case isFullnessContainer(block):
	default:
		return 0, false
	}
	halves := [][3]int32{{x, y, z}}
	if IsChestBlock(block) {
		if p.w.ChestBlockedAt(x, y, z) {
			return 0, true
		}
		if first, second, ok := p.w.ChestPair(x, y, z); ok {
			halves = [][3]int32{first, second}
		}
	}
	var total float32
	slots := 0
	for _, h := range halves {
		be := p.w.BlockEntity(h[0], h[1], h[2])
		if be == nil {
			continue
		}
		be.Use(func(b *BlockEntity) {
			p.w.UnpackLoot(b)
			slots += len(b.Slots)
			for i := range b.Slots {
				stack := &b.Slots[i]
				if !stack.Empty() {
					total += float32(stack.Count) / float32(registry.StackMaxStackSizePtr(stack))
				}
			}
		})
	}
	if slots == 0 || total <= 0 {
		return 0, true
	}
	return int(total/float32(slots)*14) + 1, true
}

func (p *Physics) comparatorSide(x, y, z int32, f int) int {
	best := 0
	for _, d := range []int{blocklogic.Clockwise(f), blocklogic.CounterClockwise(f)} {
		sx, sy, sz := x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2]
		sstate := p.w.BlockAt(sx, sy, sz)
		block := registry.BlockOf(sstate)
		var s int
		switch {
		case block == registry.BlockRedstoneBlock:
			s = 15
		case isWire[block]:
			s = registry.StatePower(sstate)
		case registry.IsRedstoneSignalSourceState(sstate):
			s = p.directAt(x, y, z, d)
		}
		if s > best {
			best = s
		}
	}
	return best
}

func (p *Physics) comparatorTarget(x, y, z int32, f int, subtract bool) (int, bool) {
	in := p.comparatorInput(x, y, z, f)
	if in == 0 {
		return 0, false
	}
	side := p.comparatorSide(x, y, z, f)
	if side > in {
		return 0, false
	}
	if subtract {
		return in - side, in > side
	}
	return in, true
}

func (p *Physics) comparatorTick(x, y, z int32, state uint16, f int, changes *[]BlockChange) {
	subtract := registry.StateValue(state, registry.PropMode) == "subtract"
	calculated, on := p.comparatorTarget(x, y, z, f, subtract)
	old := 0
	if be := p.w.BlockEntity(x, y, z); be != nil && be.Kind == KindComparator {
		be.Use(func(b *BlockEntity) {
			old = b.Output
			b.Output = calculated
		})
	}
	if old == calculated && subtract {
		return
	}
	if registry.StatePowered(state) != on {
		next, _ := registry.WithBool(state, registry.PropPowered, on)
		p.writeDiode(x, y, z, next, f, changes)
	}
	p.repeaterWakeFront(x, y, z, f, changes)
}

func (p *Physics) comparatorCheckTickOnNeighbor(x, y, z int32, state uint16, tick int64) {
	if p.willBlockTick(blockKey{x, y, z}, registry.BlockComparator) {
		return
	}
	f := facingOfState(state)
	subtract := registry.StateValue(state, registry.PropMode) == "subtract"
	calculated, on := p.comparatorTarget(x, y, z, f, subtract)
	if calculated != p.comparatorOutput(x, y, z) || registry.StatePowered(state) != on {
		priority := tickPriorityNormal
		if p.comparatorShouldPrioritize(x, y, z, f) {
			priority = tickPriorityHigh
		}
		p.schedulePriority(x, y, z, tick+comparatorDelay, priority)
	}
}

func (p *Physics) comparatorShouldPrioritize(x, y, z int32, f int) bool {
	ox, oy, oz := x+dirDelta[blocklogic.Opposite(f)][0], y+dirDelta[blocklogic.Opposite(f)][1], z+dirDelta[blocklogic.Opposite(f)][2]
	sstate := p.w.BlockAt(ox, oy, oz)
	if !diodeBlocks[registry.BlockOf(sstate)] {
		return false
	}
	return facingOfState(sstate) != blocklogic.Opposite(f)
}

func (p *Physics) comparatorUsed(x, y, z int32, state uint16, changes *[]BlockChange, effects *[]Effect) {
	mode := "subtract"
	if registry.StateValue(state, registry.PropMode) == "subtract" {
		mode = "compare"
	}
	*effects = append(*effects, Effect{
		SoundID: registry.SoundBlockComparatorClick, X: x, Y: y, Z: z,
		Volume: 0.3, Pitch: 0.5, ExcludeUser: true,
	})
	if mode == "subtract" {
		(*effects)[len(*effects)-1].Pitch = 0.55
	}
	next, _ := registry.WithProp(state, registry.PropMode, mode)
	f := facingOfState(state)
	p.writeDiode(x, y, z, next, f, changes)
	p.comparatorTick(x, y, z, next, f, changes)
}

type EntityAnalogOutput interface {
	AnalogOutputAt(dir, x, y, z int32) (int, bool)
}

func (p *Physics) SetEntityAnalogOutput(o EntityAnalogOutput) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.entityOutput = o
}

func (p *Physics) EntityOutputMissing() bool { return p.entityOutput == nil }

func (p *Physics) entityOutputAt(dir, x, y, z int32) (int, bool) {
	if p.entityOutput == nil {
		return 0, false
	}
	return p.entityOutput.AnalogOutputAt(dir, x, y, z)
}

func (p *Physics) EntityOutputChanged(x, y, z int32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.analogOutputChanged(x, y, z, p.now)
}
