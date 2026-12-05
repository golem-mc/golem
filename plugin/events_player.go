package plugin

import "net"

// PlayerPreLoginEvent fires once a connecting player's identity is known, on the connection's goroutine: the place for slow checks.
type PlayerPreLoginEvent struct {
	Base
	Profile Profile
	Address net.Addr
	// Deny refuses the login with Reason when set.
	Deny   bool
	Reason Text
}

// PlayerLoginEvent fires on the tick goroutine as the player is let in, after the ban.
type PlayerLoginEvent struct {
	Base
	Player  Player
	Address net.Addr
	// Hostname is the server address from the client's handshake, as sent (host and port).
	Hostname string
	Result   LoginResult
	// Reason is the disconnect message for a result other than Allowed.
	Reason Text
}

// LoginResult is whether a login is let in.
type LoginResult uint8

const (
	LoginAllowed LoginResult = iota
	LoginFull
	LoginBanned
	LoginWhitelist
	LoginOther
)

// PlayerConfigureEvent fires while a player is in the configuration phase.
type PlayerConfigureEvent struct {
	Base
	Player Player
}

// PlayerJoinEvent fires once the player is in the world and has their chunks.
type PlayerJoinEvent struct {
	Base
	Player  Player
	Message *Text
}

// PlayerQuitEvent fires as a player leaves, before they are saved.
type PlayerQuitEvent struct {
	Base
	Player  Player
	Message *Text
}

// PlayerKickEvent fires before a player is kicked.
type PlayerKickEvent struct {
	Cancellable
	Player  Player
	Reason  Text
	Message *Text
}

// PlayerChatEvent fires for a chat message, before it is sent.
type PlayerChatEvent struct {
	Cancellable
	Player     Player
	Message    string
	Recipients []Player
	// Format renders the line each recipient sees; nil for vanilla's chat type.
	Format func(sender Player, message Text, viewer Player) Text
}

// PlayerCommandEvent fires for a command a player typed, before it is parsed.
type PlayerCommandEvent struct {
	Cancellable
	Player  Player
	Command string
}

// PlayerCommandSendEvent fires when a player is sent the command tree.
type PlayerCommandSendEvent struct {
	Base
	Player Player
	Hide   []string
}

// PlayerMoveEvent fires when a player's position or rotation changes.
type PlayerMoveEvent struct {
	Cancellable
	Player   Player
	From, To Location
}

// EntityTeleportEvent fires before an entity or player teleports; To may be changed.
type EntityTeleportEvent struct {
	Cancellable
	Entity   Entity
	From, To Location
	Cause    TeleportCause
}

// PlayerChangedWorldEvent fires after a player moves to another world.
type PlayerChangedWorldEvent struct {
	Base
	Player Player
	From   World
}

// EntityPortalEvent fires before an entity uses a portal; To may be changed.
type EntityPortalEvent struct {
	Cancellable
	Entity   Entity
	From, To Location
	Cause    TeleportCause
	// SearchRadius and CreationRadius are in blocks; they apply to nether portals.
	SearchRadius, CreationRadius int
	CanCreatePortal              bool
}

// PlayerRespawnEvent fires as a player respawns; Location may be changed.
type PlayerRespawnEvent struct {
	Base
	Player   Player
	Location Location
	// Bed and Anchor say which respawn point was used, if any.
	Bed, Anchor bool
}

// PlayerInteractEvent fires when a player clicks: a block or the air, with either hand.
type PlayerInteractEvent struct {
	Cancellable
	Player Player
	Action InteractAction
	Hand   Hand
	Item   ItemStack
	// Block and Face are the clicked block's; nil for the air.
	Block *Block
	Face  BlockFace
	// Cursor is where on the face the click landed, 0 to 1 per axis.
	Cursor Vec3
	// DenyBlock and DenyItem stop only the block's use or the item's.
	DenyBlock, DenyItem bool
}

// InteractAction is what a click was.
type InteractAction uint8

const (
	LeftClickBlock InteractAction = iota
	RightClickBlock
	LeftClickAir
	RightClickAir
	// Physical is a pressure plate, tripwire or farmland stepped on.
	Physical
)

// PlayerInteractEntityEvent fires when a player right-clicks an entity.
type PlayerInteractEntityEvent struct {
	Cancellable
	Player Player
	Target Entity
	Hand   Hand
	Pos    Vec3
}

// PlayerAttackEvent fires when a player attacks an entity, before damage is worked out.
type PlayerAttackEvent struct {
	Cancellable
	Player Player
	Target Entity
}

// PlayerDropItemEvent fires when a player drops an item.
type PlayerDropItemEvent struct {
	Cancellable
	Player Player
	Item   ItemEntity
}

// EntityPickupItemEvent fires when a player or mob picks up an item entity.
type EntityPickupItemEvent struct {
	Cancellable
	Entity LivingEntity
	Item   ItemEntity
	Count  int
}

// PlayerItemHeldEvent fires when a player selects another hotbar slot.
type PlayerItemHeldEvent struct {
	Cancellable
	Player        Player
	Previous, New int
}

// PlayerSwapHandItemsEvent fires when a player swaps their hands' items.
type PlayerSwapHandItemsEvent struct {
	Cancellable
	Player            Player
	MainHand, OffHand ItemStack
}

// PlayerItemConsumeEvent fires when a player finishes eating or drinking; Item may be changed.
type PlayerItemConsumeEvent struct {
	Cancellable
	Player Player
	Item   ItemStack
	Hand   Hand
}

