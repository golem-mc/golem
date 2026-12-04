package server

import (
	"fmt"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type windowKind = inventory.Kind

const (
	windowPlayer       = inventory.KindPlayer
	windowChest        = inventory.KindChest
	windowCrafting     = inventory.KindCrafting
	windowFurnace      = inventory.KindFurnace
	windowBlastFurnace = inventory.KindBlastFurnace
	windowSmoker       = inventory.KindSmoker
	windowBrewingStand = inventory.KindBrewingStand
	windowCrafter      = inventory.KindCrafter
	windowEnchant      = inventory.KindEnchant
	windowBarrel       = inventory.KindBarrel
	windowShulker      = inventory.KindShulker
	windowEnderChest   = inventory.KindEnderChest
	windowDispenser    = inventory.KindDispenser
	windowDropper      = inventory.KindDropper
	windowHopper       = inventory.KindHopper
	windowAnvil        = inventory.KindAnvil
	windowDouble       = inventory.KindDoubleChest
	windowJukebox      = inventory.KindJukebox
	windowStonecutter  = inventory.KindStonecutter
	windowSmithing     = inventory.KindSmithing
	windowGrindstone   = inventory.KindGrindstone
	windowBeacon       = inventory.KindBeacon
	windowCartography  = inventory.KindCartography
	windowMerchant     = inventory.KindMerchant
	windowDecoratedPot = inventory.KindDecoratedPot
	windowShelf        = inventory.KindShelf
	windowBookshelf    = inventory.KindChiseledBookshelf
	windowLectern      = inventory.KindLectern
	windowLoom         = inventory.KindLoom
	windowHorse        = inventory.KindHorse
	windowMenu         = inventory.KindMenu
)

type openWindow struct {
	id      int32
	kind    windowKind
	w       *world.World
	x, y, z int32

	second [3]int32

	boat *boatEntity
	cart *minecartEntity

	trader *merchant

	menu *pluginMenu

	virtual bool
	title   *protocol.Text

	mount   *mobEntity
	columns int32

	inventory.Window
}

func (o *openWindow) setSent(slot int32, stack protocol.ItemStack) {
	if o == nil {
		return
	}
	o.SetSent(slot, stack)
}

// Inventory locks guard window state across clicks and disconnects.
type containerSession struct {
	mu     sync.Mutex
	window *openWindow

	click inventory.Session
}

func (c *client) openContainerWindow() *openWindow {
	c.container.mu.Lock()
	defer c.container.mu.Unlock()
	return c.container.window
}

// The window pointer mutex is a leaf below inventory and block entity locks.
func (c *client) setOpenWindow(w *openWindow) {
	c.container.mu.Lock()
	defer c.container.mu.Unlock()
	if c.container.window == nil && w != nil {
		c.srv.openContainerWindows.Add(1)
	} else if c.container.window != nil && w == nil {
		c.srv.openContainerWindows.Add(-1)
	}
	old := c.container.window
	c.container.window = w
	c.srv.viewers.move(c, old, w)
}

const doubleChestHalf = 27

func (o *openWindow) halves() [][3]int32 {
	if o.kind == windowDouble {
		return [][3]int32{{o.x, o.y, o.z}, o.second}
	}
	return [][3]int32{{o.x, o.y, o.z}}
}

func (o *openWindow) shows() bool {
	return o.boat == nil && o.cart == nil && o.menu == nil && o.trader == nil && o.mount == nil && !o.virtual
}

func (o *openWindow) covers(w *world.World, x, y, z int32) bool {
	return o.shows() && o.w == w && slices.Contains(o.halves(), [3]int32{x, y, z})
}

func (o *openWindow) slotBase(x, y, z int32) int32 {
	if o.kind == windowDouble && o.second == [3]int32{x, y, z} {
		return doubleChestHalf
	}
	return 0
}

type windowView struct {
	kind windowKind
	id   int32
	w    *openWindow
	srv  *Server
	be   *world.BlockEntity
	be2  *world.BlockEntity
	boat *boatEntity
	cart *minecartEntity
	menu *pluginMenu

	mount *mobEntity
}

// Lock the right half of a double chest before its left half.
func (v windowView) use(fn func()) {
	switch {
	case v.mount != nil:
		// The mob lock is already held, taken by inventory.
		fn()
	case v.menu != nil:
		v.menu.mu.Lock()
		fn()
		v.menu.mu.Unlock()
	case v.boat != nil:
		v.srv.boatsMu.Lock()
		fn()
		v.srv.boatsMu.Unlock()
	case v.cart != nil:
		v.srv.minecartsMu.Lock()
		fn()
		v.srv.minecartsMu.Unlock()
	case v.be == nil:
		fn()
	case v.be2 == nil:
		v.be.Use(func(*world.BlockEntity) { fn() })
	default:
		v.be.Use(func(*world.BlockEntity) {
			v.be2.Use(func(*world.BlockEntity) { fn() })
		})
	}
}

func (v windowView) useLive(fn func()) bool {
	ran := false
	run := func() {
		ran = true
		fn()
	}
	switch {
	case v.mount != nil:
		if v.srv.mountLive(v.mount) {
			run()
		}
	case v.boat != nil || v.cart != nil || v.menu != nil:
		v.use(run)
	case v.be == nil:
		run()
	case v.be2 == nil:
		v.be.UseLive(func(*world.BlockEntity) { run() })
	default:
		v.be.UseLive(func(*world.BlockEntity) {
			v.be2.UseLive(func(*world.BlockEntity) { run() })
		})
	}
	return ran
}

func (c *client) currentView() windowView {
	w := c.openContainerWindow()
	if w == nil {
		return windowView{kind: windowPlayer}
	}
	view := windowView{kind: w.kind, id: w.id, w: w, srv: c.srv, boat: w.boat, cart: w.cart, menu: w.menu, mount: w.mount}
	if w.kind.EntitySlots() && w.boat == nil && w.cart == nil && w.menu == nil {
		view.be = w.w.BlockEntity(w.x, w.y, w.z)
		if view.be == nil {
			return windowView{kind: windowPlayer}
		}
		if w.kind == windowDouble {
			view.be2 = w.w.BlockEntity(w.second[0], w.second[1], w.second[2])
			if view.be2 == nil {
				return windowView{kind: windowPlayer}
			}
		}
	}
	if w.kind == windowBeacon {
		view.be = w.w.BlockEntity(w.x, w.y, w.z)
	}
	return view
}

func (v windowView) layout() inventory.Layout { return v.kind.Layout() }

func (v windowView) title() protocol.Text {
	for _, be := range []*world.BlockEntity{v.be, v.be2} {
		if be == nil {
			continue
		}
		var name *protocol.Text
		be.Use(func(b *world.BlockEntity) { name = b.CustomName })
		if name != nil {
			return *name
		}
	}
	if v.menu != nil {
		return v.menu.title
	}
	if v.w != nil && v.w.title != nil {
		return *v.w.title
	}
	if v.boat != nil {
		v.srv.boatsMu.Lock()
		tag := v.boat.custom.tag()
		v.srv.boatsMu.Unlock()
		return entityDisplayName(v.srv.scoreboard, v.boat.kind.Name(), v.boat.uuid, customNameText(tag))
	}
	if v.cart != nil {
		v.srv.minecartsMu.Lock()
		stored := v.cart.custom
		v.srv.minecartsMu.Unlock()
		return entityDisplayName(v.srv.scoreboard, v.cart.kind.Name(), v.cart.uuid, customNameText(stored.tag()))
	}
	if v.kind == windowMerchant && v.w != nil && v.w.trader != nil {
		return v.w.trader.title
	}
	if (v.kind == windowBeacon || v.kind == windowEnchant) && v.w != nil {
		if be := v.w.w.BlockEntity(v.w.x, v.w.y, v.w.z); be != nil {
			var name *protocol.Text
			be.Use(func(b *world.BlockEntity) { name = b.CustomName })
			if name != nil {
				return *name
			}
		}
	}
	return protocol.Text{Translate: v.layout().Title}
}

func (v windowView) slots() int32 { return v.clickView(nil).Slots() }

func (v windowView) stack(inv *player.Inventory, slot int32) protocol.ItemStack {
	return v.clickView(inv).Stack(inv, slot)
}

// Callers hold the locks for the slot stores.
func (v windowView) clickView(inv *player.Inventory) inventory.View {
	view := inventory.View{Kind: v.kind, ID: v.id}
	if v.w != nil {
		view = v.w.View(v.kind, v.id)
	}
	if v.menu != nil {
		switch v.kind {
		case windowMenu:
			view.Rows = int32(len(v.menu.slots) / 9)
		case windowLectern:
			view.Menu = v.menu.slots[:1]
			return view
		case windowCrafter:
			view.Grid = v.menu.slots[:inventory.CraftingGridCells]
		}
		view.Entity = menuSlots{v.menu}
		return view
	}
	switch v.kind {
	case windowLectern:
		if inv != nil && v.be != nil && len(v.be.Slots) > 0 {
			view.Menu = []protocol.ItemStack{v.be.Slots[0]}
		}
	case windowCrafter:
		if v.be != nil {
			view.Entity = containerSlots(v.be, v.w.w)
			if grid := v.be.Slots; len(grid) >= inventory.CraftingGridCells {
				view.Grid = grid[:inventory.CraftingGridCells]
			}
		}
	case windowChest, windowFurnace, windowBlastFurnace, windowSmoker,
		windowBrewingStand, windowBarrel, windowShulker,
		windowDispenser, windowDropper, windowHopper:
		if v.be != nil {
			view.Entity = containerSlots(v.be, v.w.w)
		} else if v.boat != nil {
			view.Entity = boatCargo{it: v.boat}
		} else if v.cart != nil {
			view.Entity = cartCargo{it: v.cart}
		}
	case windowDouble:
		if v.be != nil && v.be2 != nil {
			view.Entity = doubleChestSlots(v.be, v.be2, v.w.w)
		}
	case windowEnderChest:
		if inv != nil {
			view.Entity = enderSlots{inv: inv}
		}
	case windowHorse:
		if v.mount != nil {
			view.Columns = v.w.columns
			view.Entity = mountSlots{ent: v.mount}
		}
	}
	return view
}

type enderSlots struct {
	inv *player.Inventory
}

func (e enderSlots) Slot(slot int) protocol.ItemStack {
	if slot >= 0 && slot < player.EnderSlots {
		return e.inv.Ender[slot]
	}
	return protocol.ItemStack{}
}

func (e enderSlots) Put(slot int, stack protocol.ItemStack) {
	if slot >= 0 && slot < player.EnderSlots {
		e.inv.Ender[slot] = stack
		delete(e.inv.EnderStored, slot)
	}
}

type boatCargo struct {
	it *boatEntity
}

func (b boatCargo) Slot(slot int) protocol.ItemStack {
	if slot < 0 || slot >= len(b.it.cargo) {
		return protocol.ItemStack{}
	}
	return b.it.cargo[slot]
}

func (b boatCargo) Put(slot int, stack protocol.ItemStack) {
	if slot < 0 || slot >= len(b.it.cargo) {
		return
	}
	b.it.cargo[slot] = stack
	b.it.cargoVersion++
}

func (b boatCargo) AdjustCount(slot int, delta int32) {
	if slot < 0 || slot >= len(b.it.cargo) {
		return
	}
	b.it.cargo[slot].Count += delta
	b.it.cargoVersion++
}

func (b boatCargo) Peek(slot int) (itemID, count int32) {
	if slot < 0 || slot >= len(b.it.cargo) {
		return 0, 0
	}
	return b.it.cargo[slot].ItemID, b.it.cargo[slot].Count
}

func (b boatCargo) StackPtr(slot int) *protocol.ItemStack {
	if slot < 0 || slot >= len(b.it.cargo) {
		return nil
	}
	return &b.it.cargo[slot]
}

func (b boatCargo) Filled() uint64 { return filledOf(b.it.cargo) }

func (b boatCargo) Stacks() []protocol.ItemStack { return b.it.cargo }

func (b boatCargo) Len() int { return len(b.it.cargo) }

func (b boatCargo) Kind() windowKind { return windowChest }

// The caller holds the cart lock via windowView.use.
type cartCargo struct {
	it *minecartEntity
}

func (b cartCargo) Slot(slot int) protocol.ItemStack {
	if slot < 0 || slot >= len(b.it.cargo.slots) {
		return protocol.ItemStack{}
	}
	return b.it.cargo.slots[slot]
}

func (b cartCargo) Put(slot int, stack protocol.ItemStack) {
	if slot < 0 || slot >= len(b.it.cargo.slots) {
		return
	}
	b.it.cargo.slots[slot] = stack
	b.it.cargo.version++
}

// The caller holds the block entity lock.
type blockEntitySlots struct {
	be   *world.BlockEntity
	w    *world.World
	kind windowKind
}

type chestHalfSlots struct {
	blockEntitySlots
	other *world.BlockEntity
}

func doubleChestSlots(first, second *world.BlockEntity, w *world.World) inventory.Pair[chestHalfSlots] {
	return inventory.Pair[chestHalfSlots]{
		First:  chestHalfSlots{blockEntitySlots: containerSlots(first, w), other: second},
		Second: chestHalfSlots{blockEntitySlots: containerSlots(second, w), other: first},
	}
}

func (b chestHalfSlots) Put(slot int, stack protocol.ItemStack) {
	b.be.Put(slot, stack)
	b.w.TouchContainerPair([3]int32{b.be.X, b.be.Y, b.be.Z}, [3]int32{b.other.X, b.other.Y, b.other.Z})
}

// Outside the entity lock, the loot table must already be unpacked.
func containerSlots(be *world.BlockEntity, w *world.World) blockEntitySlots {
	kind, _ := containerWindow(be.Kind)
	if w != nil && be.LootTable != "" {
		w.UnpackLoot(be)
	}
	return blockEntitySlots{be: be, w: w, kind: kind}
}

func (b blockEntitySlots) Slot(slot int) protocol.ItemStack {
	if slot >= 0 && slot < b.be.Len() {
		return b.be.Slots[slot]
	}
	return protocol.ItemStack{}
}

func (b blockEntitySlots) Filled() uint64 { return b.be.FilledSlots() }

func (b blockEntitySlots) Peek(slot int) (itemID, count int32) {
	if slot >= 0 && slot < len(b.be.Slots) {
		s := &b.be.Slots[slot]
		return s.ItemID, s.Count
	}
	return 0, 0
}

func (b blockEntitySlots) StackPtr(slot int) *protocol.ItemStack {
	if slot >= 0 && slot < len(b.be.Slots) {
		return &b.be.Slots[slot]
	}
	return nil
}

func (b blockEntitySlots) AdjustCount(slot int, delta int32) {
	b.be.AdjustCount(slot, delta)
	if b.w != nil {
		b.w.Touch(b.be.X, b.be.Y, b.be.Z)
	}
}

func (b blockEntitySlots) Put(slot int, stack protocol.ItemStack) {
	b.be.Put(slot, stack)
	if b.w != nil {
		b.w.Touch(b.be.X, b.be.Y, b.be.Z)
	}
}

func (b blockEntitySlots) Stacks() []protocol.ItemStack { return b.be.Slots }

func (b blockEntitySlots) Stored(slot int) bool {
	_, ok := b.be.Stored[slot]
	return ok
}

func (b blockEntitySlots) Len() int { return b.be.Len() }

func (b blockEntitySlots) Kind() windowKind { return b.kind }

func (b blockEntitySlots) SlotDisabled(slot int) bool { return b.be.SlotDisabled(slot) }

func containerWindow(entityKind world.BlockEntityKind) (windowKind, bool) {
	switch entityKind {
	case world.KindChest, world.KindTrappedChest:
		return windowChest, true
	case world.KindFurnace:
		return windowFurnace, true
	case world.KindBlastFurnace:
		return windowBlastFurnace, true
	case world.KindSmoker:
		return windowSmoker, true
	case world.KindBrewingStand:
		return windowBrewingStand, true
	case world.KindCrafter:
		return windowCrafter, true
	case world.KindBarrel:
		return windowBarrel, true
	case world.KindShulkerBox:
		return windowShulker, true
	case world.KindDispenser:
		return windowDispenser, true
	case world.KindDropper:
		return windowDropper, true
	case world.KindHopper:
		return windowHopper, true
	case world.KindJukebox:
		return windowJukebox, true
	case world.KindDecoratedPot:
		return windowDecoratedPot, true
	case world.KindShelf:
		return windowShelf, true
	case world.KindChiseledBookshelf:
		return windowBookshelf, true
	}
	return windowPlayer, false
}

// The caller holds the inventory lock.
func (c *client) sendContainerSlot(inv *player.Inventory, view windowView, slot int32, stack protocol.ItemStack) error {
	view.w.setSent(slot, stack)
	payload := inv.WindowSlot(view.id, slot, stack)
	return c.writePacket(protocol.IDPlayContainerSlot, "set container slot", payload)
}

func (c *client) sendCursorItem(stack protocol.ItemStack) error {
	var b protocol.Buffer
	b.PutSlot(stack)
	return c.writePacket(protocol.IDPlaySetCursorItem, "set cursor item", b.Bytes())
}

func (c *client) openScreen(view windowView) error {
	if view.kind == windowHorse {
		return c.write(protocol.IDPlayMountScreenOpen, "mount screen open", func(b *protocol.Buffer) {
			b.PutVarInt(view.id)
			b.PutVarInt(view.w.columns)
			b.PutI32(view.mount.mob.ID)
		})
	}
	layout := view.layout()
	if view.menu != nil && view.kind == windowMenu {
		layout.Menu = int32(len(view.menu.slots)/9 - 1) // generic_9x1 to generic_9x6
	}
	return c.write(protocol.IDPlayOpenScreen, "open screen", func(b *protocol.Buffer) {
		b.PutVarInt(view.id)
		b.PutVarInt(layout.Menu)
		b.PutText(view.title())
	})
}

// The caller holds the inventory lock.
func (c *client) sendContainerContent(view windowView, inv *player.Inventory) error {
	stacks := make([]protocol.ItemStack, 0, view.slots())
	for slot := int32(0); slot < view.slots(); slot++ {
		stacks = append(stacks, view.stack(inv, slot))
	}
	if view.w != nil {
		view.w.Sent = slices.Clone(stacks)
	}
	payload := inv.WindowContent(view.id, stacks, c.container.click.Carried)
	return c.writePacket(protocol.IDPlayContainerContent, "set container content", payload)
}

func (c *client) resyncWindow(view windowView) error {
	var err error
	view.inventory(c, func(inv *player.Inventory) {
		view.use(func() {
			if err = c.sendContainerContent(view, inv); err != nil {
				return
			}
			err = c.sendWindowData(view)
		})
	})
	return err
}

// The caller holds the inventory and block entity locks.
func (c *client) sendWindowData(view windowView) error {
	switch {
	case view.kind.Cooking():
		if view.be != nil {
			return c.sendFurnaceProgress(view, view.be)
		}
	case view.kind == windowBrewingStand:
		if view.be != nil {
			return c.sendBrewingProgress(view, view.be)
		}
	case view.kind == windowCrafter:
		if view.be != nil {
			return c.sendCrafterProperties(view, view.be)
		}
	case view.kind == windowEnchant:
		if view.w != nil {
			return c.sendEnchantProperties(view, view.w.Props)
		}
	case view.kind == windowBeacon:
		if view.be != nil {
			return c.sendBeaconProperties(view,
				rules.BeaconProps(view.be.BeaconLevels, view.be.BeaconPrimary, view.be.BeaconSecondary), true)
		}
	case view.kind == windowLectern:
		if view.be != nil {
			return c.sendContainerProperty(view, lecternPageProperty, int32(view.be.Page))
		}
	case view.kind == windowAnvil:
		if view.w != nil {
			view.w.SentCost = view.w.Cost
			return c.sendContainerProperty(view, AnvilCostProperty, view.w.Cost)
		}
	case view.kind == windowLoom:
		if view.w != nil {
			view.w.SentLoomSelected = view.w.LoomSelected
			return c.sendContainerProperty(view, LoomSelectedProperty, view.w.LoomSelected)
		}
	case view.kind == windowStonecutter:
		if view.w != nil {
			view.w.SentRecipe = view.w.Recipe
			return c.sendContainerProperty(view, StonecutterSelectedProperty, view.w.Recipe)
		}
	}
	return nil
}

func (c *client) sendClickAnswer(view windowView, slots map[int32]protocol.ItemStack, carried protocol.ItemStack, fullResync bool) error {
	if fullResync {
		return c.resyncWindow(view)
	}
	ordered := make([]int32, 0, len(slots))
	for slot := range slots {
		ordered = append(ordered, slot)
	}
	slices.Sort(ordered)
	var sendErr error
	c.player.Inventory(func(inv *player.Inventory) {
		for _, slot := range ordered {
			if err := c.sendContainerSlot(inv, view, slot, slots[slot]); err != nil {
				sendErr = err
				return
			}
		}
	})
	if sendErr != nil {
		return sendErr
	}
	return c.sendCursorItem(carried)
}

func (c *client) sendContainerChanges(window *openWindow, base int32, slots []protocol.ItemStack) {
	c.player.Inventory(func(inv *player.Inventory) {
		if c.openContainerWindow() != window {
			return
		}
		for i, stack := range slots {
			slot := base + int32(i)
			if slot < 0 || int(slot) >= len(window.Sent) || window.Sent[slot].Equal(stack) {
				continue
			}
			window.setSent(slot, stack)
			c.send(protocol.IDPlayContainerSlot, inv.WindowSlot(window.id, slot, stack))
		}
	})
}

func containerPropertyPayload(windowID, property, value int32) []byte {
	var b protocol.Buffer
	b.PutVarInt(windowID)
	b.PutI16(int16(property))
	b.PutI16(int16(value))
	return b.Bytes()
}

func (c *client) sendContainerProperty(view windowView, property, value int32) error {
	return c.writePacket(protocol.IDPlayContainerProperty, "set container property",
		containerPropertyPayload(view.id, property, value))
}

func (c *client) queueContainerSlot(windowID, slot int32, stack protocol.ItemStack) {
	c.player.Inventory(func(inv *player.Inventory) {
		if window := c.openContainerWindow(); window != nil && window.id == windowID {
			window.setSent(slot, stack)
		}
		c.send(protocol.IDPlayContainerSlot, inv.WindowSlot(windowID, slot, stack))
	})
}

func (c *client) queueContainerProperty(windowID, property, value int32) {
	c.send(protocol.IDPlayContainerProperty, containerPropertyPayload(windowID, property, value))
}

func (c *client) handleBundleItemSelected(r *protocol.Reader) error {
	slot := r.ReadVarInt()
	index := r.ReadVarInt()
	if err := r.Err(); err != nil {
		return c.decodeFailure("bundle_item_selected", err)
	}
	view := c.currentView()
	if slot < 0 || slot >= view.slots() {
		return nil
	}
	view.inventory(c, func(inv *player.Inventory) {
		entries := int32(len(view.stack(inv, slot).BundleContents()))
		c.container.click.SelectBundle(slot, index, entries)
	})
	return nil
}

const armorSlots = 4

func (c *client) handleClickContainer(r *protocol.Reader) error {
	windowID := r.ReadVarInt()
	clientState := r.ReadVarInt()
	slot := r.ReadI16()
	button := r.ReadI8()
	mode := r.ReadVarInt()
	claimCount := r.ReadVarInt()
	if claimCount < 0 || claimCount > protocol.ClickClaimLimit {
		return c.decodeFailure("container_click",
			fmt.Errorf("click container claims %d changed slots, at most %d", claimCount, protocol.ClickClaimLimit))
	}
	claims := make([]inventory.SlotClaim, 0, claimCount)
	for range claimCount {
		claimed := int32(r.ReadI16())
		claim, comparable := r.ReadHashedSlot()
		claims = append(claims, inventory.SlotClaim{Slot: claimed, Claim: claim, Comparable: comparable})
	}
	_, _ = r.ReadHashedSlot() // the cursor, which the server is the authority on
	if err := r.Err(); err != nil {
		return c.decodeFailure("container_click", err)
	}

	view := c.currentView()
	if windowID != view.id {
		c.log.Debug("ignoring click on a closed window", "window", windowID)
		return nil
	}

	if c.player.GameMode() == protocol.GameModeSpectator || c.player.Vitals().Dead {
		c.log.Debug("refusing a click from a spectator or a dead player", "window", windowID)
		return c.resyncWindow(view)
	}

	var fullResync bool
	c.player.Inventory(func(inv *player.Inventory) {
		if clientState != inv.StateID(windowID) {
			fullResync = true
		}
	})

	// A plugin sees the click before it runs; a cancelled one is answered with
	// the whole window and the cursor, as a refused one is.
	// vanilla: AbstractContainerMenu.sendAllDataToRemote
	if mode != protocol.ClickModeDrag && (c.pluginClick(view, int32(slot), button, mode) || c.pluginTrade(view, int32(slot), mode)) {
		return c.resyncWindow(view)
	}

	if mode == protocol.ClickModeDrag {
		return c.handleDrag(view, int32(slot), int32(button), fullResync)
	}

	// Lock order: inventory, block entity.
	// Read game mode before the inventory callback takes the player lock.
	creative := c.player.GameMode() == protocol.GameModeCreative
	xpLevel := int32(c.player.Vitals().ExperienceLevel)
	outcome := inventory.Outcome{}
	var known, refused, resultValid bool
	var armorBefore [armorSlots]protocol.ItemStack
	var armorAfter [armorSlots]protocol.ItemStack
	view.inventory(c, func(inv *player.Inventory) {
		copy(armorBefore[:], inv.Slots[player.ArmorSlot:])
		defer func() { copy(armorAfter[:], inv.Slots[player.ArmorSlot:]) }()
		refused = !view.useLive(func() {
			known = c.container.click.Click(view.clickView(inv), inv,
				mode, int32(button), int32(slot), creative, xpLevel, &outcome)
		})
		if refused {
			return
		}
		outcome.Carried = c.container.click.Carried
		if view.w != nil && view.w.SlotsChanged(view.kind, inv, &outcome, creative) {
			c.recomputeEnchantOffers(view)
		}
		if outcome.MerchantUpdated && view.w != nil {
			resultValid = !view.w.Menu[inventory.MerchantResultSlot].Empty()
		}
	})
	if refused {
		return c.closeWindowForPlugins()
	}
	outcome.Announce = append(outcome.Announce, c.pluginPrepare(view, outcome.Announce)...)
	for i := range armorSlots {
		c.armorChanged(player.ArmorSlot+i, armorBefore[i], armorAfter[i])
	}
	for _, sound := range outcome.BundleSounds {
		volume, pitch := float32(1), float32(1)
		if sound != registry.SoundItemBundleInsertFail {
			volume, pitch = 0.8, float32(0.8+c.srv.soundRng.Float64()*0.4)
		}
		pos := c.player.Position()
		c.srv.broadcastSoundIDExcept(c.theWorld(), c, sound, protocol.SoundCategoryPlayer,
			pos.X, pos.Y, pos.Z, volume, pitch)
	}
	if !known {
		c.log.Debug("ignoring click mode", "mode", mode)
	}

	var slots map[int32]protocol.ItemStack
	if !fullResync {
		view.inventory(c, func(inv *player.Inventory) {
			view.use(func() {
				slots = inventory.Corrections(claims, outcome.Announce, view.slots(),
					func(slot int32) protocol.ItemStack { return view.stack(inv, slot) })
			})
		})
	}

	if view.kind == windowAnvil && outcome.AnvilTaken {
		if creative {
			if err := c.anvilEventAt(view, protocol.WorldEventAnvilUse); err != nil {
				return err
			}
		} else if err := c.damageAnvilAt(view); err != nil {
			return err
		}
	}
	var takeSound registry.Sound
	if outcome.StonecutterTaken {
		takeSound = registry.SoundUiStonecutterTakeResult
	}
	if outcome.LoomTaken {
		takeSound = registry.SoundUiLoomTakeResult
	}
	if outcome.SmithingTaken {
		if err := c.smithingTakeEvent(view); err != nil {
			return err
		}
	}
	if outcome.GrindstoneTaken && view.kind == windowGrindstone {
		if err := c.grindstoneEventAt(view); err != nil {
			return err
		}
	}
	if outcome.CartographyTaken {
		takeSound = registry.SoundUiCartographyTableTakeResult
	}

	if traded := outcome.MerchantTraded; len(traded) > 0 {
		for range traded {
			c.villagerTradeAdvancements()
		}
		c.awardStat(player.Custom(registry.CustomStatTradedWithVillager), int32(len(traded)))
		if view.w != nil && view.w.trader != nil {
			trader := view.w.trader
			if trader.tradeUpdated != nil {
				trader.tradeUpdated(true)
			}
			var offers []inventory.Offer
			c.player.Inventory(func(*player.Inventory) {
				for _, o := range traded {
					trader.xp += o.XP
				}
				offers = slices.Clone(trader.offers)
			})
			if trader.persist != nil {
				trader.persist(offers, traded)
			}
		}
	}
	if outcome.MerchantUpdated && view.w != nil && view.w.trader != nil && view.w.trader.tradeUpdated != nil {
		view.w.trader.tradeUpdated(resultValid)
	}
	if len(outcome.Recipes) > 0 {
		c.recipeCraftedAdvancements(outcome.Recipes)
		var names []string
		for _, craft := range outcome.Recipes {
			if _, ok := registry.RecipeDisplayIDOfName(craft.ID); ok && !slices.Contains(names, craft.ID) {
				names = append(names, craft.ID)
			}
		}
		if len(names) > 0 {
			c.GiveRecipes(names)
		}
	}
	if len(outcome.BrewedPotions) > 0 {
		c.brewedPotionAdvancements(outcome.BrewedPotions)
	}

	if fullResync {
		c.log.Debug("resynchronizing a desynchronized window", "window", windowID,
			"clientState", clientState)
	}
	if err := c.sendClickAnswer(view, slots, outcome.Carried, fullResync); err != nil {
		return err
	}
	if outcome.Visible {
		c.broadcastEquipment()
	}
	for i, stack := range outcome.Dropped {
		if slices.Contains(outcome.Thrown, i) {
			c.throwFromHand(stack, nil)
		} else {
			c.throwItem(stack)
		}
	}
	for _, stack := range outcome.Crafted {
		c.awardItemStat(registry.StatTypeCrafted, stack.ItemID, stack.Count)
	}
	if view.kind == windowAnvil {
		if err := c.sendAnvilCost(view); err != nil {
			return err
		}
		if outcome.AnvilTaken {
			if !creative {
				c.player.UpdateVitals(func(v *player.Vitals) {
					rules.GiveExperienceLevels(v, -int(outcome.AnvilCost))
				})
				if err := c.sendExperience(); err != nil {
					return err
				}
			}
		}
	}
	if view.kind == windowEnchant &&
		(slices.Contains(outcome.Announce, 0) || slices.Contains(outcome.Announce, 1)) {
		if err := c.updateEnchantOffers(view); err != nil {
			return err
		}
	}
	if view.kind == windowLoom {
		if err := c.sendLoomSelected(view); err != nil {
			return err
		}
	}
	if view.kind == windowStonecutter {
		if err := c.sendStonecutterSelected(view); err != nil {
			return err
		}
	}
	if view.kind == windowSmithing {
		if err := c.sendSmithingError(view); err != nil {
			return err
		}
	}

	for _, entitySlot := range outcome.EntitySlots {
		c.srv.broadcastEntitySlot(view, entitySlot, c)
	}
	if outcome.ResultTaken && view.kind.Cooking() && view.be != nil {
		pos := c.player.Position()
		if crafts := c.srv.payFurnaceSmelts(view.be, c.theWorld(), pos.X, pos.Y, pos.Z, c.pluginFurnaceExtract(view)); len(crafts) > 0 {
			names := make([]string, len(crafts))
			for i, craft := range crafts {
				names[i] = craft.ID
			}
			c.GiveRecipes(names)
			c.recipeCraftedAdvancements(crafts)
		}
	}
	if view.kind == windowGrindstone && outcome.GrindstoneTaken && view.w != nil && !view.w.virtual {
		total := rules.GrindstoneAward(outcome.GrindstoneWorth, c.srv.levelRng.Float64())
		c.srv.spawnOrbs(view.w.w, float64(view.w.x)+0.5, float64(view.w.y)+0.5,
			float64(view.w.z)+0.5, total)
	}
	if takeSound != registry.SoundNone {
		c.tableTakeSound(view, takeSound)
	}
	return nil
}

func (c *client) handleDrag(view windowView, slot, button int32, fullResync bool) error {
	switch {
	case slot == -999 && (button == 0 || button == 4 || button == 8):
		creative := c.player.GameMode() == protocol.GameModeCreative
		c.player.Inventory(func(inv *player.Inventory) {
			c.container.click.BeginDrag(button, creative)
		})
		if fullResync {
			return c.resyncWindow(view)
		}
		return nil

	case slot == -999 && (button == 2 || button == 6 || button == 10):
		if c.pluginDrag(view) {
			c.player.Inventory(func(*player.Inventory) { c.container.click.CancelDrag() })
			return c.resyncWindow(view)
		}
		outcome := inventory.Outcome{}
		// Read both accessors before the callback takes the player lock.
		creative := c.player.GameMode() == protocol.GameModeCreative
		xpLevel := int32(c.player.Vitals().ExperienceLevel)
		var slots map[int32]protocol.ItemStack
		if !fullResync {
			slots = make(map[int32]protocol.ItemStack)
		}
		var ended, refused bool
		var armorBefore, armorAfter [armorSlots]protocol.ItemStack
		view.inventory(c, func(inv *player.Inventory) {
			copy(armorBefore[:], inv.Slots[player.ArmorSlot:])
			defer func() { copy(armorAfter[:], inv.Slots[player.ArmorSlot:]) }()
			refused = !view.useLive(func() {
				ended = c.container.click.EndDrag(view.clickView(inv), inv, creative, xpLevel, &outcome)
			})
			if refused {
				return
			}
			outcome.Carried = c.container.click.Carried
			if ended {
				if view.w != nil && view.w.SlotsChanged(view.kind, inv, &outcome, creative) {
					c.recomputeEnchantOffers(view)
				}
				if !fullResync {
					for _, announced := range outcome.Announce {
						if announced >= 0 && announced < view.slots() {
							slots[announced] = view.stack(inv, announced)
						}
					}
				}
			}
		})
		if refused {
			return c.closeWindowForPlugins()
		}
		if ended {
			for _, changed := range c.pluginPrepare(view, outcome.Announce) {
				if !fullResync {
					view.inventory(c, func(inv *player.Inventory) {
						view.use(func() { slots[changed] = view.stack(inv, changed) })
					})
				}
			}
		}
		for i := range armorSlots {
			c.armorChanged(player.ArmorSlot+i, armorBefore[i], armorAfter[i])
		}
		if !ended {
			if fullResync {
				return c.resyncWindow(view)
			}
			return nil
		}

		if err := c.sendClickAnswer(view, slots, outcome.Carried, fullResync); err != nil {
			return err
		}
		if view.kind == windowAnvil {
			if err := c.sendAnvilCost(view); err != nil {
				return err
			}
		}
		if view.kind == windowLoom {
			if err := c.sendLoomSelected(view); err != nil {
				return err
			}
		}
		if view.kind == windowStonecutter {
			if err := c.sendStonecutterSelected(view); err != nil {
				return err
			}
		}
		if view.kind == windowSmithing {
			if err := c.sendSmithingError(view); err != nil {
				return err
			}
		}
		if outcome.Visible {
			c.broadcastEquipment()
		}
		if view.kind == windowEnchant &&
			(slices.Contains(outcome.Announce, 0) || slices.Contains(outcome.Announce, 1)) {
			if err := c.updateEnchantOffers(view); err != nil {
				return err
			}
		}
		for _, entitySlot := range outcome.EntitySlots {
			c.srv.broadcastEntitySlot(view, entitySlot, c)
		}
		return nil

	default:
		if button == 1 || button == 5 || button == 9 {
			view.inventory(c, func(inv *player.Inventory) {
				c.container.click.MarkDrag(view.clickView(inv), inv, slot)
			})
		}
		if fullResync {
			return c.resyncWindow(view)
		}
		return nil
	}
}

func (c *client) unpackLootFor(w *world.World, bes ...*world.BlockEntity) {
	pending := false
	for _, be := range bes {
		if be != nil {
			be.Use(func(b *world.BlockEntity) { pending = pending || b.LootTable != "" })
		}
	}
	if !pending {
		return
	}
	fill := c.srv.lootFillFor(c.lootOpener())
	for _, be := range bes {
		if be == nil {
			continue
		}
		be.Use(func(b *world.BlockEntity) {
			table := b.LootTable
			w.UnpackLootWith(b, fill)
			if b.LootTable == "" {
				c.generatedLootAdvancements(table)
			}
		})
	}
}

func (c *client) openContainer(kind windowKind, x, y, z int32) error {
	if err := c.closeCurrentWindow(false); err != nil {
		return err
	}

	window := &openWindow{kind: kind, w: c.theWorld(), x: x, y: y, z: z}
	if kind == windowChest {
		if first, second, ok := window.w.ChestPair(x, y, z); ok {
			window.kind = windowDouble
			window.x, window.y, window.z = first[0], first[1], first[2]
			window.second = second
		}
	}
	c.player.Inventory(func(*player.Inventory) {
		window.id = c.container.click.OpenWindow()
	})
	view := windowView{kind: window.kind, id: window.id, w: window}
	if window.kind.EntitySlots() {
		halves := window.halves()
		view.be = ensureContainerEntity(window.w, halves[0])
		if view.be == nil {
			return nil
		}
		if len(halves) > 1 {
			if view.be2 = ensureContainerEntity(window.w, halves[1]); view.be2 == nil {
				return nil
			}
		}
	}
	if window.kind == windowBeacon {
		if ensureContainerEntity(window.w, [3]int32{window.x, window.y, window.z}) == nil {
			return nil
		}
	}
	if (window.kind.EntitySlots() || window.kind == windowBeacon) && c.player.GameMode() != protocol.GameModeSpectator {
		hand := c.heldItem(protocol.HandMain)
		locked := false
		gated := []*world.BlockEntity{view.be, view.be2}
		if window.kind == windowBeacon {
			gated = []*world.BlockEntity{window.w.BlockEntity(window.x, window.y, window.z)}
		}
		for _, be := range gated {
			if be == nil {
				continue
			}
			be.Use(func(b *world.BlockEntity) {
				if !b.UnlockedBy(hand) {
					locked = true
				}
			})
		}
		if locked {
			return c.containerLocked(window, view.title())
		}
	}
	if c.pluginOpen(view) {
		return nil
	}
	c.unpackLootFor(window.w, view.be, view.be2)
	c.setOpenWindow(window)

	if window.kind.HasLid() && c.player.GameMode() != protocol.GameModeSpectator {
		if err := c.containerOpenSound(window); err != nil {
			return err
		}
	}

	if err := c.openScreen(view); err != nil {
		return err
	}
	var err error
	view.inventory(c, func(inv *player.Inventory) {
		view.use(func() { err = c.sendContainerContent(view, inv) })
	})
	if err != nil {
		return err
	}
	if view.kind.Cooking() {
		view.be.Use(func(b *world.BlockEntity) {
			err = c.sendFurnaceProgress(view, b)
		})
		if err != nil {
			return err
		}
	}
	if view.kind == windowBrewingStand {
		view.be.Use(func(b *world.BlockEntity) {
			err = c.sendBrewingProgress(view, b)
		})
		if err != nil {
			return err
		}
	}
	if view.kind == windowCrafter {
		view.inventory(c, func(*player.Inventory) {
			view.be.Use(func(b *world.BlockEntity) {
				err = c.sendCrafterProperties(view, b)
			})
		})
		if err != nil {
			return err
		}
	}
	if view.kind == windowEnchant {
		start := inventory.EnchantStartProps(c.xpSeed.Load())
		view.w.Props = start
		if err := c.sendEnchantProperties(view, start); err != nil {
			return err
		}
	}
	if view.kind == windowBeacon {
		c.player.Inventory(func(*player.Inventory) {
			err = c.sendBeaconProperties(view, beaconPropsAt(view), true)
		})
		if err != nil {
			return err
		}
	}
	if view.kind == windowLectern {
		view.be.Use(func(b *world.BlockEntity) {
			err = c.sendContainerProperty(view, lecternPageProperty, int32(b.Page))
		})
		if err != nil {
			return err
		}
	}
	if view.kind == windowAnvil {
		if err := c.sendContainerProperty(view, AnvilCostProperty, 0); err != nil {
			return err
		}
	}
	if view.kind == windowLoom {
		if err := c.sendContainerProperty(view, LoomSelectedProperty, 0); err != nil {
			return err
		}
	}
	if view.kind == windowStonecutter {
		if err := c.sendContainerProperty(view, StonecutterSelectedProperty, 0); err != nil {
			return err
		}
	}
	if view.kind == windowSmithing {
		if err := c.sendContainerProperty(view, SmithingRecipeErrorProperty, 0); err != nil {
			return err
		}
	}
	if view.kind.HasLid() && c.player.GameMode() != protocol.GameModeSpectator {
		for _, h := range window.halves() {
			c.srv.containerLidOpened(window.w, h[0], h[1], h[2])
			c.containerEvent(rules.GameEventContainerOpen, window.w, h, 1)
		}
	}
	return nil
}

func (c *client) openBoatCargo(it *boatEntity) error {
	opener := c.lootOpener()
	c.srv.boatsMu.Lock()
	table := c.srv.unpackBoatLoot(it, opener)
	c.srv.boatsMu.Unlock()
	c.generatedLootAdvancements(table)
	err := c.openVehicleCargo(&openWindow{kind: windowChest, w: it.w, boat: it})
	if err == nil {
		c.postVehicleContainerEvent(rules.GameEventContainerOpen, &openWindow{w: it.w, boat: it})
	}
	return c.angerPiglinsOnVehicleOpen(err)
}

func (c *client) openCartCargo(it *minecartEntity) error {
	opener := c.lootOpener()
	c.srv.minecartsMu.Lock()
	table := c.srv.unpackVehicleLoot(it.w, it.cart.X, it.cart.Y, it.cart.Z, &it.cargo, opener)
	c.srv.minecartsMu.Unlock()
	c.generatedLootAdvancements(table)
	err := c.openVehicleCargo(&openWindow{kind: it.windowKind(), w: it.w, cart: it})
	if it.kind == registry.EntityTypeHopperMinecart {
		return err
	}
	if err == nil {
		c.postVehicleContainerEvent(rules.GameEventContainerOpen, &openWindow{w: it.w, cart: it})
	}
	return c.angerPiglinsOnVehicleOpen(err)
}

func (c *client) postVehicleContainerEvent(ev rules.GameEvent, window *openWindow) {
	if c.player.GameMode() == protocol.GameModeSpectator {
		return
	}
	var x, y, z float64
	switch {
	case window.boat != nil:
		c.srv.boatsMu.Lock()
		x, y, z = window.boat.boat.X, window.boat.boat.Y, window.boat.boat.Z
		c.srv.boatsMu.Unlock()
	case window.cart != nil && window.cart.kind != registry.EntityTypeHopperMinecart:
		c.srv.minecartsMu.Lock()
		x, y, z = window.cart.cart.X, window.cart.cart.Y, window.cart.cart.Z
		c.srv.minecartsMu.Unlock()
	default:
		return
	}
	c.srv.gameEvent(window.w, ev, x, y, z, c.gameEventContext(0))
}

func (c *client) angerPiglinsOnVehicleOpen(err error) error {
	if err == nil {
		c.angerNearbyPiglins(true)
	}
	return err
}

func (c *client) angerPiglinsOnChestVehicleBreak(w *world.World) {
	if w.BoolRule(world.RuleEntityDrops) {
		c.angerNearbyPiglins(true)
	}
}

// Release the cargo lock before closing a window that may lock another vehicle.
func (c *client) openVehicleCargo(window *openWindow) error {
	if err := c.closeCurrentWindow(false); err != nil {
		return err
	}
	c.player.Inventory(func(*player.Inventory) {
		window.id = c.container.click.OpenWindow()
	})
	c.setOpenWindow(window)

	view := windowView{kind: window.kind, id: window.id, w: window, srv: c.srv, boat: window.boat, cart: window.cart, menu: window.menu, mount: window.mount}
	if err := c.openScreen(view); err != nil {
		return err
	}
	var err error
	view.inventory(c, func(inv *player.Inventory) {
		view.use(func() { err = c.sendContainerContent(view, inv) })
	})
	return err
}

func ensureContainerEntity(w *world.World, pos [3]int32) *world.BlockEntity {
	kind, ok := containerEntityKindOf(registry.BlockOf(w.BlockAt(pos[0], pos[1], pos[2])))
	if !ok {
		return nil
	}
	return w.EnsureBlockEntity(pos[0], pos[1], pos[2], kind)
}

func (c *client) sendFurnaceProgress(view windowView, b *world.BlockEntity) error {
	properties := [][2]int32{
		{protocol.FurnacePropertyFuelLeft, b.LitRemaining},
		{protocol.FurnacePropertyFuelTotal, b.LitTotal},
		{protocol.FurnacePropertyProgress, b.CookingSpent},
		{protocol.FurnacePropertyProgressTotal, b.CookingTotal},
	}
	for _, p := range properties {
		if err := c.sendContainerProperty(view, p[0], p[1]); err != nil {
			return err
		}
	}
	return nil
}

func (c *client) sendBrewingProgress(view windowView, b *world.BlockEntity) error {
	properties := [][2]int32{
		{protocol.BrewingPropertyBrewTime, int32(b.BrewTime)},
		{protocol.BrewingPropertyFuel, int32(b.Fuel)},
		{protocol.BrewingPropertyBrewTotal, int32(b.BrewTotal)},
		{protocol.BrewingPropertyFuelTotal, int32(b.FuelTotal)},
	}
	for _, p := range properties {
		if err := c.sendContainerProperty(view, p[0], p[1]); err != nil {
			return err
		}
	}
	return nil
}

// The caller holds the inventory and block entity locks.
func (c *client) sendCrafterProperties(view windowView, b *world.BlockEntity) error {
	for property, value := range crafterProperties(view.w, b) {
		view.w.SentCrafter[property] = value
		if err := c.sendContainerProperty(view, int32(property), value); err != nil {
			return err
		}
	}
	return nil
}

func crafterProperties(window *openWindow, b *world.BlockEntity) [protocol.CrafterPropertyTriggered + 1]int32 {
	var props [protocol.CrafterPropertyTriggered + 1]int32
	for slot := range inventory.CraftingGridCells {
		if b.SlotDisabled(slot) {
			props[protocol.CrafterPropertySlots+slot] = 1
		}
	}
	if registry.StateBool(window.w.BlockAt(window.x, window.y, window.z), registry.PropTriggered) {
		props[protocol.CrafterPropertyTriggered] = 1
	}
	return props
}

func (c *client) syncCrafterProperties(window *openWindow) {
	be := window.w.BlockEntity(window.x, window.y, window.z)
	if be == nil {
		return
	}
	var props [protocol.CrafterPropertyTriggered + 1]int32
	be.Use(func(b *world.BlockEntity) { props = crafterProperties(window, b) })
	c.player.Inventory(func(*player.Inventory) {
		if c.openContainerWindow() != window {
			return
		}
		for property, value := range props {
			if window.SentCrafter[property] == value {
				continue
			}
			window.SentCrafter[property] = value
			c.send(protocol.IDPlayContainerProperty, containerPropertyPayload(window.id, int32(property), value))
		}
	})
}

const AnvilCostProperty = 0

func (c *client) sendAnvilCost(view windowView) error {
	if view.kind != windowAnvil || view.w == nil {
		return nil
	}
	cost, moved := view.w.AnvilCostMoved()
	if !moved {
		return nil
	}
	return c.sendContainerProperty(view, AnvilCostProperty, cost)
}

func (c *client) damageAnvilAt(view windowView) error {
	win := view.w
	if win.virtual {
		return nil
	}
	if !rules.AnvilWears(c.srv.levelRng.Float64()) {
		return c.anvilEventAt(view, protocol.WorldEventAnvilUse)
	}
	next, gone := registry.DamageAnvilState(win.w.BlockAt(win.x, win.y, win.z))
	if gone {
		change := world.BlockChange{X: win.x, Y: win.y, Z: win.z, State: airBlockState}
		old := win.w.BlockAt(win.x, win.y, win.z)
		if win.w.SetBlock(win.x, win.y, win.z, airBlockState) {
			c.srv.tellBlockChanges(win.w, []world.BlockChange{change})
			c.srv.updateNeighborShapes(win.w, win.x, win.y, win.z)
			c.srv.blockChanged(win.w, win.x, win.y, win.z, old)
		}
		return c.anvilEventAt(view, protocol.WorldEventAnvilBroken)
	}
	if next != win.w.BlockAt(win.x, win.y, win.z) {
		c.srv.writeBlock(win.w, win.x, win.y, win.z, next, nil, writeNeighborShapes)
	}
	return c.anvilEventAt(view, protocol.WorldEventAnvilUse)
}

func (c *client) anvilEventAt(view windowView, event int32) error {
	if view.w.virtual {
		return nil
	}
	payload := worldEvent(event, view.w.x, view.w.y, view.w.z, 0)
	c.sendIn(view.w.w, protocol.IDPlayWorldEvent, payload)
	c.srv.broadcastNearExcept(view.w.w, c, float64(view.w.x), float64(view.w.y), float64(view.w.z), levelEventRange,
		protocol.IDPlayWorldEvent, payload)
	return nil
}

func (c *client) handleRenameItem(r *protocol.Reader) error {
	name := r.ReadString(32767)
	if err := r.Err(); err != nil {
		return c.decodeFailure("rename_item", err)
	}
	view := c.currentView()
	if view.kind != windowAnvil || view.w == nil {
		return nil
	}
	validated, ok := rules.AnvilValidateName(name)
	if !ok || validated == view.w.Rename {
		return nil
	}
	creative := c.player.GameMode() == protocol.GameModeCreative
	var payload []byte
	c.player.Inventory(func(inv *player.Inventory) {
		view.w.SetRename(validated, creative)
		payload = inv.WindowSlot(view.id, inventory.AnvilResultSlot, view.w.Menu[2])
	})
	if payload == nil {
		return nil
	}
	if c.pluginPrepare(view, []int32{inventory.AnvilResultSlot}) != nil {
		c.player.Inventory(func(inv *player.Inventory) {
			payload = inv.WindowSlot(view.id, inventory.AnvilResultSlot, view.w.Menu[2])
		})
	}
	if err := c.writePacket(protocol.IDPlayContainerSlot, "set container slot", payload); err != nil {
		return err
	}
	return c.sendAnvilCost(view)
}

func (c *client) closeCurrentWindow(tellClient bool) error {
	return c.closeWindows(tellClient, false, false)
}

func (c *client) closeWindowForPlugins() error {
	c.pluginClose()
	return c.closeCurrentWindow(true)
}

func (c *client) closeWindows(tellClient, own, drop bool) error {
	window := c.openContainerWindow()
	if window == nil && !own {
		return nil
	}
	if window != nil && window.menu != nil && window.menu.mirror != nil {
		c.srv.syncMenuMirror(window.menu)
	}
	view := inventory.View{Kind: inventory.KindPlayer}
	if window != nil {
		view = inventory.View{Kind: window.kind, Grid: window.Grid[:], Menu: window.Menu[:]}
	}
	var back inventory.Handback
	var closeError error
	var trader *merchant
	defer func() {
		if trader != nil && trader.release != nil {
			trader.release()
		}
	}()
	c.player.Inventory(func(inv *player.Inventory) {
		if window != nil {
			c.setOpenWindow(nil)
			inv.ForgetState(window.id)
			trader = window.trader
		}
		c.container.click.ClearBundleSelection()
		back = c.container.click.Close(view, inv, own, drop)
		if window != nil && tellClient {
			var b protocol.Buffer
			b.PutVarInt(window.id)
			if err := c.writePacket(protocol.IDPlayCloseContainer, "close container", b.Bytes()); err != nil {
				closeError = err
				return
			}
		}
		if !drop {
			if window == nil {
				if back.Changed() {
					closeError = c.sendWindowZero(inv)
				}
			} else {
				for _, slot := range back.Slots {
					if err := c.sendContainerSlot(inv, windowView{kind: windowPlayer}, int32(slot), inv.Slots[slot]); err != nil {
						closeError = err
						break
					}
				}
			}
		}
	})
	// Throw items and broadcast with no lock held.
	for _, stack := range back.Dropped {
		c.throwItem(stack)
	}
	if back.Visible {
		c.broadcastEquipment()
	}
	if window != nil && window.kind.HasLid() && window.boat == nil && window.cart == nil &&
		c.player.GameMode() != protocol.GameModeSpectator {
		for _, h := range window.halves() {
			c.srv.containerLidClosed(window.w, h[0], h[1], h[2])
			c.containerEvent(rules.GameEventContainerClose, window.w, h, 0)
		}
	}
	if window != nil && (window.boat != nil || window.cart != nil) {
		c.postVehicleContainerEvent(rules.GameEventContainerClose, window)
	}
	return closeError
}

func (c *client) sendWindowZero(inv *player.Inventory) error {
	return c.writePacket(protocol.IDPlayContainerContent, "set container content", inv.ContainerContent())
}

func (c *client) handleCloseContainer(r *protocol.Reader) error {
	r.ReadVarInt() // the window ID
	if err := r.Err(); err != nil {
		return c.decodeFailure("container_close", err)
	}
	c.pluginClose()
	return c.closeWindows(false, c.openContainerWindow() == nil, false)
}

func (c *client) handleContainerSlotStateChanged(r *protocol.Reader) error {
	slot := r.ReadVarInt()
	windowID := r.ReadVarInt()
	state := r.ReadBool()
	if r.Err() != nil {
		return nil
	}
	if c.player.GameMode() == protocol.GameModeSpectator {
		return nil
	}
	view := c.currentView()
	if view.kind != windowCrafter || view.id != windowID || view.be == nil ||
		slot < 0 || int(slot) >= inventory.CraftingGridCells {
		return nil
	}
	changed := false
	view.be.Use(func(b *world.BlockEntity) {
		if changed = b.SetCrafterSlotState(int(slot), state); changed {
			c.theWorld().Touch(b.X, b.Y, b.Z)
		}
	})
	if !changed {
		return nil
	}
	c.syncCrafterProperties(view.w)
	return nil
}

func (c *client) tickOpenWindow() {
	window := c.openContainerWindow()
	if window == nil {
		return
	}
	if window.menu != nil && window.menu.mirror != nil {
		c.srv.syncMenuMirror(window.menu)
	}
	if c.containerStillOpen(window) {
		if window.kind == windowCrafter {
			c.syncCrafterProperties(window)
		}
		return
	}
	if err := c.closeWindowForPlugins(); err != nil {
		c.log.Debug("closing a window whose container is gone failed", "error", err)
	}
}

// Replacing a block entity with the same kind keeps its window open, unlike vanilla.
func (c *client) containerStillOpen(window *openWindow) bool {
	if window.virtual {
		return true
	}
	if window.menu != nil {
		return window.menu.mirror == nil || window.menu.mirror.live()
	}
	if window.boat != nil {
		s := c.srv
		s.boatsMu.Lock()
		it := window.boat
		valid := !it.boat.Dead && slices.Contains(s.boats, it)
		minX, minY, minZ, maxX, maxY, maxZ := it.boat.Box()
		w := it.w
		s.boatsMu.Unlock()
		if !valid || w != c.theWorld() {
			return false
		}
		pos := c.player.Position()
		return rules.WithinEntityInteractionRangeBuffered(c.entityRange(),
			rules.ContainerRangeExtra, pos.X,
			pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z,
			minX, minY, minZ, maxX, maxY, maxZ)
	}
	if window.cart != nil {
		s := c.srv
		s.minecartsMu.Lock()
		it := window.cart
		valid := !it.cart.Dead && slices.Contains(s.minecarts, it)
		minX, minY, minZ, maxX, maxY, maxZ := it.cart.Box()
		w := it.w
		s.minecartsMu.Unlock()
		if !valid || w != c.theWorld() {
			return false
		}
		pos := c.player.Position()
		return rules.WithinEntityInteractionRangeBuffered(c.entityRange(),
			rules.ContainerRangeExtra, pos.X,
			pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z,
			minX, minY, minZ, maxX, maxY, maxZ)
	}
	if window.mount != nil {
		return c.mountStillOpen(window)
	}
	if window.trader != nil {
		if window.trader.stillValid == nil {
			return true
		}
		pos := c.player.Position()
		return window.trader.stillValid(c.theWorld(), c.entityRange(), pos.X,
			pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z)
	}
	pos := c.player.Position()
	eye := c.dims(c.player.Appearance().Pose).EyeHeight
	rng := c.blockRange()
	block := registry.BlockOf(window.w.BlockAt(window.x, window.y, window.z))
	kind, opens := containerBlockKind(block)
	if !opens {
		return false
	}
	if window.kind == windowDouble && kind != windowChest {
		return false
	}
	if window.kind != windowDouble && kind != window.kind {
		return false
	}
	if window.kind == windowLectern && !lecternHasBookAt(window.w, window.x, window.y, window.z) {
		return false
	}
	switch window.kind {
	case windowChest, windowFurnace, windowBlastFurnace, windowSmoker,
		windowBrewingStand, windowCrafter, windowBarrel, windowShulker,
		windowDispenser, windowDropper, windowHopper, windowLectern:
		if window.w.BlockEntity(window.x, window.y, window.z) == nil {
			return false
		}
	case windowDouble:
		sx, sy, sz := window.second[0], window.second[1], window.second[2]
		second := window.w.BlockAt(sx, sy, sz)
		if registry.BlockOf(second) != block || registry.StateValue(second, registry.PropType) == "single" ||
			window.w.BlockEntity(window.x, window.y, window.z) == nil ||
			window.w.BlockEntity(sx, sy, sz) == nil {
			return false
		}
		if !rules.WithinContainerRange(rng, pos.X, pos.Y+eye, pos.Z, float64(sx), float64(sy), float64(sz)) {
			return false
		}
	}
	return rules.WithinContainerRange(rng,
		pos.X, pos.Y+eye, pos.Z, float64(window.x), float64(window.y), float64(window.z))
}

func (s *Server) closeContainersAt(w *world.World, x, y, z int32) {
	s.containerViewers(w, x, y, z, nil, func(c *client) {
		if err := c.closeWindowForPlugins(); err != nil {
			c.log.Debug("closing the window of a broken container failed", "error", err)
		}
	})
}

func (s *Server) containerViewers(w *world.World, x, y, z int32, except *client, fn func(*client)) {
	if s.openContainerWindows.Load() == 0 {
		return
	}

	var buf [8]containerViewer
	candidates := s.viewers.at(buf[:0], w, x, y, z)
	for _, v := range s.validContainerViewers(candidates, except) {
		fn(v.c)
	}
}

func (s *Server) containerOpenerCount(w *world.World, x, y, z int32) int {
	openers := s.golemOpen.at(w, x, y, z)
	s.containerViewers(w, x, y, z, nil, func(c *client) {
		if c.player.GameMode() != protocol.GameModeSpectator {
			openers++
		}
	})
	return openers
}

func openersAmong(clients []*client, w *world.World, x, y, z int32) int {
	openers := 0
	for _, c := range clients {
		if window := c.openContainerWindow(); window != nil && window.covers(w, x, y, z) &&
			c.player.GameMode() != protocol.GameModeSpectator {
			openers++
		}
	}
	return openers
}

// Read viewers before taking mobsMu to preserve the s.mu ordering.
type chestWatch struct {
	w       *world.World
	clients []*client
}

func (c *chestWatch) open(x, y, z int32) bool { return openersAmong(c.clients, c.w, x, y, z) > 0 }

func (s *Server) broadcastEntitySlot(view windowView, entitySlot int32, except *client) {
	if view.menu != nil {
		s.syncMenuViewers(view.menu)
		return
	}
	if view.cart != nil {
		s.syncCartViewers(view.cart)
		return
	}
	if view.boat != nil {
		s.syncBoatViewers(view.boat)
		return
	}
	if view.mount != nil {
		s.broadcastMountSlot(view.mount, entitySlot, except)
		return
	}
	if view.w == nil || view.be == nil {
		return
	}
	be, local := view.be, entitySlot
	if view.be2 != nil && entitySlot >= doubleChestHalf {
		be, local = view.be2, entitySlot-doubleChestHalf
	}
	var stack protocol.ItemStack
	be.Use(func(b *world.BlockEntity) {
		if local >= 0 && local < int32(b.Len()) {
			stack = b.Slots[local]
		}
	})
	s.containerViewers(view.w.w, be.X, be.Y, be.Z, except, func(c *client) {
		window := c.openContainerWindow()
		if window == nil {
			return
		}
		c.queueContainerSlot(window.id, window.slotBase(be.X, be.Y, be.Z)+local, stack)
	})
}

const playerWindowID = 0

func playerWindowSlotOf(inv *player.Inventory, invSlot int) []byte {
	return inv.WindowSlot(playerWindowID, int32(invSlot), inv.Slots[invSlot])
}

// The taker hears this after the click's writes. Vanilla sends it before the slot updates.
func (c *client) tableTakeSound(view windowView, sound registry.Sound) {
	if view.w.virtual {
		return
	}
	x, y, z := float64(view.w.x)+0.5, float64(view.w.y)+0.5, float64(view.w.z)+0.5
	payload := soundEffectIDAt(sound, protocol.SoundCategoryBlock, x, y, z, 1.0, 1.0)
	c.srv.broadcastNearExcept(view.w.w, c, x, y, z, soundRange(1.0), protocol.IDPlaySoundEffect, payload)
	c.sendIn(view.w.w, protocol.IDPlaySoundEffect, payload)
}

func (c *client) sendWindowSelection(view windowView, property int32, selected int32, moved bool) error {
	if !moved {
		return nil
	}
	return c.sendContainerProperty(view, property, selected)
}
