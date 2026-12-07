package world

import "github.com/google/uuid"

type HookKind uint8

const (
	HookBurn HookKind = iota
	HookIgnite
	HookSpread
	HookForm
	HookFade
	HookGrow
	HookFromTo
	HookPhysics
	HookRedstone
	HookPiston
	HookLeaves
	HookSponge
	HookNote
	HookCauldron
	HookFertilize
	HookStructure
	HookMoisture
	HookTNTPrime
)

const (
	HookCauseLava uint8 = iota
	HookCauseSpread
)

type HookDecision struct {
	Kind            HookKind
	X, Y, Z         int32
	Old             uint16
	New             uint16
	From            [3]int32
	Cause           uint8
	OldPower, Power int
	Dir             int
	Extending       bool
	Blocks          [][3]int32
	Instrument      string
	Note            int
	Cells           []BlockChange
	Actor           uuid.UUID
	Cancel          bool
}

type BlockHooks interface {
	Listening(kind HookKind) bool
	// Decide runs listeners with Physics.mu released, on any goroutine.
	Decide(d *HookDecision)
}

func (p *Physics) SetBlockHooks(h BlockHooks) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hooks = h
}

func (p *Physics) listens(kind HookKind) bool {
	return p.hooks != nil && p.hooks.Listening(kind)
}

// Releases mu only here so callers hold no state another goroutine can mutate across it.
func (p *Physics) ask(d *HookDecision) bool {
	if p.hooks == nil {
		return false
	}
	p.mu.Unlock()
	p.hooks.Decide(d)
	p.mu.Lock()
	return d.Cancel || p.w.BlockAt(d.X, d.Y, d.Z) != d.Old
}

func (p *Physics) veto(kind HookKind, x, y, z int32, state uint16, from [3]int32) (uint16, bool) {
	if !p.listens(kind) {
		return state, true
	}
	d := HookDecision{Kind: kind, X: x, Y: y, Z: z, Old: p.w.BlockAt(x, y, z), New: state, From: from}
	if p.ask(&d) {
		return 0, false
	}
	return d.New, true
}

func (p *Physics) redstonePower(x, y, z int32, old, power int) int {
	if old == power || !p.listens(HookRedstone) {
		return power
	}
	d := HookDecision{Kind: HookRedstone, X: x, Y: y, Z: z, Old: p.w.BlockAt(x, y, z), OldPower: old, Power: power}
	if p.ask(&d) {
		return old
	}
	return max(0, min(15, d.Power))
}

func (p *Physics) setCauldron(x, y, z int32, state uint16, changes *[]BlockChange) bool {
	state, ok := p.veto(HookCauldron, x, y, z, state, [3]int32{})
	if ok {
		p.setShaped(x, y, z, state, changes)
	}
	return ok
}

func (p *Physics) physicsVetoed(x, y, z int32, from [3]int32) bool {
	key := [6]int32{x, y, z, from[0], from[1], from[2]}
	if v, ok := p.physicsAsked[key]; ok {
		return v
	}
	hd := HookDecision{Kind: HookPhysics, X: x, Y: y, Z: z, Old: p.w.BlockAt(x, y, z), From: from}
	v := p.ask(&hd)
	if p.physicsAsked == nil {
		p.physicsAsked = map[[6]int32]bool{}
	}
	p.physicsAsked[key] = v
	return v
}
