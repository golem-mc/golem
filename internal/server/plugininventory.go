package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

// Each store takes its own locks and tells the viewers.
type invSlots interface {
	size() int
	get(i int) protocol.ItemStack
	// each visits slots in order under one hold of the store's lock until fn returns false.
	each(fn func(i int, s *protocol.ItemStack) bool)
	set(i int, s protocol.ItemStack)
}

type pluginInv struct {
	kind    plugin.InventoryType
	slots   invSlots
	holder  any
	viewers func() []plugin.Player
	storage int
}

func (i *pluginInv) room() int {
	if i.storage > 0 {
		return i.storage
	}
	return i.Size()
}

func (i *pluginInv) Type() plugin.InventoryType { return i.kind }
func (i *pluginInv) Size() int                  { return i.slots.size() }
func (i *pluginInv) Holder() any                { return i.holder }

func (i *pluginInv) Viewers() []plugin.Player {
	if i.viewers == nil {
		return nil
	}
	return i.viewers()
}

func (i *pluginInv) Item(slot int) plugin.ItemStack {
	if slot < 0 || slot >= i.Size() {
		return plugin.ItemStack{}
	}
	return pluginStack(i.slots.get(slot))
}

func (i *pluginInv) SetItem(slot int, s plugin.ItemStack) {
	st, ok := pluginProtocolStack(s)
	if ok && slot >= 0 && slot < i.Size() {
		i.slots.set(slot, st)
	}
}

func (i *pluginInv) Contents() []plugin.ItemStack {
	out := make([]plugin.ItemStack, i.Size())
	i.slots.each(func(n int, s *protocol.ItemStack) bool {
		if n < len(out) {
			out[n] = pluginStack(*s)
		}
		return n+1 < len(out)
	})
	return out
}

func (i *pluginInv) SetContents(stacks []plugin.ItemStack) {
	for n := range i.Size() {
		if n < len(stacks) {
			i.SetItem(n, stacks[n])
		} else {
			i.slots.set(n, protocol.ItemStack{})
		}
	}
}

func (i *pluginInv) Add(stacks ...plugin.ItemStack) []plugin.ItemStack {
	var left []plugin.ItemStack
	for _, s := range stacks {
		if s.Empty() {
			continue
		}
		st, ok := pluginProtoCounted(s)
		if !ok {
			left = append(left, s)
			continue
		}
		limit := registry.StackMaxStackSize(st)
		for n := 0; n < i.room() && st.Count > 0; n++ {
			cur := i.slots.get(n)
			if cur.Empty() || !cur.Same(st) || cur.Count >= limit {
				continue
			}
			moved := min(limit-cur.Count, st.Count)
			cur.Count += moved
			st.Count -= moved
			i.slots.set(n, cur)
		}
		for n := 0; n < i.room() && st.Count > 0; n++ {
			if !i.slots.get(n).Empty() {
				continue
			}
			put := st
			put.Count = min(limit, st.Count)
			st.Count -= put.Count
			i.slots.set(n, put)
		}
		if st.Count > 0 {
			rest := s
			rest.Count = int(st.Count)
			left = append(left, rest)
		}
	}
	return left
}

func (i *pluginInv) Remove(stacks ...plugin.ItemStack) []plugin.ItemStack {
	var missing []plugin.ItemStack
	for _, s := range stacks {
		st, ok := pluginProtoCounted(s)
		if !ok {
			missing = append(missing, s)
			continue
		}
		need := st.Count
		for n := 0; n < i.Size() && need > 0; n++ {
			cur := i.slots.get(n)
			if cur.Empty() || !cur.Same(st) {
				continue
			}
			taken := min(cur.Count, need)
			cur.Count -= taken
			need -= taken
			if cur.Count <= 0 {
				cur = protocol.ItemStack{}
			}
			i.slots.set(n, cur)
		}
		if need > 0 {
			rest := s
			rest.Count = int(need)
			missing = append(missing, rest)
		}
	}
	return missing
}

