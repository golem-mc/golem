package world

import "github.com/golem-mc/golem/registry"

const shulkerLidTicks = 10

type shulkerPhase uint8

const (
	shulkerOpening shulkerPhase = iota
	shulkerOpened
	shulkerClosing
)

type ShulkerShove struct {
	X, Y, Z  int32
	Facing   string
	From, To float32
}

func (p *Physics) TakeShulkerShoves() []ShulkerShove {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.shulkerShoves
	p.shulkerShoves = nil
	return out
}

type shulkerLid struct {
	phase    shulkerPhase
	progress int
}

func (p *Physics) ShulkerViewersChanged(x, y, z int32, viewers int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pos := [3]int32{x, y, z}
	lid := p.shulkerLids[pos]
	if _, moving := p.w.shulkerLidsOpen.Load(pos); !moving {
		lid = nil
	}
	switch {
	case viewers > 0 && (lid == nil || lid.phase == shulkerClosing):
		if lid == nil {
			lid = &shulkerLid{}
			if p.shulkerLids == nil {
				p.shulkerLids = map[[3]int32]*shulkerLid{}
			}
			p.shulkerLids[pos] = lid
			p.w.shulkerLidsOpen.Store(pos, 0)
		}
		lid.phase = shulkerOpening
	case viewers == 0 && lid != nil && lid.phase != shulkerClosing:
		lid.phase = shulkerClosing
	}
}

func (p *Physics) shulkerLidTicks(changes *[]BlockChange) {
	for pos, lid := range p.shulkerLids {
		x, y, z := pos[0], pos[1], pos[2]
		if _, moving := p.w.shulkerLidsOpen.Load(pos); !moving {
			delete(p.shulkerLids, pos)
			continue
		}
		if !registry.BlockOf(p.w.BlockAt(x, y, z)).IsShulkerBox() {
			delete(p.shulkerLids, pos)
			p.w.shulkerLidsOpen.Delete(pos)
			continue
		}
		if !p.chunkTicksNow(x, z) {
			continue
		}
		was := lid.progress
		switch lid.phase {
		case shulkerOpening:
			lid.progress++
			p.shulkerShoves = append(p.shulkerShoves, ShulkerShove{X: x, Y: y, Z: z,
				Facing: registry.StateValue(p.w.BlockAt(x, y, z), registry.PropFacing),
				From:   float32(was) / shulkerLidTicks, To: float32(lid.progress) / shulkerLidTicks})
			if was == 0 {
				p.w.shulkerLidsOpen.Store(pos, lid.progress)
				p.shulkerNeighbourUpdates(x, y, z, changes)
			}
			if lid.progress >= shulkerLidTicks {
				lid.phase = shulkerOpened
				p.shulkerNeighbourUpdates(x, y, z, changes)
			}
		case shulkerClosing:
			lid.progress--
			if was == shulkerLidTicks {
				p.shulkerNeighbourUpdates(x, y, z, changes)
			}
			if lid.progress <= 0 {
				delete(p.shulkerLids, pos)
				p.w.shulkerLidsOpen.Delete(pos)
				p.shulkerNeighbourUpdates(x, y, z, changes)
			}
		}
		if _, moving := p.w.shulkerLidsOpen.Load(pos); moving && p.shulkerLids[pos] == lid {
			p.w.shulkerLidsOpen.Store(pos, lid.progress)
		}
	}
}

func (p *Physics) shulkerNeighbourUpdates(x, y, z int32, changes *[]BlockChange) {
	state := p.w.BlockAt(x, y, z)
	p.shapeUpdateNeighbors(x, y, z, changes)
	p.wakeNeighbors(x, y, z, state, state, changes, wakeWithShapePass)
}
