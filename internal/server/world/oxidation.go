package world

import (
	"github.com/golem-mc/golem/registry"
)

const (
	copperChangeChance = 0.05688889

	copperUnaffectedChance = 0.75

	copperScanDistance = 4
)

var copperNext = func() *[registry.BlockCount]registry.Block {
	next := new([registry.BlockCount]registry.Block)
	for more := range registry.Block(registry.BlockCount) {
		if less, ok := more.Scraped(); ok {
			next[less] = more
		}
	}
	return next
}()

const copperNoStage = -1

var copperStages = func() *[registry.BlockCount]int8 {
	stages := new([registry.BlockCount]int8)
	for b := range stages {
		stages[b] = copperNoStage
	}
	for more := range registry.Block(registry.BlockCount) {
		less, ok := more.Scraped()
		if !ok {
			continue
		}
		stage := int8(1)
		for previous, ok := less.Scraped(); ok; previous, ok = previous.Scraped() {
			stage++
		}
		stages[more], stages[less] = stage, stage-1
	}
	return stages
}()

func copperStageOf(state uint16) int8 {
	if int(state) >= registry.StateCount {
		return copperNoStage
	}
	return copperStages[registry.BlockOf(state)]
}

func copperRolls(state uint16) bool {
	if registry.StateValue(state, registry.PropHalf) == "upper" {
		return false
	}
	if registry.BlockOf(state).InTag(registry.TagIDCopperChests) && registry.StateValue(state, registry.PropType) == "right" {
		return false
	}
	return true
}

type CopperChestViewers interface {
	ChestViewed(x, y, z int32) bool
}

func (p *Physics) SetCopperChestViewers(v CopperChestViewers) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.copperChestViewers = v
}

func (p *Physics) copperChestViewed(x, y, z int32) bool {
	if p.copperChestViewers == nil {
		return false
	}
	return p.copperChestViewers.ChestViewed(x, y, z)
}

func (p *Physics) copperOxidationTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if !copperRolls(state) {
		return
	}
	b := registry.BlockOf(state)
	if b.InTag(registry.TagIDCopperChests) && p.copperChestViewed(x, y, z) {
		return
	}
	if p.rng.Float32() >= copperChangeChance {
		return
	}
	stage := copperStages[b]
	more, same := 0, 0
	for dx := int32(-copperScanDistance); dx <= copperScanDistance; dx++ {
		for dy := -copperScanDistance + absI32(dx); dy <= copperScanDistance-absI32(dx); dy++ {
			for dz := -copperScanDistance + absI32(dx) + absI32(dy); dz <= copperScanDistance-absI32(dx)-absI32(dy); dz++ {
				if dx == 0 && dy == 0 && dz == 0 {
					continue
				}
				other := copperStageOf(p.w.BlockAt(x+dx, y+dy, z+dz))
				if other == copperNoStage {
					continue
				}
				switch {
				case other < stage:
					return
				case other > stage:
					more++
				default:
					same++
				}
			}
		}
	}
	chance := float32(more+1) / float32(more+same+1)
	chance *= chance
	if stage == 0 {
		chance *= copperUnaffectedChance
	}
	if p.rng.Float32() >= chance {
		return
	}
	next, ok := registry.WithPropertiesOf(copperNext[b], state)
	if !ok {
		return
	}
	p.setBeforeShapes(x, y, z, next, changes)
	p.shapeUpdateNeighbors(x, y, z, changes)
}

func absI32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}
