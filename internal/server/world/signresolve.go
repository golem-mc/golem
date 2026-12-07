package world

import (
	"maps"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

type SignResolver interface {
	ResolveSignLine(x, y, z int32, line nbt.Tag) nbt.Tag
}

// Set before sharing the world because readers take no lock.
func (w *World) SetSignResolver(resolver SignResolver) { w.signResolver = resolver }

// No world or entity lock may be held.
func (w *World) ResolveSignTag(x, y, z int32, tag nbt.Compound) nbt.Compound {
	if w.signResolver == nil || !nbt.BoolField(tag, "allow_op_features") {
		return tag
	}
	out := maps.Clone(tag)
	for _, side := range []string{"front_text", "back_text"} {
		data, ok := nbt.Get[nbt.Compound](tag, side)
		if !ok {
			continue
		}
		text := decodeSignText(data)
		text.filtered = nil
		for i, raw := range text.raw {
			if raw != nil {
				text.raw[i] = w.signResolver.ResolveSignLine(x, y, z, raw)
				text.Messages[i], _ = signLiteral(text.raw[i])
			}
		}
		out[side] = text.encode()
	}
	return out
}

type BookResolver interface {
	ResolveLecternBook(x, y, z int32, book protocol.ItemStack) protocol.ItemStack
}

// Set before sharing the world because readers take no lock.
func (w *World) SetBookResolver(resolver BookResolver) { w.bookResolver = resolver }

// No world or entity lock may be held.
func (w *World) ResolveLecternBook(x, y, z int32) {
	be := w.BlockEntity(x, y, z)
	if be == nil || be.Kind != KindLectern || w.bookResolver == nil {
		return
	}
	var book protocol.ItemStack
	be.Use(func(b *BlockEntity) { book = b.Slots[0] })
	if wb, ok := book.WrittenBookOf(); !ok || wb.Resolved {
		return
	}
	resolved := w.bookResolver.ResolveLecternBook(x, y, z, book)
	be.UseLive(func(b *BlockEntity) {
		b.Put(0, resolved)
		w.touchEntity(b, false)
	})
}

// The caller holds mu.
func (w *World) queueLecternBooks(c *Chunk) {
	if w.bookResolver == nil {
		return
	}
	for _, be := range c.blockEntities() {
		if be.Kind != KindLectern {
			continue
		}
		if book, ok := be.Slots[0].WrittenBookOf(); ok && !book.Resolved {
			w.pendingBooks = append(w.pendingBooks, posKey{be.X, be.Y, be.Z})
			w.pendingBookCount.Add(1)
		}
	}
}

func (w *World) ResolvePendingLecternBooks() {
	if w.pendingBookCount.Load() == 0 {
		return
	}
	w.mu.Lock()
	pending := w.pendingBooks
	w.pendingBooks = nil
	w.pendingBookCount.Store(0)
	w.mu.Unlock()
	for _, p := range pending {
		w.ResolveLecternBook(p[0], p[1], p[2])
	}
}
