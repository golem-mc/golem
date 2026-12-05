package server

import (
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/internal/server/player"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/plugin"
)

// mu guards slots and nests inside a player's inventory lock.
type pluginMenu struct {
	mu    sync.Mutex
	kind  windowKind // windowMenu for a chest, else the container kind whose layout it takes
	slots []protocol.ItemStack
	title protocol.Text
	inv   *pluginInv

	mirror *menuMirror
}

// The caller holds the menu lock through windowView.use.
type menuSlots struct{ m *pluginMenu }

func (s menuSlots) Slot(i int) protocol.ItemStack {
	if i < 0 || i >= len(s.m.slots) {
		return protocol.ItemStack{}
	}
	return s.m.slots[i]
}

func (s menuSlots) Put(i int, st protocol.ItemStack) {
	if i >= 0 && i < len(s.m.slots) {
		s.m.slots[i] = st
	}
}

func (s menuSlots) SlotDisabled(i int) bool {
	return s.m.mirror != nil && i >= len(s.m.mirror.last)
}

type menuInvSlots struct {
	s *Server
	m *pluginMenu
}

func (a menuInvSlots) size() int { return len(a.m.slots) }

func (a menuInvSlots) get(i int) protocol.ItemStack {
	a.m.mu.Lock()
	defer a.m.mu.Unlock()
	return menuSlots{a.m}.Slot(i)
}

func (a menuInvSlots) each(fn func(int, *protocol.ItemStack) bool) {
	a.m.mu.Lock()
	defer a.m.mu.Unlock()
	for i := range a.m.slots {
		st := menuSlots{a.m}.Slot(i)
		if !fn(i, &st) {
			return
		}
	}
}

func (a menuInvSlots) set(i int, st protocol.ItemStack) {
	a.m.mu.Lock()
	menuSlots{a.m}.Put(i, st)
	a.m.mu.Unlock()
	a.s.syncMenuViewers(a.m)
}

var stationKinds = map[plugin.InventoryType]windowKind{
	plugin.InvCrafting: windowCrafting, plugin.InvAnvil: windowAnvil, plugin.InvGrindstone: windowGrindstone,
	plugin.InvLoom: windowLoom, plugin.InvSmithing: windowSmithing, plugin.InvStonecutter: windowStonecutter,
	plugin.InvCartography: windowCartography, plugin.InvEnchanting: windowEnchant, plugin.InvBeacon: windowBeacon,
	plugin.InvMerchant: windowMerchant,
}

type stationSlots struct {
	kind  windowKind
	title protocol.Text
}

func (s stationSlots) size() int                { return int(s.kind.Layout().InvBase) }
func (stationSlots) get(int) protocol.ItemStack { return protocol.ItemStack{} }
func (s stationSlots) each(fn func(int, *protocol.ItemStack) bool) {
	var empty protocol.ItemStack
	for i := range s.size() {
		if !fn(i, &empty) {
			return
		}
	}
}
func (stationSlots) set(int, protocol.ItemStack) {}

var containerMenuKinds = map[plugin.InventoryType]struct {
	kind  windowKind
	slots int
}{
	plugin.InvHopper: {windowHopper, 5}, plugin.InvDispenser: {windowDispenser, 9}, plugin.InvDropper: {windowDropper, 9},
	plugin.InvBarrel: {windowBarrel, 27}, plugin.InvShulkerBox: {windowShulker, 27},
	plugin.InvFurnace: {windowFurnace, 3}, plugin.InvBlastFurnace: {windowBlastFurnace, 3}, plugin.InvSmoker: {windowSmoker, 3},
	plugin.InvBrewing: {windowBrewingStand, 5}, plugin.InvCrafter: {windowCrafter, 9}, plugin.InvLectern: {windowLectern, 1},
}

func (h *pluginHost) CreateInventory(kind plugin.InventoryType, rows int, title plugin.Text, holder any) plugin.Inventory {
	if wk, ok := stationKinds[kind]; ok {
		return &pluginInv{kind: kind, slots: stationSlots{kind: wk, title: pluginProtocolText(title)}, holder: holder}
	}
	if ck, ok := containerMenuKinds[kind]; ok {
		inv := h.newMenu(make([]protocol.ItemStack, ck.slots), pluginProtocolText(title), holder, nil)
		inv.kind = kind
		inv.slots.(menuInvSlots).m.kind = ck.kind
		return inv
	}
	if kind != plugin.InvChest || rows < 1 || rows > 6 {
		return nil
	}
	return h.newMenu(make([]protocol.ItemStack, 9*rows), pluginProtocolText(title), holder, nil)
}

func (h *pluginHost) newMenu(slots []protocol.ItemStack, title protocol.Text, holder any, mirror *menuMirror) *pluginInv {
	m := &pluginMenu{kind: windowMenu, slots: slots, title: title, mirror: mirror}
	m.inv = &pluginInv{kind: plugin.InvChest, slots: menuInvSlots{h.srv, m}, holder: holder,
		viewers: func() (out []plugin.Player) {
			h.srv.menuViewers(m, func(c *client) { out = append(out, pluginPlayer{host: h, c: c}) })
			return out
		}}
	return m.inv
}

type menuMirror struct {
	// Read and write src with the menu lock released.
	src  invSlots
	live func() bool
	last []protocol.ItemStack
}

