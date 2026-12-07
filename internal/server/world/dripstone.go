package world

import (
	"math/rand"

	"github.com/golem-mc/golem/registry"
)

const (
	dripstoneWaterChance float32 = 0.17578125
	dripstoneLavaChance  float32 = 0.05859375

	dripstoneSearch = 11

	dripstoneGrowthChance float32 = 0.011377778

	cauldronDripDelay = 50

	levelEventDripstoneDrip = 1504
	levelEventCauldronWater = 1047
	levelEventCauldronLava  = 1046
	gameEventBlockChange    = registry.GameEventBlockChange
	gameEventBlockDestroy   = registry.GameEventBlockDestroy

	cauldronDripEvent = 1<<5 | 1<<6 | 1<<7
)

var (
	clayState        = registry.MustState("minecraft:clay", nil)
	dripLavaCauldron = registry.MustState("minecraft:lava_cauldron", nil)
)

var speleothemGrowth = [registry.BlockCount]struct {
	growOn    registry.Block
	maxLength int32
}{
	registry.BlockPointedDripstone: {registry.BlockDripstoneBlock, 7},
	registry.BlockSulfurSpike:      {registry.BlockSulfur, 2},
}

type dripstoneSource struct {
	x, y, z int32
	kind    fluidKind
	mud     bool
}

func (p *Physics) pointedDripstoneRandomTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	p.dripstoneTransfer(x, y, z, state, p.rng.Float32(), changes)
	p.speleothemRandomTick(x, y, z, state, changes)
}

func (p *Physics) speleothemRandomTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if p.rng.Float32() >= dripstoneGrowthChance || !p.stalactiteStart(x, y, z, state) {
		return
	}
	p.growStalactiteOrStalagmite(x, y, z, registry.BlockOf(state), changes)
}

func (p *Physics) RandomTickDripstone(gameTime, seed int64, x, y, z int32) []BlockChange {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now = gameTime
	p.rng = rand.New(rand.NewSource(seed))
	var changes []BlockChange
	p.pointedDripstoneRandomTick(x, y, z, p.w.BlockAt(x, y, z), &changes)
	return changes
}

func (p *Physics) growStalactiteOrStalagmite(x, y, z int32, b registry.Block, changes *[]BlockChange) {
	growth := speleothemGrowth[b]
	if !p.blockIs(x, y+1, z, growth.growOn) {
		return
	}
	if b == registry.BlockPointedDripstone {
		if fs := fluidHolding(p.w.BlockAt(x, y+2, z)); fs.kind != fluidWater || !fs.isSource() {
			return
		}
	}
	start := p.w.BlockAt(x, y, z)
	tx, ty, tz, ok := p.findTip(x, y, z, start, growth.maxLength)
	if !ok {
		return
	}
	tip := p.w.BlockAt(tx, ty, tz)
	if !isSpeleothemState(tip) || registry.StateValue(tip, registry.PropVerticalDirection) != "down" ||
		registry.StateValue(tip, registry.PropThickness) != "tip" || registry.StateBool(tip, registry.PropWaterlogged) ||
		!p.canTipGrow(tx, ty, tz, tip) {
		return
	}
	if p.rng.Intn(2) == 0 {
		p.growSpeleothem(tx, ty, tz, -1, b, changes)
	} else {
		p.growStalagmiteBelow(tx, ty, tz, b, changes)
	}
}

func (p *Physics) blockIs(x, y, z int32, b registry.Block) bool {
	return registry.BlockOf(p.w.BlockAt(x, y, z)) == b
}

func (p *Physics) findTip(x, y, z int32, state uint16, maxSteps int32) (int32, int32, int32, bool) {
	if isSpeleothemState(state) && registry.StateValue(state, registry.PropThickness) == "tip" {
		return x, y, z, true
	}
	return p.stalactiteTipWithin(x, y, z, state, maxSteps)
}

func (p *Physics) canTipGrow(x, y, z int32, tip uint16) bool {
	dy := int32(-1)
	if isSpeleothemState(tip) && registry.StateValue(tip, registry.PropVerticalDirection) == "up" {
		dy = 1
	}
	target := p.w.BlockAt(x, y+dy, z)
	if fluidHolding(target).kind != fluidNone {
		return false
	}
	return airBlocks[registry.BlockOf(target)] || p.unmergedTipFacing(target, registry.BlockOf(tip), -dy)
}

func (p *Physics) unmergedTipFacing(state uint16, b registry.Block, dy int32) bool {
	return isSpeleothemState(state) && registry.BlockOf(state) == b && registry.StateValue(state, registry.PropThickness) == "tip" &&
		(registry.StateValue(state, registry.PropVerticalDirection) == "down") == (dy < 0)
}

