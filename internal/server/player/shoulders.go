package player

import "github.com/golem-mc/golem/nbt"

type Shoulders struct {
	Left, Right nbt.CompoundTag
	SatAt       int64
}

func (p *Player) Shoulders() Shoulders {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.shoulders
}

func (p *Player) SetShoulders(s Shoulders) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.shoulders = s
}