func pluginProtoCounted(s plugin.ItemStack) (protocol.ItemStack, bool) {
	count := s.Count
	s.Count = min(s.Count, 1)
	st, ok := pluginProtocolStack(s)
	if ok && !st.Empty() {
		st.Count = int32(count)
	}
	return st, ok && !st.Empty()
}

func (i *pluginInv) Count(item registry.Item) int {
	total := 0
	i.slots.each(func(_ int, cur *protocol.ItemStack) bool {
		if !cur.Empty() && cur.ItemID == int32(item) {
			total += int(cur.Count)
		}
		return true
	})
	return total
}

func (i *pluginInv) First(s plugin.ItemStack) int {
	st, ok := pluginProtocolStack(s)
	if !ok || st.Empty() {
		return -1
	}
	found := -1
	i.slots.each(func(n int, cur *protocol.ItemStack) bool {
		if !cur.Empty() && cur.Same(st) {
			found = n
		}
		return found < 0
	})
	return found
}

func (i *pluginInv) FirstEmpty() int {
	room, found := i.room(), -1
	i.slots.each(func(n int, cur *protocol.ItemStack) bool {
		if n >= room {
			return false
		}
		if cur.Empty() {
			found = n
		}
		return found < 0
	})
	return found
}

func (i *pluginInv) Clear() {
	for n := range i.Size() {
		if !i.slots.get(n).Empty() {
			i.slots.set(n, protocol.ItemStack{})
		}
	}
}

type playerSlots struct {
	c     *client
	base  command.ItemSlot
	count int
}

func (s playerSlots) size() int { return s.count }
func (s playerSlots) get(i int) protocol.ItemStack {
	stack, _ := s.c.ItemIn(s.base + command.ItemSlot(i))
	return stack
}
func (s playerSlots) each(fn func(int, *protocol.ItemStack) bool) {
	s.c.player.ReadInventory(func(inv *player.Inventory) {
		for i := range s.count {
			if !fn(i, &inv.Ender[i]) {
				return
			}
		}
	})
}
func (s playerSlots) set(i int, st protocol.ItemStack) { s.c.SetItemIn(s.base+command.ItemSlot(i), st) }

func (p pluginPlayer) viewerList() func() []plugin.Player {
	return func() []plugin.Player {
		if p.IsValid() {
			return []plugin.Player{p}
		}
		return nil
	}
}

type pluginPlayerInv struct {
	*pluginInv
	pluginPlayerEquipment
	p pluginPlayer
}

func (p pluginPlayer) Inventory() plugin.PlayerInventory {
	return pluginPlayerInv{&pluginInv{kind: plugin.InvPlayer, slots: invseeSlots{p.c},
		holder: p, viewers: p.viewerList(), storage: 36}, pluginPlayerEquipment{p.c}, p}
}

func (p pluginPlayer) EnderChest() plugin.Inventory {
	return &pluginInv{kind: plugin.InvEnderChest, slots: playerSlots{c: p.c, base: command.ItemSlotEnder, count: player.EnderSlots},
		holder: p, viewers: p.viewerList()}
}

func (i pluginPlayerInv) HeldSlot() int {
	var selected int32
	i.p.c.player.Inventory(func(inv *player.Inventory) { selected = inv.Selected })
	return int(selected)
}

func (i pluginPlayerInv) SetHeldSlot(slot int) {
	if slot < 0 || slot >= player.HotbarSlots {
		return
	}
	c := i.p.c
	c.player.Inventory(func(inv *player.Inventory) { inv.Selected = int32(slot) })
	_ = c.sendHeldItem()
	c.broadcastEquipment()
}

type pluginPlayerEquipment struct{ c *client }

func (p pluginPlayer) Equipment() plugin.Equipment { return pluginPlayerEquipment{p.c} }

