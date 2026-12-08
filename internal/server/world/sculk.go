package world

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const (
	sculkSensorRange   = 8
	sculkActiveTicks   = 30
	sculkCooldownTicks = 10

	sculkTickEvent = 1<<6 | 1<<7

	calibratedActiveTicks = 10
	calibratedSensorRange = 16
	sculkShrieker         = "minecraft:sculk_shrieker"
)

func isSculkSensor(block registry.Block) bool {
	return block == registry.BlockSculkSensor || block == registry.BlockCalibratedSculkSensor
}

func sensorRange(block registry.Block) int {
	if block == registry.BlockCalibratedSculkSensor {
		return calibratedSensorRange
	}
	return sculkSensorRange
}

func sensorActiveTicks(block registry.Block) int64 {
	if block == registry.BlockCalibratedSculkSensor {
		return calibratedActiveTicks
	}
	return sculkActiveTicks
}

type Vibration struct {
	X, Y, Z        float64
	Event          registry.GameEvent
	unknownEvent   string
	Frequency      int
	Radius         int
	PlaceOrDestroy bool
	Player         uuid.UUID
	Mob            uuid.UUID
}

type vibrationInfo struct {
	x, y, z      float64
	dist         float32
	event        registry.GameEvent
	unknownEvent string
	freq         int
	player       uuid.UUID
	mob          uuid.UUID
}

type vibrationListener struct {
	candidate      vibrationInfo
	candidateTick  int64
	hasCandidate   bool
	current        vibrationInfo
	hasCurrent     bool
	travel         int
	reloadParticle bool
}

var vibrationFrequency = [registry.GameEventCount]int{
	registry.GameEventStep: 1, registry.GameEventSwim: 1, registry.GameEventFlap: 1,
	registry.GameEventProjectileLand: 2, registry.GameEventHitGround: 2, registry.GameEventSplash: 2, registry.GameEventBounce: 2,
	registry.GameEventItemInteractFinish: 3, registry.GameEventProjectileShoot: 3, registry.GameEventInstrumentPlay: 3,
	registry.GameEventEntityAction: 4, registry.GameEventElytraGlide: 4, registry.GameEventUnequip: 4,
	registry.GameEventEntityDismount: 5, registry.GameEventEquip: 5,
	registry.GameEventEntityInteract: 6, registry.GameEventShear: 6, registry.GameEventEntityMount: 6,
	registry.GameEventEntityDamage: 7,
	registry.GameEventDrink:        8, registry.GameEventEat: 8,
	registry.GameEventContainerClose: 9, registry.GameEventBlockClose: 9, registry.GameEventBlockDeactivate: 9, registry.GameEventBlockDetach: 9,
	registry.GameEventContainerOpen: 10, registry.GameEventBlockOpen: 10, registry.GameEventBlockActivate: 10, registry.GameEventBlockAttach: 10,
	registry.GameEventPrimeFuse: 10, registry.GameEventNoteBlockPlay: 10,
	registry.GameEventBlockChange:  11,
	registry.GameEventBlockDestroy: 12, registry.GameEventFluidPickup: 12,
	registry.GameEventBlockPlace: 13, registry.GameEventFluidPlace: 13,
	registry.GameEventEntityPlace: 14, registry.GameEventLightningStrike: 14, registry.GameEventTeleport: 14,
	registry.GameEventEntityDie: 15, registry.GameEventExplode: 15,
	registry.GameEventResonate1: 1, registry.GameEventResonate2: 2, registry.GameEventResonate3: 3, registry.GameEventResonate4: 4,
	registry.GameEventResonate5: 5, registry.GameEventResonate6: 6, registry.GameEventResonate7: 7, registry.GameEventResonate8: 8,
	registry.GameEventResonate9: 9, registry.GameEventResonate10: 10, registry.GameEventResonate11: 11, registry.GameEventResonate12: 12,
	registry.GameEventResonate13: 13, registry.GameEventResonate14: 14, registry.GameEventResonate15: 15,
}

func VibrationFrequency(event registry.GameEvent) int {
	if int(event) >= len(vibrationFrequency) {
		return 0
	}
	return vibrationFrequency[event]
}

func (l *vibrationListener) offer(v vibrationInfo, tick int64) {
	if l.hasCandidate {
		if tick != l.candidateTick || v.dist > l.candidate.dist {
			return
		}
		if v.dist == l.candidate.dist && v.freq <= l.candidate.freq {
			return
		}
	}
	l.candidate, l.candidateTick, l.hasCandidate = v, tick, true
}

func vibrationStrength(distance float32, radius int) int {
	scale := 15.0 / float64(radius)
	return max(1, 15-int(math.Floor(scale*float64(distance))))
}

