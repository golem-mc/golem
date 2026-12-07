package world

import (
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const shriekingTicks = 90

type ShriekRequest struct {
	X, Y, Z int32
	Player  uuid.UUID
}

type ShriekResponse struct {
	X, Y, Z   int32
	Warning   int
	CanSummon bool
}

func (p *Physics) ShriekerAt(x, y, z int32) (shrieking, canSummon, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.w.BlockAt(x, y, z)
	if registry.BlockOf(state) != registry.BlockSculkShrieker {
		return false, false, false
	}
	return registry.StateBool(state, registry.PropShrieking), registry.StateBool(state, registry.PropCanSummon), true
}

func (p *Physics) StartShriek(x, y, z int32, warning int) ([]BlockChange, []Effect) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.w.BlockAt(x, y, z)
	if registry.BlockOf(state) != registry.BlockSculkShrieker || registry.StateBool(state, registry.PropShrieking) {
		return nil, nil
	}
	var changes []BlockChange
	p.effects = nil
	if be := p.w.EnsureBlockEntity(x, y, z, KindSculkShrieker); be != nil {
		be.Use(func(b *BlockEntity) { b.WarningLevel = warning })
	}
	next, _ := registry.WithBool(state, registry.PropShrieking, true)
	p.setClientShaped(x, y, z, next, &changes)
	p.scheduleBooked(p.sculkBooked, x, y, z, p.now+shriekingTicks, sculkTickEvent)
	p.effects = append(p.effects, Effect{LevelEvent: 3007, X: x, Y: y, Z: z})
	effects := p.effects
	p.effects = nil
	return changes, effects
}

func (p *Physics) shriekerTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if !registry.StateBool(state, registry.PropShrieking) {
		return
	}
	next, _ := registry.WithBool(state, registry.PropShrieking, false)
	p.setClient(x, y, z, next, changes)
	p.wireWakeNeighbors(x, y, z, changes)
	p.shapeUpdateNeighbors(x, y, z, changes)
	warning := 0
	if be := p.w.BlockEntity(x, y, z); be != nil {
		be.Use(func(b *BlockEntity) { warning = b.WarningLevel })
	}
	p.effects = append(p.effects, Effect{ShriekResponse: &ShriekResponse{
		X: x, Y: y, Z: z, Warning: warning, CanSummon: registry.StateBool(state, registry.PropCanSummon),
	}})
}
