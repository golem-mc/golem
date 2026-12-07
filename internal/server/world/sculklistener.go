package world

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func listenerKind(kind BlockEntityKind) bool {
	return kind == KindSculkSensor || kind == KindCalibratedSculkSensor || kind == KindSculkShrieker
}

func (l vibrationListener) encode() nbt.CompoundTag {
	selector := nbt.NewOrderedCompound(2)
	if l.hasCandidate {
		selector.Set("event", l.candidate.encode())
		selector.Set("tick", nbt.Long(l.candidateTick))
	} else {
		selector.Set("tick", nbt.Long(-1))
	}
	out := nbt.NewOrderedCompound(5)
	if l.hasCurrent {
		out.Set("event", l.current.encode())
	}
	out.Set("selector", selector)
	out.Set("event_delay", nbt.Int(l.travel))
	return out
}

func (v vibrationInfo) encode() nbt.CompoundTag {
	out := nbt.NewOrderedCompound(5)
	name := v.event.Name()
	if v.unknownEvent != "" {
		name = v.unknownEvent
	}
	out.Set("game_event", nbt.String(name))
	out.Set("distance", nbt.Float(v.dist))
	out.Set("pos", nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{nbt.Double(v.x), nbt.Double(v.y), nbt.Double(v.z)}})
	if v.player != uuid.Nil {
		out.Set("source", nbt.UUIDToIntArray(v.player))
	}
	if v.mob != uuid.Nil {
		out.Set("source", nbt.UUIDToIntArray(v.mob))
		out.Set("source_is_mob", nbt.Byte(1))
	}
	return out
}

func decodeListener(c nbt.Compound) (vibrationListener, bool) {
	var l vibrationListener
	selector, ok := nbt.Get[nbt.Compound](c, "selector")
	if !ok {
		return l, false
	}
	tick, ok := codecLong(selector["tick"])
	if !ok {
		return l, false
	}
	if tag, present := c["event_delay"]; present {
		delay, ok := nbt.IntValue(tag)
		if !ok || delay < 0 {
			return l, false
		}
		l.travel = int(delay)
	}
	if event, ok := nbt.Get[nbt.Compound](selector, "event"); ok {
		if l.candidate, l.hasCandidate = decodeVibrationInfo(event); l.hasCandidate {
			l.candidateTick = tick
		}
	}
	if event, ok := nbt.Get[nbt.Compound](c, "event"); ok {
		l.current, l.hasCurrent = decodeVibrationInfo(event)
	}
	return l, true
}

// Deliberately unlike vanilla, unknown game events read with frequency 0.
func decodeVibrationInfo(c nbt.Compound) (vibrationInfo, bool) {
	name, ok := nbt.Get[nbt.String](c, "game_event")
	if !ok || name == "" || !protocol.ValidIdentifier(string(name)) {
		return vibrationInfo{}, false
	}
	dist, ok := nbt.FloatField(c, "distance")
	if !ok || !(dist >= 0 && dist <= math.MaxFloat32) {
		return vibrationInfo{}, false
	}
	pos, ok := nbt.Get[nbt.List](c, "pos")
	if !ok || len(pos.Items) != 3 {
		return vibrationInfo{}, false
	}
	var xyz [3]float64
	for i, item := range pos.Items {
		if xyz[i], ok = doubleOf(item); !ok {
			return vibrationInfo{}, false
		}
	}
	event := registry.GameEventByName(registry.Qualify(string(name)))
	v := vibrationInfo{x: xyz[0], y: xyz[1], z: xyz[2], dist: dist, event: event, freq: VibrationFrequency(event)}
	if event == registry.GameEventNone {
		v.unknownEvent = registry.Qualify(string(name))
	}
	if owner, ok := nbt.UUIDField(c, "projectile_owner"); ok {
		v.player = owner
	} else if source, ok := nbt.UUIDField(c, "source"); ok {
		if nbt.BoolField(c, "source_is_mob") {
			v.mob = source
		} else {
			v.player = source
		}
	}
	return v, true
}

func doubleOf(tag nbt.Tag) (float64, bool) {
	switch v := tag.(type) {
	case nbt.Byte:
		return float64(v), true
	case nbt.Short:
		return float64(v), true
	case nbt.Int:
		return float64(v), true
	case nbt.Long:
		return float64(v), true
	case nbt.Float:
		return float64(v), true
	case nbt.Double:
		return float64(v), true
	}
	return 0, false
}

func codecLong(tag nbt.Tag) (int64, bool) {
	if d, ok := tag.(nbt.Double); ok {
		tag = nbt.Double(math.Trunc(float64(d)))
	}
	return nbt.LongValue(tag)
}

func (p *Physics) adoptListeners() {
	for _, be := range p.w.loadedListeners() {
		var key blockKey
		var l vibrationListener
		be.Use(func(b *BlockEntity) { key, l = blockKey{b.X, b.Y, b.Z}, b.listener })
		if !l.hasCandidate && !l.hasCurrent {
			delete(p.listeners, key)
			continue
		}
		l.reloadParticle = l.hasCurrent
		p.listeners[key] = &l
	}
}

func (p *Physics) saveListener(k blockKey) {
	kind := kindOfID(registry.BlockOf(p.w.BlockAt(k.x, k.y, k.z)).Name())
	if !listenerKind(kind) {
		return
	}
	var l vibrationListener
	if live := p.listeners[k]; live != nil {
		l = *live
		l.reloadParticle = false
	}
	be := p.w.BlockEntity(k.x, k.y, k.z)
	if be == nil {
		if l == (vibrationListener{}) {
			return
		}
		if be = p.w.EnsureBlockEntity(k.x, k.y, k.z, kind); be == nil {
			return
		}
	}
	be.Use(func(b *BlockEntity) { b.listener = l })
	p.w.MarkDirty(ChunkPos{X: k.x >> 4, Z: k.z >> 4})
}

func (w *World) loadedListeners() []*BlockEntity {
	w.mu.RLock()
	defer w.mu.RUnlock()
	var out []*BlockEntity
	for _, be := range w.sculkBlockEntities.bes {
		if be != nil && listenerKind(be.Kind) && be.listenerLoaded.Swap(false) {
			out = append(out, be)
		}
	}
	return out
}