func (p *Physics) growSpeleothem(x, y, z, dy int32, b registry.Block, changes *[]BlockChange) {
	ty := y + dy
	target := p.w.BlockAt(x, ty, z)
	switch {
	case p.unmergedTipFacing(target, b, -dy):
		stalactite, stalagmite := ty, ty-1
		if dy < 0 {
			stalactite, stalagmite = ty+1, ty
		}
		p.createSpeleothem(x, stalactite, z, false, "tip_merge", b, changes)
		p.createSpeleothem(x, stalagmite, z, true, "tip_merge", b, changes)
	case airBlocks[registry.BlockOf(target)] || registry.BlockOf(target) == registry.BlockWater:
		p.createSpeleothem(x, ty, z, dy > 0, "tip", b, changes)
	}
}

func (p *Physics) createSpeleothem(x, y, z int32, up bool, thickness string, b registry.Block, changes *[]BlockChange) {
	dir := "down"
	if up {
		dir = "up"
	}
	state, ok := registry.WithProps(b.DefaultState(),
		registry.PropValue{P: registry.PropVerticalDirection, V: dir},
		registry.PropValue{P: registry.PropThickness, V: thickness},
		registry.PropValue{P: registry.PropWaterlogged, V: boolStr(fluidHolding(p.w.BlockAt(x, y, z)).kind == fluidWater)})
	if ok {
		p.setShaped(x, y, z, state, changes)
	}
}

func (p *Physics) growStalagmiteBelow(x, y, z int32, b registry.Block, changes *[]BlockChange) {
	probe, _ := registry.WithProp(b.DefaultState(), registry.PropVerticalDirection, "up")
	for range int32(10) {
		y--
		state := p.w.BlockAt(x, y, z)
		if fluidHolding(state).kind != fluidNone {
			return
		}
		if p.unmergedTipFacing(state, b, 1) && p.canTipGrow(x, y, z, state) {
			p.growSpeleothem(x, y, z, 1, b, changes)
			return
		}
		if p.w.Survives(x, y, z, probe) && fluidHolding(p.w.BlockAt(x, y-1, z)).kind != fluidWater {
			p.growSpeleothem(x, y-1, z, 1, b, changes)
			return
		}
		if b == registry.BlockPointedDripstone && !canDripThrough(state, x, y, z) {
			return
		}
	}
}

func (p *Physics) TransferDripstoneFluid(gameTime int64, x, y, z int32, roll float32) []BlockChange {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now = gameTime
	var changes []BlockChange
	p.dripstoneTransfer(x, y, z, p.w.BlockAt(x, y, z), roll, &changes)
	return changes
}

func (p *Physics) dripstoneTransfer(x, y, z int32, state uint16, roll float32, changes *[]BlockChange) {
	if roll > dripstoneWaterChance || registry.BlockOf(state) != registry.BlockPointedDripstone {
		return
	}
	if !p.stalactiteStart(x, y, z, state) {
		return
	}
	src, ok := p.fluidAboveStalactite(x, y, z, state)
	if !ok {
		return
	}
	chance := dripstoneWaterChance
	if src.kind == fluidLava {
		chance = dripstoneLavaChance
	}
	if roll >= chance {
		return
	}
	tx, ty, tz, ok := p.stalactiteTip(x, y, z, state)
	if !ok {
		return
	}
	if src.mud && src.kind == fluidWater {
		old := p.w.BlockAt(src.x, src.y, src.z)
		n := len(*changes)
		p.setShaped(src.x, src.y, src.z, clayState, changes)
		if len(*changes) > n {
			(*changes)[n].PushUp = CollisionTop(clayState) - CollisionTop(old)
		}
		p.randomEffects = append(p.randomEffects,
			Effect{GameEvent: gameEventBlockChange, X: src.x, Y: src.y, Z: src.z},
			Effect{LevelEvent: levelEventDripstoneDrip, X: tx, Y: ty, Z: tz})
		return
	}
	cx, cy, cz, ok := p.fillableCauldronBelow(tx, ty, tz, src.kind)
	if !ok {
		return
	}
	p.randomEffects = append(p.randomEffects, Effect{LevelEvent: levelEventDripstoneDrip, X: tx, Y: ty, Z: tz})
	p.scheduleBooked(p.cauldronBooked, cx, cy, cz, p.now+int64(cauldronDripDelay+ty-cy), cauldronDripEvent)
}

func (p *Physics) stalactiteStart(x, y, z int32, state uint16) bool {
	return isStalactiteState(state) && registry.BlockOf(p.w.BlockAt(x, y+1, z)) != registry.BlockOf(state)
}

func isStalactiteState(state uint16) bool {
	return isSpeleothemState(state) && registry.StateValue(state, registry.PropVerticalDirection) == "down"
}

func isSpeleothemState(state uint16) bool {
	return stateInTag(state, registry.TagIDSpeleothems)
}