type invseeSlots struct{ c *client }

var invseeExtra = [...]command.ItemSlot{command.ItemSlotFeet, command.ItemSlotLegs, command.ItemSlotChest, command.ItemSlotHead, command.ItemSlotOffHand}

func (s invseeSlots) size() int { return 36 + len(invseeExtra) }

func (s invseeSlots) slot(i int) command.ItemSlot {
	if i < 36 {
		return command.ItemSlot(i)
	}
	return invseeExtra[i-36]
}

func (s invseeSlots) get(i int) protocol.ItemStack {
	stack, _ := s.c.ItemIn(s.slot(i))
	return stack
}
func (s invseeSlots) each(fn func(int, *protocol.ItemStack) bool) {
	s.c.player.ReadInventory(func(inv *player.Inventory) {
		for i := range s.size() {
			slot := s.slot(i)
			kind, index := itemSlotKind(slot)
			if !fn(i, &inv.Slots[itemWindowSlot(kind, index, inv)]) {
				return
			}
		}
	})
}
func (s invseeSlots) set(i int, st protocol.ItemStack) { s.c.SetItemIn(s.slot(i), st) }

func (s *Server) syncMenuMirror(m *pluginMenu) {
	mir := m.mirror
	n := mir.src.size()
	m.mu.Lock()
	cur := slices.Clone(m.slots[:n])
	last := slices.Clone(mir.last)
	m.mu.Unlock()
	pulled := false
	for i := range n {
		if !cur[i].Equal(last[i]) {
			mir.src.set(i, cur[i])
			last[i] = cur[i]
			continue
		}
		if live := mir.src.get(i); !live.Equal(last[i]) {
			cur[i], last[i], pulled = live, live, true
		}
	}
	m.mu.Lock()
	for i := range n {
		if pulled && m.slots[i].Equal(mir.last[i]) {
			m.slots[i] = cur[i]
		}
	}
	mir.last = last
	m.mu.Unlock()
	if pulled {
		s.syncMenuViewers(m)
	}
}

func (s *Server) menuViewers(m *pluginMenu, fn func(*client)) {
	s.mu.RLock()
	clients := slices.Collect(func(yield func(*client) bool) {
		for _, c := range s.clients {
			if !yield(c) {
				return
			}
		}
	})
	s.mu.RUnlock()
	for _, c := range clients {
		if w := c.openContainerWindow(); w != nil && w.menu == m {
			fn(c)
		}
	}
}

// syncMenuViewers runs after the menu lock is released.
func (s *Server) syncMenuViewers(m *pluginMenu) {
	m.mu.Lock()
	slots := slices.Clone(m.slots)
	m.mu.Unlock()
	s.menuViewers(m, func(c *client) { c.sendContainerChanges(c.openContainerWindow(), 0, slots) })
}

func (p pluginPlayer) OpenInventory(inv plugin.Inventory) plugin.InventoryView {
	var pi *pluginInv
	switch v := inv.(type) {
	case *pluginInv:
		pi = v
	case pluginPlayerInv:
		pi = v.pluginInv
	}
	if pi == nil {
		return nil
	}
	c := p.c
	switch slots := pi.slots.(type) {
	case menuInvSlots:
		return p.openWindow(&openWindow{kind: slots.m.kind, w: c.theWorld(), menu: slots.m})
	case stationSlots:
		window := &openWindow{kind: slots.kind, w: c.theWorld(), virtual: true, title: &slots.title}
		if slots.kind == windowEnchant {
			window.Props = inventory.EnchantStartProps(c.xpSeed.Load())
		}
		return p.openWindow(window)
	case invseeSlots:
		return p.openMirror(slots.c, slots, protocol.Text{Text: slots.c.player.Name}, plugin.InvPlayer)
	case playerSlots:
		return p.openMirror(slots.c, slots, protocol.Text{Translate: "container.enderchest"}, plugin.InvEnderChest)
	}
	return nil
}

func (p pluginPlayer) openMirror(owner *client, src invSlots, title protocol.Text, kind plugin.InventoryType) plugin.InventoryView {
	h := p.host
	live := func() bool { return !owner.leaving.Load() && h.srv.clientByUUID(owner.profile.UUID) == owner }
	if !live() {
		return nil
	}
	size := src.size()
	slots := make([]protocol.ItemStack, (size+8)/9*9)
	last := make([]protocol.ItemStack, size)
	for i := range size {
		slots[i] = src.get(i)
		last[i] = slots[i]
	}
	menu := h.newMenu(slots, title, pluginPlayer{host: h, c: owner}, &menuMirror{src: src, live: live, last: last})
	menu.kind = kind
	return p.openWindow(&openWindow{kind: windowMenu, w: p.c.theWorld(), menu: menu.slots.(menuInvSlots).m})
}

func (p pluginPlayer) openWindow(window *openWindow) plugin.InventoryView {
	c := p.c
	view := windowView{kind: window.kind, w: window, srv: c.srv, menu: window.menu}
	if c.pluginOpen(view) {
		return nil
	}
	c.pluginClose()
	if c.openVehicleCargo(window) != nil {
		return nil
	}
	return c.pluginViewOf(windowView{id: window.id})
}
