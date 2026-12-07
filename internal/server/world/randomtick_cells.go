package world

type randomTickMask [blocksPerSection / 64]uint64

// The caller holds the world lock.
func (m *randomTickMask) ticks(i int) bool {
	return m[i>>6]>>(i&63)&1 != 0
}

// The caller holds the world write lock.
func (m *randomTickMask) flip(i int) {
	m[i>>6] ^= 1 << (i & 63)
}

// Called under the world read lock.
func (s *section) tickCells(b *blockWords) *randomTickMask {
	if s.ticking <= 0 || s.ticking >= blocksPerSection || b == nil {
		return nil
	}
	if m := s.tickMask.Load(); m != nil {
		return m
	}
	m := new(randomTickMask)
	var ticks [256]bool
	for v, state := range b.palette {
		ticks[v] = randomlyTicking(uint16(state))
	}
	i := 0
	for _, word := range b.words {
		for j := 0; j < b.perWord && i < blocksPerSection; j++ {
			value := word & b.mask
			var on bool
			if b.palette != nil {
				on = ticks[value]
			} else {
				on = randomlyTicking(uint16(value))
			}
			if on {
				m[i>>6] |= 1 << (i & 63)
			}
			word >>= b.bits
			i++
		}
	}
	if !s.tickMask.CompareAndSwap(nil, m) {
		m = s.tickMask.Load()
	}
	return m
}
