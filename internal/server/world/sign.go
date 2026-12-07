package world

import (
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func SignEntityKind(b registry.Block) (BlockEntityKind, bool) {
	if !b.InTag(registry.TagIDAllSigns) {
		return KindNone, false
	}
	if b.InTag(registry.TagIDAllHangingSigns) {
		return KindHangingSign, true
	}
	return KindSign, true
}

func IsSignKind(kind BlockEntityKind) bool {
	return kind == KindSign || kind == KindHangingSign
}

func SignWaxedFailSound(kind BlockEntityKind) registry.Sound {
	if kind == KindHangingSign {
		return registry.SoundBlockHangingSignWaxedInteractFail
	}
	return registry.SoundBlockSignWaxedInteractFail
}

func (b *BlockEntity) signSide(front bool) *SignText {
	if front {
		return &b.SignFront
	}
	return &b.SignBack
}

func (b *BlockEntity) SignUse(clicker uuid.UUID, front bool) (waxed, other, editable bool) {
	return b.Waxed, b.Editor != uuid.Nil && b.Editor != clicker, b.signSide(front).Editable()
}

func (b *BlockEntity) SignClicks(front bool) (allowed bool, events [4]nbt.Compound) {
	return b.AllowOpFeatures, b.signSide(front).ClickEvents()
}

func (b *BlockEntity) WriteSign(editor uuid.UUID, front bool, lines [4]string) bool {
	if b.Waxed || b.Editor != editor {
		return false
	}
	b.signSide(front).SetMessages(lines)
	b.Editor = uuid.Nil
	return true
}

func (b *BlockEntity) SignEditor() uuid.UUID {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Editor
}

func (b *BlockEntity) ReleaseSignEditor(editor uuid.UUID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.Editor == editor {
		b.Editor = uuid.Nil
	}
}

func (b *BlockEntity) ApplySignItem(held registry.Item, dyeColour string, clicker uuid.UUID, front bool) (sound registry.Sound, wax, ok bool) {
	if b.Waxed || (b.Editor != uuid.Nil && b.Editor != clicker) {
		return registry.SoundNone, false, false
	}
	text := b.signSide(front)
	switch {
	case dyeColour != "":
		if !text.HasMessage() || text.Color == dyeColour {
			return registry.SoundNone, false, false
		}
		text.Color = dyeColour
		return registry.SoundItemDyeUse, false, true
	case held == registry.ItemGlowInkSac:
		if !text.HasMessage() || text.Glowing {
			return registry.SoundNone, false, false
		}
		text.Glowing = true
		return registry.SoundItemGlowInkSacUse, false, true
	case held == registry.ItemInkSac:
		if !text.HasMessage() || !text.Glowing {
			return registry.SoundNone, false, false
		}
		text.Glowing = false
		return registry.SoundItemInkSacUse, false, true
	case held == registry.ItemHoneycomb:
		b.Waxed = true
		return registry.SoundNone, true, true
	}
	return registry.SoundNone, false, false
}
