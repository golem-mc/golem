package world

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const KindTestBlock = "minecraft:test_block"

func TestBlockMode(state uint16) string {
	return registry.StateValue(state, registry.PropMode)
}

func (w *World) TestBlockAt(x, y, z int32) nbt.Compound {
	tag, ok := w.BlockEntityTag(x, y, z)
	if !ok {
		return nil
	}
	if id, _ := nbt.Get[nbt.String](tag, "id"); id != KindTestBlock {
		return nil
	}
	return tag
}

func (w *World) SetTestBlockPowered(x, y, z int32, powered bool) {
	v := nbt.Byte(0)
	if powered {
		v = 1
	}
	if w.TestBlockAt(x, y, z) != nil && w.SetCarriedField(x, y, z, "powered", v) {
		return
	}
	mode := TestBlockMode(w.BlockAt(x, y, z))
	w.SetBlockEntityTag(x, y, z, KindTestBlock, nbt.Compound{"mode": nbt.String(mode), "message": nbt.String(""), "powered": v})
}

func LogTestBlock(mode string, x, y, z int32, message string) {
	if strings.TrimSpace(message) != "" {
		slog.Info(fmt.Sprintf("Test %s (at BlockPos{x=%d, y=%d, z=%d}): %s", mode, x, y, z, message))
	}
}

func (p *Physics) testBlockSignal(x, y, z int32, state uint16) int {
	if TestBlockMode(state) != "start" || !nbt.BoolField(p.w.TestBlockAt(x, y, z), "powered") {
		return 0
	}
	return 15
}

func (p *Physics) testBlockNeighborChanged(x, y, z int32, state uint16) {
	mode := TestBlockMode(state)
	if mode == "start" {
		return
	}
	tag := p.w.TestBlockAt(x, y, z)
	should, is := p.hasNeighborSignal(x, y, z), nbt.BoolField(tag, "powered")
	if should == is {
		return
	}
	p.w.SetTestBlockPowered(x, y, z, should)
	if !should {
		return
	}
	if mode == "log" {
		message, _ := nbt.Get[nbt.String](tag, "message")
		LogTestBlock(mode, x, y, z, string(message))
	}
	p.testBlocksTriggered[blockKey{x, y, z}] = true
}

func (p *Physics) TestBlockTriggered(x, y, z int32) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.testBlocksTriggered[blockKey{x, y, z}]
}

func (p *Physics) resetTestBlock(x, y, z int32, state uint16, changes *[]BlockChange) {
	if p.w.TestBlockAt(x, y, z) == nil {
		return
	}
	delete(p.testBlocksTriggered, blockKey{x, y, z})
	if TestBlockMode(state) == "start" {
		p.w.SetTestBlockPowered(x, y, z, false)
		for _, d := range updateNeighborOrder {
			nx, ny, nz := x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2]
			p.redstoneNeighborChanged(nx, ny, nz, p.w.BlockAt(nx, ny, nz), changes, false, false)
		}
	}
}

func (p *Physics) ResetTestBlocks(lo, hi [3]int32) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k := range p.testBlocksTriggered {
		if k.x >= lo[0] && k.x <= hi[0] && k.y >= lo[1] && k.y <= hi[1] && k.z >= lo[2] && k.z <= hi[2] {
			delete(p.testBlocksTriggered, k)
		}
	}
	var changes []BlockChange
	p.effects, p.wakePrimes = nil, nil
	for _, c := range p.w.CarriedOfKind(KindTestBlock, lo, hi) {
		x, y, z := c.Pos[0], c.Pos[1], c.Pos[2]
		state := p.w.BlockAt(x, y, z)
		if registry.BlockOf(state) == registry.BlockTestBlock && TestBlockMode(state) == "start" {
			p.resetTestBlock(x, y, z, state, &changes)
		}
	}
	effects, primes := p.effects, p.wakePrimes
	p.effects, p.wakePrimes = nil, nil
	return changes, effects, primes
}
