package world

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

const (
	tripwireSearchMax = 42
	tripwireRecheck   = 10
)

func tripHookState(facing string, attached, power bool) uint16 {
	id, _ := registry.WithProps(registry.BlockTripwireHook.DefaultState(),
		registry.PropValue{P: registry.PropFacing, V: facing},
		registry.PropValue{P: registry.PropAttached, V: boolStr(attached)},
		registry.PropValue{P: registry.PropPowered, V: boolStr(power)})
	return id
}

func (p *Physics) TripwireHookPlaced(x, y, z int32) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.w.BlockAt(x, y, z)
	if !isTripHook[registry.BlockOf(state)] {
		return nil, nil, nil
	}
	var changes []BlockChange
	p.effects, p.wakePrimes = nil, nil
	p.tripHookCalculate(x, y, z, facingOfState(state), tripHookAttached(state), registry.StatePowered(state), false, false, -1, 0, &changes, &p.effects)
	effects, primes := p.takeWake()
	return changes, effects, primes
}

func (p *Physics) tripHookCalculate(x, y, z int32, d int, wasAttached, wasPower, isBeingDestroyed, canUpdate bool, wireSource int, wireSourceState uint16, changes *[]BlockChange, effects *[]Effect) {
	attached := !isBeingDestroyed
	power := false
	receiverPos := 0
	var wireStates [tripwireSearchMax]uint16
	for i := 1; i < tripwireSearchMax; i++ {
		wState := p.w.BlockAt(x+dirDelta[d][0]*int32(i), y, z+dirDelta[d][2]*int32(i))
		if i == wireSource && wireSourceState != 0 {
			wState = wireSourceState
		}
		wBlock := registry.BlockOf(wState)
		if isTripHook[wBlock] {
			if facingOfState(wState) != blocklogic.Opposite(d) {
				break
			}
			receiverPos = i
			break
		}
		if isTripwire[wBlock] || i == wireSource {
			armed := !registry.StateBool(wState, registry.PropDisarmed)
			power = power || armed && registry.StatePowered(wState)
			wireStates[i] = wState
			if i == wireSource {
				p.schedulePriority(x, y, z, p.now+tripwireRecheck, tickPriorityNormal)
				attached = attached && armed
			}
			continue
		}
		attached = false
	}
	newAttached := attached
	attached = attached && receiverPos > 1
	power = power && attached
	if receiverPos > 0 {
		rx, rz := x+dirDelta[d][0]*int32(receiverPos), z+dirDelta[d][2]*int32(receiverPos)
		p.setShaped(rx, y, rz, tripHookState(blocklogic.FaceName(blocklogic.Opposite(d)), newAttached, power), changes)
		p.tripHookNotifyNeighbors(rx, y, rz, blocklogic.Opposite(d), changes)
		if !isTripHook[registry.BlockOf(p.w.BlockAt(x, y, z))] {
			p.tripHookOnRemoved(x, y, z, d, newAttached, power, changes, effects)
			return
		}
		p.tripEmitState(rx, y, rz, attached, power, wasAttached, wasPower, effects)
	}
	p.tripEmitState(x, y, z, attached, power, wasAttached, wasPower, effects)
	if !isBeingDestroyed {
		p.setShaped(x, y, z, tripHookState(blocklogic.FaceName(d), newAttached, power), changes)
		if canUpdate {
			p.tripHookNotifyNeighbors(x, y, z, d, changes)
		}
	}
	if wasAttached != attached {
		for i := 1; i < receiverPos; i++ {
			if wireStates[i] == 0 {
				continue
			}
			ws, ok := registry.WithBool(wireStates[i], registry.PropAttached, attached)
			if !ok {
				continue
			}
			cx, cz := x+dirDelta[d][0]*int32(i), z+dirDelta[d][2]*int32(i)
			if cur := registry.BlockOf(p.w.BlockAt(cx, y, cz)); !isTripwire[cur] && !isTripHook[cur] {
				continue
			}
			p.setShaped(cx, y, cz, ws, changes)
		}
	}
}

func (p *Physics) tripHookNotifyNeighbors(x, y, z int32, facing int, changes *[]BlockChange) {
	p.wireWakeNeighbors(x, y, z, changes)
	dx, dy, dz := dirDelta[blocklogic.Opposite(facing)][0], dirDelta[blocklogic.Opposite(facing)][1], dirDelta[blocklogic.Opposite(facing)][2]
	p.wireWakeNeighbors(x+dx, y+dy, z+dz, changes)
}

