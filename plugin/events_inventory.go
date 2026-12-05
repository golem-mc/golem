package plugin

// InventoryOpenEvent fires before a player opens an inventory.
type InventoryOpenEvent struct {
	Cancellable
	Player Player
	View   InventoryView
}

// InventoryCloseEvent fires when a player closes an inventory view.
type InventoryCloseEvent struct {
	Base
	Player Player
	View   InventoryView
}

// InventoryClickEvent fires for every click in an open view, before vanilla applies it.
type InventoryClickEvent struct {
	Cancellable
	Player Player
	View   InventoryView
	// RawSlot numbers the view's slots, the top inventory's first; -999 is outside the window.
	RawSlot   int
	Slot      int
	Inventory Inventory
	Click     ClickType
	// Button is the number key for ClickNumberKey.
	Button int
	// Current is the clicked slot's stack, Cursor the cursor's; both may be changed.
	Current, Cursor ItemStack
}

// ClickType is the kind of a click in a window.
type ClickType uint8

const (
	ClickLeft ClickType = iota
	ClickRight
	ClickShiftLeft
	ClickShiftRight
	ClickMiddle
	ClickNumberKey
	ClickDouble
	ClickDrop
	ClickControlDrop
	ClickSwapOffhand
	ClickCreative
	ClickWindowBorderLeft
	ClickWindowBorderRight
)

// InventoryDragEvent fires when a player ends a drag across several slots, before it writes.
type InventoryDragEvent struct {
	Cancellable
	Player Player
	View   InventoryView
	Slots  map[int]ItemStack
	Cursor ItemStack
	Right  bool
}

// InventoryMoveItemEvent fires when a hopper block pushes or pulls an item between itself and
// another block container.
type InventoryMoveItemEvent struct {
	Cancellable
	Source, Destination Inventory
	// Initiator is the inventory whose holder moves the item.
	Initiator Inventory
	Item      ItemStack
}

// InventoryPickupItemEvent fires when a hopper block picks up an item entity.
type InventoryPickupItemEvent struct {
	Cancellable
	Inventory Inventory
	Item      ItemEntity
}

// PrepareItemCraftEvent fires when a click or drag changes a crafting grid's.
type PrepareItemCraftEvent struct {
	Base
	Player Player
	View   InventoryView
	// Recipe is the matched recipe; nil for an anvil, grindstone or no match.
	Recipe Recipe
	Result ItemStack
	// Cost is the anvil's level cost, and may be changed.
	Cost int
}

// CraftItemEvent fires when a player takes a crafting, smithing, anvil, grindstone.
type CraftItemEvent struct {
	Cancellable
	Player Player
	View   InventoryView
	Recipe Recipe
	Result ItemStack
	// Shift is a shift-click crafting as many as fit.
	Shift bool
}

// PrepareItemEnchantEvent fires when an item goes on an enchanting table; Offers may be changed.
type PrepareItemEnchantEvent struct {
	Cancellable
	Player    Player
	Block     Block
	Item      ItemStack
	Bookshelf int
	Offers    [3]EnchantOffer
}

// EnchantOffer is one of an enchanting table's three offers.
type EnchantOffer struct {
	Enchantment Enchantment
	Level, Cost int
}

// EnchantItemEvent fires when a player enchants an item; the enchantments and cost may be changed.
type EnchantItemEvent struct {
	Cancellable
	Player       Player
	Block        Block
	Item         ItemStack
	Enchantments map[Enchantment]int
	Cost         int
	Button       int
}

// FurnaceExtractEvent fires when a player takes a furnace's output; Experience may be changed.
type FurnaceExtractEvent struct {
	Base
	Player     Player
	Block      Block
	Item       ItemStack
	Experience int
}

// LootGenerateEvent fires when a loot table fills a container.
type LootGenerateEvent struct {
	Cancellable
	Table  Key
	World  World
	Pos    Vec3
	Entity Entity // the looter or the dying entity
	Holder any    // the Container or Entity filled
	Items  []ItemStack
}
