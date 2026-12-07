package world

const CrafterAnimationTicks = 6

func (b *BlockEntity) CrafterStartAnimation() {
	b.Wake()
	b.CraftingTicks = CrafterAnimationTicks
}

func (b *BlockEntity) CrafterTick() (done bool) {
	if b.CraftingTicks <= 0 {
		return false
	}
	b.CraftingTicks--
	return b.CraftingTicks == 0
}
