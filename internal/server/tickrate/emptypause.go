package tickrate

import "sync/atomic"

type EmptyPause struct {
	seconds atomic.Int32
	empty   int
}

func NewEmptyPause(seconds int) *EmptyPause {
	p := &EmptyPause{}
	p.SetSeconds(seconds)
	return p
}

func (p *EmptyPause) Seconds() int { return int(p.seconds.Load()) }

func (p *EmptyPause) SetSeconds(seconds int) { p.seconds.Store(int32(seconds)) }

func (p *EmptyPause) Tick(players int, sprinting bool) (paused, first bool) {
	threshold := p.Seconds() * 20
	if threshold <= 0 {
		return false, false
	}
	if players == 0 && !sprinting {
		p.empty++
	} else {
		p.empty = 0
	}
	return p.empty >= threshold, p.empty == threshold
}
