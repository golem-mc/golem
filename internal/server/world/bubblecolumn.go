package world

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

const (
	bubbleWaterDelay  = 20
	bubbleColumnDelay = 5

	bubbleColumnName = "minecraft:bubble_column"
)

var (
	bubbleUpState   = bubbleState("false")
	bubbleDownState = bubbleState("true")
)

func bubbleState(drag string) uint16 {
	id, _ := registry.FindState(bubbleColumnName, map[string]string{"drag": drag})
	return id
}

func bubbleEnabler(state uint16) bool {
	return stateInTag(state, registry.TagIDEnablesBubbleColumnPushUp) ||
		stateInTag(state, registry.TagIDEnablesBubbleColumnDragDown)
}

func bubbleWaterSource(state uint16) bool {
	f := blocklogic.FluidOf(state)
	return f.Pure && f.Kind == fluidWater && f.IsSource()
}

func bubbleCanOccupy(state uint16) bool {
	return state == bubbleUpState || state == bubbleDownState || bubbleWaterSource(state)
}

func bubbleColumnStateFor(below, occupy uint16) uint16 {
	switch {
	case below == bubbleUpState || below == bubbleDownState:
		return below
	case stateInTag(below, registry.TagIDEnablesBubbleColumnPushUp):
		return bubbleUpState
	case stateInTag(below, registry.TagIDEnablesBubbleColumnDragDown):
		return bubbleDownState
	case occupy == bubbleUpState || occupy == bubbleDownState:
		return waterByLevel[0]
	}
	return occupy
}

func (p *Physics) bookBubble(x, y, z int32, block registry.Block, delay int64) {
	p.bookTick(scheduledTick{
		pos: blockKey{x, y, z}, block: block, due: p.now + delay,
	})
}

func (p *Physics) bubbleWaterChanged(x, y, z int32, state uint16) {
	if bubbleWaterSource(state) && bubbleEnabler(p.w.BlockAt(x, y-1, z)) {
		p.bookBubble(x, y, z, registry.BlockWater, bubbleWaterDelay)
	}
}

func (p *Physics) bubbleShapeUpdate(x, y, z int32, state uint16, toward int) {
	switch {
	case bubbleWaterSource(state):
		if toward == dirDown && bubbleEnabler(p.w.BlockAt(x, y-1, z)) {
			p.bookBubble(x, y, z, registry.BlockWater, bubbleWaterDelay)
		}
	case state == bubbleUpState || state == bubbleDownState:
		p.scheduleFluid(x, y, z)
		d := dirDelta[toward]
		neighbour := p.w.BlockAt(x+d[0], y+d[1], z+d[2])
		below := p.w.BlockAt(x, y-1, z)
		survives := below == bubbleUpState || below == bubbleDownState || bubbleEnabler(below)
		neighbourIsColumn := neighbour == bubbleUpState || neighbour == bubbleDownState
		if !survives || toward == dirDown || toward == dirUp && !neighbourIsColumn && bubbleCanOccupy(neighbour) {
			p.bookBubble(x, y, z, registry.BlockBubbleColumn, bubbleColumnDelay)
		}
	}
}

func (p *Physics) updateBubbleColumn(x, y, z int32, occupy uint16, changes *[]BlockChange) {
	if !bubbleCanOccupy(occupy) {
		return
	}
	column := bubbleColumnStateFor(p.w.BlockAt(x, y-1, z), occupy)
	p.setClientShaped(x, y, z, column, changes)
	for yy := y + 1; bubbleCanOccupy(p.w.BlockAt(x, yy, z)); yy++ {
		if !p.setClientShaped(x, yy, z, column, changes) {
			return
		}
	}
}