func (w *World) vibrationListenersNear(cx, cy, cz, r int32, buf []blockKey) []blockKey {
	return w.sculkCellsNear(cx, cy, cz, r, vibrationListenerCell, buf)
}

func (p *Physics) Vibrate(v Vibration) {
	if !v.Event.InTag(registry.GameEventTagIDVibrations) && !v.Event.InTag(registry.GameEventTagIDShriekerCanListen) {
		return
	}
	sensors := p.w.vibrationListenersNear(floorCell(v.X), floorCell(v.Y), floorCell(v.Z), calibratedSensorRange, nil)
	if len(sensors) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.offerVibration(v, sensors)
}

func (p *Physics) SneakedPast(x, y, z float64) bool {
	cx, cy, cz := floorCell(x), floorCell(y), floorCell(z)
	sensors := p.w.vibrationListenersNear(cx, cy, cz, calibratedSensorRange, nil)
	if len(sensors) == 0 {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, key := range sensors {
		block := registry.BlockOf(p.w.BlockAt(key.x, key.y, key.z))
		if !isSculkSensor(block) {
			continue
		}
		r := int32(sensorRange(block))
		if dx, dy, dz := key.x-cx, key.y-cy, key.z-cz; dx*dx+dy*dy+dz*dz > r*r {
			continue
		}
		if l := p.listeners[key]; l != nil && l.hasCurrent {
			continue
		}
		return true
	}
	return false
}

func (p *Physics) StepOnSensor(x, y, z int32, v Vibration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := blockKey{x, y, z}
	state := p.w.BlockAt(x, y, z)
	block := registry.BlockOf(state)
	if !isSculkSensor(block) || registry.StateValue(state, registry.PropSculkSensorPhase) != "inactive" || !p.hearsFrequency(key, state, v.Frequency) {
		return
	}
	l := p.listeners[key]
	if l == nil {
		l = &vibrationListener{}
		p.listeners[key] = l
	}
	before := *l
	l.offer(p.vibrationInfoFor(key, v), p.now)
	if *l != before {
		p.saveListener(key)
	}
}

func floorCell(v float64) int32 { return int32(math.Floor(v)) }

// Runs under p.mu.
func (p *Physics) vibrateLocked(v Vibration) {
	p.offerVibration(v, p.w.vibrationListenersNear(floorCell(v.X), floorCell(v.Y), floorCell(v.Z), calibratedSensorRange, nil))
}

func (p *Physics) offerVibration(v Vibration, sensors []blockKey) {
	cx, cy, cz := floorCell(v.X), floorCell(v.Y), floorCell(v.Z)
	for _, key := range sensors {
		if v.PlaceOrDestroy && key == (blockKey{cx, cy, cz}) {
			continue
		}
		sensorState := p.w.BlockAt(key.x, key.y, key.z)
		block := registry.BlockOf(sensorState)
		switch {
		case block == registry.BlockSculkShrieker:
			if !v.Event.InTag(registry.GameEventTagIDShriekerCanListen) || registry.StateValue(sensorState, registry.PropShrieking) != "false" || v.Player == uuid.Nil {
				continue
			}
		case isSculkSensor(block):
			if v.Frequency <= 0 || !v.Event.InTag(registry.GameEventTagIDVibrations) || registry.StateValue(sensorState, registry.PropSculkSensorPhase) != "inactive" {
				continue
			}
		default:
			continue
		}
		r := int32(sensorRange(block))
		if dx, dy, dz := key.x-cx, key.y-cy, key.z-cz; dx*dx+dy*dy+dz*dz > r*r ||
			(v.Radius > 0 && dx*dx+dy*dy+dz*dz > int32(v.Radius*v.Radius)) {
			continue
		}
		if !p.hearsFrequency(key, sensorState, v.Frequency) {
			continue
		}
		l := p.listeners[key]
		if l != nil && l.hasCurrent {
			continue
		}
		if VibrationOccluded(p.w, v.X, v.Y, v.Z, float64(key.x), float64(key.y), float64(key.z)) {
			continue
		}
		if l == nil {
			l = &vibrationListener{}
			p.listeners[key] = l
		}
		before := *l
		l.offer(p.vibrationInfoFor(key, v), p.now)
		if *l != before {
			p.saveListener(key)
		}
	}
}

func (p *Physics) hearsFrequency(key blockKey, state uint16, freq int) bool {
	if registry.BlockOf(state) != registry.BlockCalibratedSculkSensor {
		return true
	}
	want := p.signalAt(key.x, key.y, key.z, blocklogic.Opposite(registry.StateFacing(state)))
	return want == 0 || want == freq
}

func (p *Physics) vibrationInfoFor(key blockKey, v Vibration) vibrationInfo {
	dx := v.X - (float64(key.x) + 0.5)
	dy := v.Y - (float64(key.y) + 0.5)
	dz := v.Z - (float64(key.z) + 0.5)
	return vibrationInfo{
		x: v.X, y: v.Y, z: v.Z,
		dist:         float32(math.Sqrt(dx*dx + dy*dy + dz*dz)),
		event:        v.Event,
		unknownEvent: v.unknownEvent,
		freq:         v.Frequency,
		player:       v.Player,
		mob:          v.Mob,
	}
}

func VibrationOccluded(w BlockReader, x, y, z, ex, ey, ez float64) bool {
	const nudge = float64(float32(1.0e-5))
	fx := math.Floor(x) + 0.5
	fy := math.Floor(y) + 0.5
	fz := math.Floor(z) + 0.5
	tx, ty, tz := math.Floor(ex)+0.5, math.Floor(ey)+0.5, math.Floor(ez)+0.5
	for _, d := range [6][3]float64{{1, 0, 0}, {-1, 0, 0}, {0, 1, 0}, {0, -1, 0}, {0, 0, 1}, {0, 0, -1}} {
		ox, oy, oz := fx+d[0]*nudge, fy+d[1]*nudge, fz+d[2]*nudge
		blocked := TraverseBlocks(ox, oy, oz, tx-ox, ty-oy, tz-oz, func(x, y, z, _ int32) bool {
			return registry.BlockOf(w.BlockAt(x, y, z)).InTag(registry.TagIDOccludesVibrationSignals)
		})
		if !blocked {
			return false
		}
	}
	return true
}

func (p *Physics) vibrationTicks(changes *[]BlockChange) {
	p.adoptListeners()
	for key, l := range p.listeners {
		before := *l
		if !l.hasCurrent && l.hasCandidate && l.candidateTick < p.now {
			l.current, l.hasCurrent, l.hasCandidate = l.candidate, true, false
			l.travel = travelTicks(l.current.dist)
			p.effects = append(p.effects, Effect{Vibration: &VibrationParticle{
				X: l.current.x, Y: l.current.y, Z: l.current.z,
				DestX: key.x, DestY: key.y, DestZ: key.z, ArrivalTicks: l.travel,
			}})
		}
		if l.hasCurrent {
			if l.reloadParticle {
				l.reloadParticle = false
				p.effects = append(p.effects, Effect{Vibration: reloadedParticle(key, l)})
			}
			l.travel = max(0, l.travel-1)
			if l.travel <= 0 {
				l.hasCurrent = false
				p.receiveVibration(key, l, changes)
			}
		}
		if !l.hasCandidate && !l.hasCurrent {
			delete(p.listeners, key)
		}
		if *l != before {
			p.saveListener(key)
		}
	}
}

func travelTicks(dist float32) int {
	return int(math.Floor(float64(dist)))
}

func reloadedParticle(key blockKey, l *vibrationListener) *VibrationParticle {
	progress := 0.0
	if full := travelTicks(l.current.dist); full > 0 {
		progress = 1 - float64(l.travel)/float64(full)
	}
	lerp := func(from, to float64) float64 { return from + progress*(to-from) }
	return &VibrationParticle{
		X:     lerp(l.current.x, float64(key.x)+0.5),
		Y:     lerp(l.current.y, float64(key.y)+0.5),
		Z:     lerp(l.current.z, float64(key.z)+0.5),
		DestX: key.x, DestY: key.y, DestZ: key.z, ArrivalTicks: l.travel,
	}
}

func (p *Physics) receiveVibration(key blockKey, l *vibrationListener, changes *[]BlockChange) {
	state := p.w.BlockAt(key.x, key.y, key.z)
	block := registry.BlockOf(state)
	if block == registry.BlockSculkShrieker {
		p.effects = append(p.effects, Effect{Shriek: &ShriekRequest{X: key.x, Y: key.y, Z: key.z, Player: l.current.player}})
		return
	}
	if !isSculkSensor(block) || registry.StateValue(state, registry.PropSculkSensorPhase) != "inactive" {
		return
	}
	dx := float64(int32(math.Floor(l.current.x)) - key.x)
	dy := float64(int32(math.Floor(l.current.y)) - key.y)
	dz := float64(int32(math.Floor(l.current.z)) - key.z)
	dist := float32(math.Sqrt(dx*dx + dy*dy + dz*dz))
	if be := p.w.EnsureBlockEntity(key.x, key.y, key.z, kindOfID(block.Name())); be != nil {
		be.Use(func(b *BlockEntity) { b.SculkFrequency = l.current.freq })
	}
	p.sculkSetPhase(key.x, key.y, key.z, state, "active", vibrationStrength(dist, sensorRange(block)), changes)
	p.scheduleBooked(p.sculkBooked, key.x, key.y, key.z, p.now+sensorActiveTicks(block), sculkTickEvent)
	p.sculkUpdateNeighbours(key.x, key.y, key.z, changes)
	p.sculkResonate(key, l.current.freq, l.current.player, l.current.mob)
	click := Vibration{
		X: float64(key.x) + 0.5, Y: float64(key.y) + 0.5, Z: float64(key.z) + 0.5,
		Event: registry.GameEventSculkSensorTendrilsClicking, Player: l.current.player, Mob: l.current.mob,
	}
	p.vibrateLocked(click)
	p.effects = append(p.effects, Effect{ListenerEvent: &click})
	p.sculkSound(key.x, key.y, key.z, state, registry.SoundBlockSculkSensorClicking)
}

var resonancePitch = func() [16]float32 {
	tones := [16]int{0, 0, 2, 4, 6, 7, 9, 10, 12, 14, 15, 18, 19, 21, 22, 24}
	var out [16]float32
	for i, tone := range tones {
		out[i] = float32(math.Pow(2, float64(tone-12)/12))
	}
	return out
}()

func (p *Physics) sculkResonate(key blockKey, freq int, player, mob uuid.UUID) {
	for d := range dirCount {
		x, y, z := key.x+dirDelta[d][0], key.y+dirDelta[d][1], key.z+dirDelta[d][2]
		if !registry.BlockOf(p.w.BlockAt(x, y, z)).InTag(registry.TagIDVibrationResonators) {
			continue
		}
		v := Vibration{
			X: float64(x) + 0.5, Y: float64(y) + 0.5, Z: float64(z) + 0.5,
			Frequency: freq, Player: player, Mob: mob,
		}
		if freq == 0 {
			v.unknownEvent = "minecraft:resonate_0"
		} else {
			v.Event = registry.GameEventResonate1 + registry.GameEvent(freq-1)
		}
		p.vibrateLocked(v)
		p.effects = append(p.effects, Effect{ListenerEvent: &v})
		p.effects = append(p.effects, Effect{
			SoundID: registry.SoundBlockAmethystBlockResonate, X: x, Y: y, Z: z,
			Volume: 1, Pitch: resonancePitch[freq],
		})
	}
}

func (p *Physics) sculkTick(x, y, z int32, changes *[]BlockChange) {
	state := p.w.BlockAt(x, y, z)
	block := registry.BlockOf(state)
	if block == registry.BlockSculkShrieker {
		p.shriekerTick(x, y, z, state, changes)
		return
	}
	if block == registry.BlockSculkCatalyst {
		p.catalystEndPulse(x, y, z, state, changes)
		return
	}
	if !isSculkSensor(block) {
		return
	}
	switch registry.StateValue(state, registry.PropSculkSensorPhase) {
	case "active":
		p.sculkSetPhase(x, y, z, state, "cooldown", 0, changes)
		p.scheduleBooked(p.sculkBooked, x, y, z, p.now+sculkCooldownTicks, sculkTickEvent)
		p.sculkUpdateNeighbours(x, y, z, changes)
	case "cooldown":
		p.sculkSetPhase(x, y, z, state, "inactive", 0, changes)
		p.sculkSound(x, y, z, state, registry.SoundBlockSculkSensorClickingStop)
	}
}

func (p *Physics) sculkSetPhase(x, y, z int32, state uint16, phase string, power int, changes *[]BlockChange) {
	next, ok := registry.WithProp(state, registry.PropSculkSensorPhase, phase)
	if !ok {
		return
	}
	next, ok = registry.WithInt(next, registry.PropPower, power)
	if !ok {
		return
	}
	p.setClient(x, y, z, next, changes)
	p.wireWakeNeighbors(x, y, z, changes)
	p.shapeUpdateNeighbors(x, y, z, changes)
	p.analogOutputChanged(x, y, z, p.now)
}

func (p *Physics) sculkUpdateNeighbours(x, y, z int32, changes *[]BlockChange) {
	p.wireWakeNeighbors(x, y, z, changes)
	p.wireWakeNeighbors(x, y-1, z, changes)
}

func (p *Physics) sculkSound(x, y, z int32, state uint16, sound registry.Sound) {
	if registry.StateBool(state, registry.PropWaterlogged) {
		return
	}
	p.effects = append(p.effects, Effect{
		SoundID: sound, X: x, Y: y, Z: z, Volume: 1, Pitch: rand.Float32()*0.2 + 0.8,
	})
}

func (p *Physics) sculkOnPlace(x, y, z int32, state, oldState uint16, changes *[]BlockChange) {
	if registry.BlockOf(oldState) == registry.BlockOf(state) {
		return
	}
	if registry.StatePower(state) == 0 || p.sculkBooked[blockKey{x, y, z}] {
		return
	}
	next, _ := registry.WithInt(state, registry.PropPower, 0)
	p.setClient(x, y, z, next, changes)
}
