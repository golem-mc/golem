package world

import (
	"strings"

	"github.com/golem-mc/golem/registry"
)

const (
	coralDieDelayBase = 60
	coralDieDelayDice = 40

	coralTickEvent = 1<<5 | 1<<6
)

var coralBlocks = registry.BlockTagOf("minecraft:coral_blocks")

func isLivingCoral(b registry.Block) bool {
	return isLivingCoralIn(b, registry.CurrentBlockTags())
}

func isLivingCoralIn(b registry.Block, tags *registry.BlockTagLookup) bool {
	return tags.InTag(b, registry.TagIDCorals) || tags.InTag(b, registry.TagIDWallCorals) || tags.InTag(b, registry.TagIDCoralBlocks)
}

var deadCoralTwins = func() (twins [registry.BlockCount]registry.Block) {
	for b := range registry.Block(registry.BlockCount) {
		if dead, ok := registry.BlockByName("minecraft:dead_" + strings.TrimPrefix(b.Name(), "minecraft:")); ok {
			twins[b] = dead
		}
	}
	return twins
}()

func (p *Physics) coralHasWater(x, y, z int32, state uint16) bool {
	if !registry.BlockOf(state).InTag(coralBlocks) &&
		registry.StateBool(state, registry.PropWaterlogged) {
		return true
	}
	for _, d := range dirDelta {
		if HoldsWater(p.w.BlockAt(x+d[0], y+d[1], z+d[2])) {
			return true
		}
	}
	return false
}

func (p *Physics) scheduleCoralDie(x, y, z int32, state uint16) {
	if p.coralHasWater(x, y, z, state) {
		return
	}
	p.scheduleBooked(p.coralBooked, x, y, z, p.now+coralDieDelayBase+int64(p.rng.Intn(coralDieDelayDice)), coralTickEvent)
}

func (p *Physics) coralTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	b := registry.BlockOf(state)
	if !isLivingCoral(b) || p.coralHasWater(x, y, z, state) {
		return
	}
	dead := deadCoralTwins[b]
	if dead == registry.BlockAir {
		return
	}
	next := dead.DefaultState()
	if facing := registry.StateValue(state, registry.PropFacing); facing != "" {
		next, _ = registry.WithProp(next, registry.PropFacing, facing)
	}
	if !b.InTag(coralBlocks) {
		next, _ = registry.WithBool(next, registry.PropWaterlogged, false)
	}
	if next, ok := p.veto(HookFade, x, y, z, next, [3]int32{}); ok {
		p.setClientShaped(x, y, z, next, changes)
	}
}