func (e pluginPlayerEquipment) Get(s plugin.EquipmentSlot) plugin.ItemStack {
	if int(s) >= len(equipmentSlots) {
		return plugin.ItemStack{}
	}
	stack, _ := e.c.ItemIn(equipmentSlots[s])
	return pluginStack(stack)
}

func (e pluginPlayerEquipment) Set(s plugin.EquipmentSlot, item plugin.ItemStack) {
	if st, ok := pluginProtocolStack(item); ok && int(s) < len(equipmentSlots) {
		e.c.SetItemIn(equipmentSlots[s], st)
	}
}
func (pluginPlayerEquipment) DropChance(plugin.EquipmentSlot) float32     { return 0 }
func (pluginPlayerEquipment) SetDropChance(plugin.EquipmentSlot, float32) {}

func (p pluginPlayer) Cursor() plugin.ItemStack {
	stack, _ := p.c.ItemIn(command.ItemSlotCursor)
	return pluginStack(stack)
}

func (p pluginPlayer) SetCursor(s plugin.ItemStack) {
	if st, ok := pluginProtocolStack(s); ok {
		p.c.SetItemIn(command.ItemSlotCursor, st)
	}
}

type blockSlots struct{ b pluginBlockEntity }

func (s blockSlots) size() int {
	return pluginBlockEntityRead(s.b, func(e *world.BlockEntity) int { return e.Len() })
}

func (s blockSlots) get(i int) protocol.ItemStack {
	return pluginBlockEntityRead(s.b, func(e *world.BlockEntity) protocol.ItemStack {
		return containerSlots(e, s.b.world.dim.w).Slot(i)
	})
}

func (s blockSlots) each(fn func(int, *protocol.ItemStack) bool) {
	pluginBlockEntityRead(s.b, func(e *world.BlockEntity) struct{} {
		slots := containerSlots(e, s.b.world.dim.w)
		for i := range e.Len() {
			st := slots.Slot(i)
			if !fn(i, &st) {
				break
			}
		}
		return struct{}{}
	})
}

func (s blockSlots) set(i int, st protocol.ItemStack) {
	w := s.b.world.dim.w
	if !s.b.mutate(func(e *world.BlockEntity) { containerSlots(e, w).Put(i, st) }) {
		return
	}
	x, y, z := s.b.entity.X, s.b.entity.Y, s.b.entity.Z
	// Menu packets take connection locks, so they go after the entity's is released.
	s.b.world.srv.containerViewers(w, x, y, z, nil, func(c *client) {
		if window := c.openContainerWindow(); window != nil {
			c.queueContainerSlot(window.id, window.slotBase(x, y, z)+int32(i), st)
		}
	})
}

var containerInventoryTypes = map[world.BlockEntityKind]plugin.InventoryType{
	world.KindChest: plugin.InvChest, world.KindTrappedChest: plugin.InvChest, world.KindBarrel: plugin.InvBarrel,
	world.KindShulkerBox: plugin.InvShulkerBox, world.KindHopper: plugin.InvHopper,
	world.KindDispenser: plugin.InvDispenser, world.KindDropper: plugin.InvDropper,
	world.KindCrafter: plugin.InvCrafter, world.KindBrewingStand: plugin.InvBrewing,
	world.KindFurnace: plugin.InvFurnace, world.KindBlastFurnace: plugin.InvBlastFurnace, world.KindSmoker: plugin.InvSmoker,
}

func (b pluginContainer) Inventory() plugin.Inventory {
	return &pluginInv{
		kind:   containerInventoryTypes[b.entity.Kind],
		slots:  blockSlots{b.pluginBlockEntity},
		holder: pluginBlockEntityHandle(b.world, b.entity),
		viewers: func() (out []plugin.Player) {
			e := b.entity
			b.world.srv.containerViewers(b.world.dim.w, e.X, e.Y, e.Z, nil, func(c *client) {
				out = append(out, pluginPlayer{host: b.world.srv.pluginAdapter, c: c})
			})
			return out
		},
	}
}