// PlayerItemDamageEvent fires when an item loses durability; Damage may be changed.
type PlayerItemDamageEvent struct {
	Cancellable
	Player Player
	Item   ItemStack
	Damage int
}

// PlayerItemBreakEvent fires when an item breaks from use.
type PlayerItemBreakEvent struct {
	Base
	Player Player
	Item   ItemStack
}

// PlayerToggleSneakEvent.
type PlayerToggleSneakEvent struct {
	Cancellable
	Player Player
	On     bool
}

type PlayerToggleSprintEvent struct {
	Cancellable
	Player Player
	On     bool
}

type PlayerToggleFlightEvent struct {
	Cancellable
	Player Player
	On     bool
}

// PlayerGameModeChangeEvent fires before a player's game mode changes.
type PlayerGameModeChangeEvent struct {
	Cancellable
	Player Player
	New    GameMode
}

// PlayerBedEnterEvent fires when a player tries to sleep.
type PlayerBedEnterEvent struct {
	Cancellable
	Player Player
	Bed    Block
	Result BedResult
}

// BedResult is vanilla's answer to a sleep attempt.
type BedResult uint8

const (
	BedOK BedResult = iota
	BedNotPossibleHere
	BedNotPossibleNow
	BedTooFarAway
	BedObstructed
	BedNotSafe
)

// PlayerBedLeaveEvent fires when a player gets out of bed.
type PlayerBedLeaveEvent struct {
	Base
	Player Player
	Bed    Block
}

// PlayerBucketEvent fires when a player fills or empties a bucket.
type PlayerBucketEvent struct {
	Cancellable
	Player Player
	Block  Block
	Face   BlockFace
	Fill   bool
	Item   ItemStack
	Result ItemStack
}

// PlayerExpChangeEvent fires when a player gains experience points; Amount may be changed.
type PlayerExpChangeEvent struct {
	Base
	Player Player
	Amount int
}

// PlayerLevelChangeEvent fires after a player's level changes.
type PlayerLevelChangeEvent struct {
	Base
	Player   Player
	Old, New int
}

// PlayerFishEvent fires at each stage of fishing.
type PlayerFishEvent struct {
	Cancellable
	Player Player
	Hook   Entity
	// Caught is the item or entity reeled in, at StateCaught.
	Caught Entity
	State  FishState
	// Experience may be changed at StateCaught.
	Experience int
}

// FishState is a stage of fishing.
type FishState uint8

const (
	FishCast FishState = iota
	FishBite
	FishCaught
	FishCaughtEntity
	FishInGround
	FishFailed
	FishReelIn
)

// PlayerEditBookEvent fires when a player edits or signs a book.
type PlayerEditBookEvent struct {
	Cancellable
	Player Player
	Pages  []string
	Title  *string
}

// PlayerAdvancementDoneEvent fires when a player completes an advancement.
type PlayerAdvancementDoneEvent struct {
	Base
	Player      Player
	Advancement Advancement
	Message     *Text
}

// PlayerAdvancementCriterionGrantEvent fires before a criterion is granted, by a trigger.
type PlayerAdvancementCriterionGrantEvent struct {
	Cancellable
	Player      Player
	Advancement Advancement
	Criterion   string
}

// PlayerResourcePackStatusEvent fires for each status a client reports for a pack.
type PlayerResourcePackStatusEvent struct {
	Base
	Player Player
	ID     UUID
	Status PackStatus
}

// PackStatus is a client's resource pack status.
type PackStatus uint8

const (
	PackLoaded PackStatus = iota
	PackDeclined
	PackFailedDownload
	PackAccepted
	PackDownloaded
	PackInvalidURL
	PackFailedReload
	PackDiscarded
)

// PlayerClientSettingsEvent fires when a player changes their client settings.
type PlayerClientSettingsEvent struct {
	Base
	Player       Player
	Locale       string
	ViewDistance int
}

// PlayerAnimationEvent fires when a player swings an arm.
type PlayerAnimationEvent struct {
	Cancellable
	Player Player
	Hand   Hand
}

// PlayerShearEntityEvent fires when a player or dispenser shears a sheep, mooshroom.
type PlayerShearEntityEvent struct {
	Cancellable
	Player Player // nil for a dispenser
	Target Entity
	Drops  []ItemStack
}

// PlayerArmorStandManipulateEvent fires when a player swaps an item with an armour stand.
type PlayerArmorStandManipulateEvent struct {
	Cancellable
	Player     Player
	Stand      ArmorStand
	Slot       EquipmentSlot
	PlayerItem ItemStack
	StandItem  ItemStack
}

// PortalKind is which portal block an entity touches.
type PortalKind uint8

const (
	PortalKindNether PortalKind = iota
	PortalKindEnd
	PortalKindEndGateway
)

// EntityPortalEnterEvent fires each tick an entity's body is inside a nether portal.
type EntityPortalEnterEvent struct {
	Base
	Entity Entity
	Block  Block
	Kind   PortalKind
}

// EntityPortalExitEvent fires once an entity has arrived through a portal.
type EntityPortalExitEvent struct {
	Base
	Entity   Entity
	From, To Location
	Cause    TeleportCause
}

// PlayerTakeLecternBookEvent fires when a player takes a lectern's book; a cancel leaves it there.
type PlayerTakeLecternBookEvent struct {
	Cancellable
	Player Player
	Block  Block
	Book   ItemStack
}
