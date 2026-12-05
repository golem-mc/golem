package entity

import "github.com/golem-mc/golem/nbt"

func brainTag(memories *memoryMap) *nbt.OrderedCompound {
	tag := nbt.NewOrderedCompound(1)
	tag.Set("memories", memories.encode())
	return tag
}

func memoryTag(value nbt.Tag, ttl ...int64) *nbt.OrderedCompound {
	tag := nbt.NewOrderedCompound(2)
	tag.Set("value", value)
	if len(ttl) > 0 {
		tag.Set("ttl", nbt.Long(ttl[0]))
	}
	return tag
}

func globalPosTag(g GlobalPos) *nbt.OrderedCompound {
	tag := nbt.NewOrderedCompound(2)
	tag.Set("dimension", nbt.String(g.Dim))
	tag.Set("pos", nbt.IntArray{g.X, g.Y, g.Z})
	return tag
}

type memoryCodec struct {
	load bool
	mems *memoryMap
}

func (m *Mob) brainFields(c mobCodec, rest **memoryMap, fields func(b *memoryCodec)) {
	b := &memoryCodec{load: c.load}
	if c.load {
		brain, _ := nbt.CompoundView(c.tag["Brain"])
		b.mems = m.loadMemoryMap(brain["memories"])
	} else {
		b.mems = m.newMemoryMap()
		if rest != nil {
			b.mems.addCopy(*rest)
		}
	}
	fields(b)
	if !c.load {
		c.set("Brain", brainTag(b.mems))
	} else if rest != nil {
		*rest = b.mems
	}
}

func (b *memoryCodec) take(key string) nbt.Compound {
	mem, _ := nbt.CompoundView(b.mems.entries[key])
	b.mems.Delete(key)
	return mem
}

func (b *memoryCodec) ticks(key string, v *int) {
	if !b.load {
		if *v > 0 {
			b.mems.Set(key, memoryTag(nbt.Int(*v)))
		}
		return
	}
	n, _ := nbt.IntValue(b.take(key)["value"])
	*v = max(int(n), 0)
}

func memoryExpiry[T int | int64](b *memoryCodec, key string, value nbt.Tag, v *T) {
	if !b.load {
		if *v > 0 {
			b.mems.Set(key, memoryTag(value, int64(*v)))
		}
		return
	}
	mem := b.take(key)
	*v = 0
	if _, unit := nbt.CompoundView(mem["value"]); unit || nbt.BoolField(mem, "value") {
		ttl, _ := nbt.LongValue(mem["ttl"])
		*v = T(max(ttl, 0))
	}
}

func (b *memoryCodec) unit(key string, v *bool) {
	if !b.load {
		if *v {
			b.mems.Set(key, memoryTag(nbt.NewOrderedCompound(0)))
		}
		return
	}
	_, *v = nbt.CompoundView(b.take(key)["value"])
}

func (b *memoryCodec) globalPos(key string, p **GlobalPos) {
	if !b.load {
		if *p != nil {
			b.mems.Set(key, memoryTag(globalPosTag(**p)))
		}
		return
	}
	*p = nil
	v, _ := nbt.CompoundView(b.take(key)["value"])
	dim, ok := nbt.Get[nbt.String](v, "dimension")
	pos, ok2 := nbt.Get[nbt.IntArray](v, "pos")
	if ok && ok2 && len(pos) == 3 {
		*p = &GlobalPos{string(dim), pos[0], pos[1], pos[2]}
	}
}

func (b *memoryCodec) long(key string, v *int64) {
	if !b.load {
		if *v != 0 {
			b.mems.Set(key, memoryTag(nbt.Long(*v)))
		}
		return
	}
	*v, _ = nbt.LongValue(b.take(key)["value"])
}