func (p *Physics) fluidAboveStalactite(x, y, z int32, state uint16) (dripstoneSource, bool) {
	if !isStalactiteState(state) {
		return dripstoneSource{}, false
	}
	block := registry.BlockOf(state)
	for i := int32(1); i < dripstoneSearch; i++ {
		ry := y + i
		if p.outsideBuildHeight(ry) {
			return dripstoneSource{}, false
		}
		s := p.w.BlockAt(x, ry, z)
		if registry.BlockOf(s) != block {
			ay := ry + 1
			above := p.w.BlockAt(x, ay, z)
			src := dripstoneSource{x: x, y: ay, z: z}
			if registry.BlockOf(above) == registry.BlockMud && !p.w.WaterEvaporates(x, ay, z) {
				src.kind, src.mud = fluidWater, true
				return src, true
			}
			fs := fluidHolding(above)
			if !fs.isSource() {
				return dripstoneSource{}, false
			}
			src.kind = fs.kind
			return src, true
		}
		if !isSpeleothemState(s) || registry.StateValue(s, registry.PropVerticalDirection) != "down" {
			return dripstoneSource{}, false
		}
	}
	return dripstoneSource{}, false
}

func (p *Physics) stalactiteTip(x, y, z int32, state uint16) (int32, int32, int32, bool) {
	return p.findTip(x, y, z, state, dripstoneSearch)
}

func (p *Physics) stalactiteTipWithin(x, y, z int32, state uint16, maxSteps int32) (int32, int32, int32, bool) {
	block := registry.BlockOf(state)
	for i := int32(1); i < maxSteps; i++ {
		ty := y - i
		if p.outsideBuildHeight(ty) {
			return 0, 0, 0, false
		}
		s := p.w.BlockAt(x, ty, z)
		ok := isSpeleothemState(s)
		if ok && registry.StateValue(s, registry.PropThickness) == "tip" {
			return x, ty, z, true
		}
		if registry.BlockOf(s) != block || !ok || registry.StateValue(s, registry.PropVerticalDirection) != "down" {
			return 0, 0, 0, false
		}
	}
	return 0, 0, 0, false
}

func (p *Physics) outsideBuildHeight(y int32) bool {
	return y < p.w.MinY() || y >= p.w.MaxY()
}

func canDripThrough(state uint16, x, y, z int32) bool {
	if airBlocks[registry.BlockOf(state)] {
		return true
	}
	if registry.IsSolidRender(state) || fluidHolding(state).kind != fluidNone {
		return false
	}
	return !StateCollides(state, x, y, z,
		float64(x)+0.375, float64(y), float64(z)+0.375,
		float64(x)+0.625, float64(y)+1, float64(z)+0.625)
}

func cauldronTakesDrip(block registry.Block, kind fluidKind) bool {
	switch block {
	case registry.BlockCauldron:
		return kind == fluidWater || kind == fluidLava
	case registry.BlockWaterCauldron:
		return kind == fluidWater
	}
	return false
}

func (p *Physics) fillableCauldronBelow(x, y, z int32, kind fluidKind) (int32, int32, int32, bool) {
	for i := int32(1); i < dripstoneSearch; i++ {
		cy := y - i
		if p.outsideBuildHeight(cy) {
			return 0, 0, 0, false
		}
		s := p.w.BlockAt(x, cy, z)
		if cauldronTakesDrip(registry.BlockOf(s), kind) {
			return x, cy, z, true
		}
		if !canDripThrough(s, x, cy, z) {
			return 0, 0, 0, false
		}
	}
	return 0, 0, 0, false
}

func (p *Physics) tipAboveCauldron(x, y, z int32) (int32, int32, int32, uint16, bool) {
	for i := int32(1); i < dripstoneSearch; i++ {
		ty := y + i
		if p.outsideBuildHeight(ty) {
			return 0, 0, 0, 0, false
		}
		s := p.w.BlockAt(x, ty, z)
		if isSpeleothemState(s) && registry.StateValue(s, registry.PropVerticalDirection) == "down" &&
			registry.StateValue(s, registry.PropThickness) == "tip" && !registry.StateBool(s, registry.PropWaterlogged) {
			return x, ty, z, s, true
		}
		if !canDripThrough(s, x, ty, z) {
			return 0, 0, 0, 0, false
		}
	}
	return 0, 0, 0, 0, false
}

func (p *Physics) cauldronDripTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	block := registry.BlockOf(state)
	if block != registry.BlockCauldron && block != registry.BlockWaterCauldron {
		return
	}
	tx, ty, tz, tip, ok := p.tipAboveCauldron(x, y, z)
	if !ok {
		return
	}
	src, ok := p.fluidAboveStalactite(tx, ty, tz, tip)
	if !ok || !cauldronTakesDrip(block, src.kind) {
		return
	}
	var next uint16
	event := levelEventCauldronWater
	switch {
	case block == registry.BlockCauldron && src.kind == fluidLava:
		next, event = dripLavaCauldron, levelEventCauldronLava
	case block == registry.BlockCauldron:
		next = waterCauldronByLevel[1]
	default:
		level, _ := registry.StateInt(state, registry.PropLevel)
		if level >= cauldronFullLevel {
			return
		}
		next = waterCauldronByLevel[level+1]
	}
	if !p.setCauldron(x, y, z, next, changes) {
		return
	}
	p.effects = append(p.effects, Effect{LevelEvent: event, GameEvent: gameEventBlockChange, X: x, Y: y, Z: z})
}