func (p *Physics) tripEmitState(x, y, z int32, attached, power, wasAttached, wasPower bool, effects *[]Effect) {
	var sound registry.Sound
	var event registry.GameEvent
	var pitch float32
	switch {
	case power && !wasPower:
		sound, pitch, event = registry.SoundBlockTripwireClickOn, 0.6, GameEventBlockActivate
	case !power && wasPower:
		sound, pitch, event = registry.SoundBlockTripwireClickOff, 0.5, GameEventBlockDeactivate
	case attached && !wasAttached:
		sound, pitch, event = registry.SoundBlockTripwireAttach, 0.7, GameEventBlockAttach
	case !attached && wasAttached:
		sound, event = registry.SoundBlockTripwireDetach, GameEventBlockDetach
		pitch = 1.2 / (p.rng.Float32()*0.2 + 0.9)
	default:
		return
	}
	*effects = append(*effects, Effect{SoundID: sound, X: x, Y: y, Z: z, Volume: 0.4, Pitch: pitch, GameEvent: event})
}

func (p *Physics) tripHookOnRemoved(x, y, z int32, f int, attached, power bool, changes *[]BlockChange, effects *[]Effect) {
	if attached || power {
		p.tripHookCalculate(x, y, z, f, attached, power, true, false, -1, 0, changes, effects)
	}
	if power {
		p.tripHookNotifyNeighbors(x, y, z, f, changes)
	}
}

func tripHookAttached(state uint16) bool { return registry.StateBool(state, registry.PropAttached) }

func (p *Physics) tripHookTick(x, y, z int32, state uint16, changes *[]BlockChange, effects *[]Effect) {
	p.tripHookCalculate(x, y, z, facingOfState(state), tripHookAttached(state), registry.StatePowered(state), false, true, -1, 0, changes, effects)
}

func (p *Physics) tripwireOnPlace(x, y, z int32, state uint16, changes *[]BlockChange, effects *[]Effect) {
	p.tripwireUpdateSource(x, y, z, state, changes, effects)
}

func (p *Physics) tripwireUpdateSource(x, y, z int32, state uint16, changes *[]BlockChange, effects *[]Effect) {
	for _, d := range []int{dirSouth, dirWest} {
		for i := 1; i < tripwireSearchMax; i++ {
			nx, nz := x+dirDelta[d][0]*int32(i), z+dirDelta[d][2]*int32(i)
			nBlock := registry.BlockOf(p.w.BlockAt(nx, y, nz))
			if !isTripwire[nBlock] && !isTripHook[nBlock] {
				break
			}
			if isTripHook[nBlock] {
				nState := p.w.BlockAt(nx, y, nz)
				if facingOfState(nState) != blocklogic.Opposite(d) {
					break
				}
				p.tripHookCalculate(nx, y, nz, facingOfState(nState), tripHookAttached(nState), registry.StatePowered(nState), false, true, i, state, changes, effects)
				break
			}
		}
	}
}

func (p *Physics) tripwireCheckPressed(x, y, z int32, state uint16, changes *[]BlockChange, effects *[]Effect) {
	wasPressed := registry.StatePowered(state)
	pressed := p.tripwirePressedIn(x, y, z, registry.StateBool(state, registry.PropAttached)) > 0
	if pressed != wasPressed {
		state, ok := registry.WithBool(p.w.BlockAt(x, y, z), registry.PropPowered, pressed)
		if !ok {
			return
		}
		p.setShaped(x, y, z, state, changes)
		p.tripwireUpdateSource(x, y, z, state, changes, effects)
	}
	if pressed {
		p.schedulePriority(x, y, z, p.now+tripwireRecheck, tickPriorityNormal)
	} else if wasPressed {
		p.schedule(x, y, z, p.now)
	}
}

func (p *Physics) tripwirePressedIn(x, y, z int32, attached bool) int {
	if p.toucher == nil {
		return 0
	}
	minY, maxY := 0.0, 8.0/16.0
	if attached {
		minY, maxY = 1.0/16.0, 2.5/16.0
	}
	return p.toucher.Pressing(Box{
		MinX: float64(x), MinY: float64(y) + minY, MinZ: float64(z),
		MaxX: float64(x + 1), MaxY: float64(y) + maxY, MaxZ: float64(z + 1),
	})
}

func (p *Physics) tripwireTick(x, y, z int32, state uint16, changes *[]BlockChange, effects *[]Effect) {
	if !registry.StatePowered(state) {
		return
	}
	p.tripwireCheckPressed(x, y, z, state, changes, effects)
}
