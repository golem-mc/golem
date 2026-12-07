package world

func (b *BlockEntity) Sleeping() bool { return b.ticker.Load()&1 != 0 }

// May run under the world lock.
func (b *BlockEntity) StateWritten() {
	if b.Kind == KindCampfire {
		b.cookReset.Store(true)
	}
	b.Wake()
}

// May run under the world lock, without the entity lock.
func (b *BlockEntity) Wake() {
	switch b.Kind {
	case KindFurnace, KindBlastFurnace, KindSmoker, KindBrewingStand, KindCampfire, KindCrafter, KindHopper:
	default:
		return
	}
	for {
		v := b.ticker.Load()
		if b.ticker.CompareAndSwap(v, (v+2)&^1) {
			return
		}
	}
}

func (b *BlockEntity) Tick(fn func(*BlockEntity) bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v := b.ticker.Load()
	if v&1 != 0 || b.removed.Load() {
		return
	}
	b.advanceUpdateTagGen()
	if fn(b) {
		// Never overwrite a wake that happened while fn held mu.
		if b.ticker.CompareAndSwap(v, v|1) && b.Kind == KindHopper {
			b.hopperSlept = true
		}
	}
}
