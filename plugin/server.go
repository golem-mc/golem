package plugin

import (
	"reflect"
	"time"

	"github.com/golem-mc/golem/registry"
)

// Server is one plugin's handle on the server.
type Server interface {
	// Logger logs with the plugin's name attached. Safe from any goroutine.
	Logger() *Logger
	// DataDir answers plugins/<name>, created on first use, for the plugin's own files. Safe from any goroutine.
	DataDir() string
	// Name answers the plugin's registered name.
	Name() string
	// Plugins answers every plugin built into the server.
	Plugins() []Info
	// Generator resolves spec, "<plugin>[:<id>]" with the plugin's name matched ignoring case.
	Generator(world Key, spec string) (Generator, error)

	// Version answers the Minecraft version and protocol the server speaks.
	Version() (name string, protocol int)
	// MaxPlayers answers the player limit; SetMaxPlayers changes it until the server stops.
	MaxPlayers() int
	SetMaxPlayers(n int)
	// SpawnProtection answers server.properties' spawn-protection.
	SpawnProtection() int
	// DefaultGameMode answers the game mode new players start in.
	DefaultGameMode() GameMode
	SetDefaultGameMode(GameMode)
	// MOTD answers the server list message; SetMOTD changes it until the server stops.
	MOTD() Text
	SetMOTD(Text)
	// Stop saves and stops the server, as /stop does.
	Stop()

	// Players answers the players in the game. Safe from any goroutine.
	Players() []Player
	// Player answers the online player with this UUID.
	Player(id UUID) (Player, bool)
	// PlayerNamed answers the online player with this name, ignoring case.
	PlayerNamed(name string) (Player, bool)
	// OfflinePlayer answers a player who has played on the server, online or not.
	OfflinePlayer(id UUID) (OfflinePlayer, bool)
	// OfflinePlayers answers every player who has played on the server, online or not; reads the directory, safe from any goroutine, call it off the tick on a large server.
	OfflinePlayers() []OfflinePlayer
	// OfflinePlayerNamed answers a player who has played on the server by name.
	OfflinePlayerNamed(name string) (OfflinePlayer, bool)
	// ProfileByName answers the profile, with its skin properties.
	ProfileByName(name string) (Profile, bool)
	// Broadcast sends msg to every player and the console, as a system message.
	Broadcast(msg Text)

	// Worlds answers the loaded worlds, the overworld first.
	Worlds() []World
	// World answers the loaded world with this dimension key.
	World(key Key) (World, bool)
	// Overworld answers the default world, where players spawn.
	Overworld() World
	// CreateWorld loads the world opts names, generating it when it does not exist.
	CreateWorld(opts WorldOptions) (World, error)
	// UnloadWorld saves.
	UnloadWorld(w World, save bool) error

	// WorldFolder answers the folder of the world with this dimension key.
	WorldFolder(key Key) string

	// Console answers the server console as a command sender.
	Console() CommandSender
	// Dispatch runs a command line, without its slash, as sender.
	Dispatch(sender CommandSender, line string) (int, error)
	// Commands is the command tree; see Command.
	Commands() Commands
	// Help is the table of topics /help answers.
	Help() HelpMap
	// Permissions is the permission registry; see Permission.
	Permissions() Permissions

	// Events registers listeners; plugins call Listen instead.
	Events() Events
	// Scheduler runs the plugin's tasks.
	Scheduler() Scheduler
	// Services is where plugins provide and find each other's services.
	Services() Services
	// Messenger sends and receives plugin channel messages.
	Messenger() Messenger

	// Registries resolves keys to the IDs this API uses.
	Registries() Registries
	// Items creates and parses item stacks.
	Items() Items
	// Recipes is the server's recipe list.
	Recipes() Recipes
	// Advancement answers the advancement with this key.
	Advancement(key Key) (Advancement, bool)
	// Advancements answers every advancement, one entry per tree node.
	Advancements() []Advancement
	// DataPacks answers every known data pack, the enabled ones first in load order.
	DataPacks() []DataPack
	// Scoreboard answers the main scoreboard, the one /scoreboard and the world's save use.
	Scoreboard() Scoreboard
	// NewScoreboard answers a scoreboard that is not saved.
	NewScoreboard() Scoreboard
	// BossBars answers the boss bars /bossbar made, by key.
	BossBars() map[Key]BossBar
	CreateBossBar(title Text, color BossBarColor, style BossBarStyle) BossBar
	// CreateInventory answers an inventory no block or entity holds, for a menu.
	CreateInventory(kind InventoryType, rows int, title Text, holder any) Inventory

	// Bans, IPBans, Whitelist and Ops are banned-players.json, banned-ips.json.
	Bans() BanList
	IPBans() BanList
	Whitelist() Whitelist
	Ops() Ops

	// Ticks answers the tick loop's state: rate, freeze and timings.
	Ticks() Ticks
}

// WorldOptions names a world to load or create.
type WorldOptions struct {
	// Key is the dimension key; its namespace is usually the plugin's name.
	Key Key
	// Dimension is the dimension type.
	Dimension Key
	// Folder opens an existing world folder.
	Folder string
	// Seed is the world seed; 0 takes the overworld's.
	Seed int64
	// Generator generates the world's chunks; nil uses vanilla's generator for Dimension.
	Generator Generator
	// Type is the terrain of a vanilla-generated world; the zero value is WorldTypeNormal.
	Type WorldType
	// GeneratorSettings is a flat world's generator-settings JSON.
	GeneratorSettings string
	// NoStructures stops the world from generating structures; ignored when Generator is set.
	NoStructures bool
	// Biome, when set, makes the whole world that overworld biome; ignored when Generator is set.
	Biome Key
	// BonusChest places vanilla's bonus chest near the spawn when the world is first created.
	BonusChest bool
}

// WorldType is the terrain preset of a vanilla-generated world.
type WorldType string

const (
	WorldTypeNormal      WorldType = ""
	WorldTypeFlat        WorldType = "flat"
	WorldTypeLargeBiomes WorldType = "large_biomes"
	WorldTypeAmplified   WorldType = "amplified"
)

// Ticks is the tick loop.
type Ticks interface {
	// Current answers the number of ticks since the server started.
	Current() int64
	// Rate answers the target ticks per second, 20 unless /tick rate changed it.
	Rate() float32
	// Frozen reports whether /tick freeze holds the worlds still.
	Frozen() bool
	// TPS answers the ticks per second over the last 1, 5 and 15 minutes.
	TPS() [3]float64
	// MSPT answers the mean milliseconds a tick took over the last 100.
	MSPT() float64
}

// Events registers listeners; Listen is the typed way to call it.
type Events interface {
	// Register adds fn for events of type t, a pointer to an event struct of this package.
	Register(t reflect.Type, fn func(Event), opts ListenOptions) Listener
	// Define makes t, a pointer to a struct that embeds Base.
	Define(t reflect.Type)
	// Fire runs e through the listeners of its type on the calling goroutine.
	Fire(e Event)
	// FireTraced is Fire, returning each listener that changed e's cancelled state.
	FireTraced(e Event) []ListenerChange
}

// ListenerChange records one listener changing an event's cancelled state.
type ListenerChange struct {
	// Plugin is the name of the plugin that registered the listener.
	Plugin   string
	Priority Priority
	Before   bool
	After    bool
}

// Scheduler runs a plugin's tasks. Safe from any goroutine.
type Scheduler interface {
	// RunTask runs fn on the tick goroutine at the start of the next tick, before the worlds tick.
	RunTask(fn func()) Task
	// RunLater runs fn on the tick goroutine after delay ticks.
	RunLater(delay int, fn func()) Task
	// RunTimer runs fn on the tick goroutine after delay ticks, then every period ticks.
	RunTimer(delay, period int, fn func()) Task
	// RunAsync runs fn on another goroutine.
	RunAsync(fn func()) Task
	// RunAsyncLater runs fn on another goroutine after d.
	RunAsyncLater(d time.Duration, fn func()) Task
	// RunAsyncTimer runs fn on another goroutine after delay, then every period.
	RunAsyncTimer(delay, period time.Duration, fn func()) Task
	// OnTick reports whether the caller runs on the tick goroutine. Safe from any goroutine.
	OnTick() bool
}

// Task is a scheduled task.
type Task interface {
	// Cancel stops the task from running again; a run in progress finishes.
	Cancel()
	Cancelled() bool
}

// Services is the service registry; Provide and Service are the typed way to use it.
type Services interface {
	// Provide registers impl as an implementation of t, an interface type, at priority.
	Provide(t reflect.Type, impl any, priority int)
	// Lookup answers the highest-priority implementation of t.
	Lookup(t reflect.Type) (any, bool)
	// Providers answers a snapshot of every implementation of t, highest priority first.
	Providers(t reflect.Type) []ServiceProvider
}

// ServiceProvider is one registered implementation of a service type.
type ServiceProvider struct {
	// Plugin is the name of the plugin that provided Impl.
	Plugin   string
	Priority int
	Impl     any
}

// Provide registers impl as the plugin's implementation of the interface S.
func Provide[S any](s Server, impl S, priority int) {
	s.Services().Provide(reflect.TypeFor[S](), impl, priority)
}

// Service answers the highest-priority implementation of S any plugin provides.
func Service[S any](s Server) (S, bool) {
	v, ok := s.Services().Lookup(reflect.TypeFor[S]())
	if !ok {
		var zero S
		return zero, false
	}
	return v.(S), true
}

// Provider is one implementation of S and the plugin providing it.
type Provider[S any] struct {
	Plugin   string
	Service  S
	Priority int
}

// Providers answers every implementation of S, highest priority first.
func Providers[S any](s Server) []Provider[S] {
	all := s.Services().Providers(reflect.TypeFor[S]())
	out := make([]Provider[S], len(all))
	for i, p := range all {
		out[i] = Provider[S]{Plugin: p.Plugin, Service: p.Impl.(S), Priority: p.Priority}
	}
	return out
}

// Messenger is the plugin channels.
type Messenger interface {
	// Listen calls fn for every message a player sends on channel, on the tick goroutine.
	Listen(channel Key, fn func(from Player, data []byte))
	// Send sends data to p on channel; Player.SendPluginMessage is the same.
	Send(p Player, channel Key, data []byte)
}

// Registries resolves keys to IDs, once; then the IDs are used.
type Registries interface {
	Block(key Key) (registry.Block, bool)
	Item(key Key) (registry.Item, bool)
	EntityType(key Key) (registry.EntityType, bool)
	Attribute(key Key) (registry.AttributeID, bool)
	Biome(key Key) (registry.Biome, bool)
	Effect(key Key) (Effect, bool)
	Enchantment(key Key) (Enchantment, bool)
	DamageType(key Key) (DamageType, bool)
	Sound(key Key) (Sound, bool)
	Particle(key Key) (ParticleType, bool)
	GameRule(key Key) (GameRule, bool)
	// GameRules lists every game rule in registry order, so a rule's index is its GameRule ID.
	GameRules() []GameRuleInfo
	// Statistic resolves a custom statistic's key.
	Statistic(key Key) (Statistic, bool)
	// KeyOf answers the key of any of the IDs above.
	KeyOf(id any) (Key, bool)
}

// GameRuleInfo describes one game rule.
type GameRuleInfo struct {
	ID      GameRule
	Key     Key
	Boolean bool
	Default int
	// Min and Max bound an integer rule; a boolean has 0 and 1.
	Min, Max int
}

// Registry IDs share the types used by the server.
type (
	// Effect is a mob effect: minecraft:mob_effect.
	Effect = registry.EffectID
	// Enchantment is an enchantment of the world's data packs.
	Enchantment = registry.Enchantment
	// DamageType is a damage type of the world's data packs.
	DamageType = registry.DamageType
	// Sound is a sound event: minecraft:sound_event.
	Sound = registry.Sound
	// ParticleType is a particle type: minecraft:particle_type.
	ParticleType = registry.ParticleType
	// GameRule is a game rule: minecraft:game_rule.
	GameRule = registry.GameRuleID
)

// Statistic is one statistic.
type Statistic struct {
	Type registry.StatType
	// Value is the block, item, entity type or custom statistic counted.
	Value int32
}

// Permissions is the permission registry.
type Permissions interface {
	Register(p Permission)
	Get(name string) (Permission, bool)
}

// Permission is a named permission node, e.g. "warps.set".
type Permission struct {
	Name        string
	Description string
	// Default decides the node when no provider does.
	Default PermissionDefault
	// Children are nodes this one grants (true) or denies (false).
	Children map[string]bool
}

// PermissionDefault is who has a permission by default.
type PermissionDefault struct {
	// OpLevel is the operator level that has it.
	OpLevel int
}

// PermissionProvider decides permissions in place of their defaults.
type PermissionProvider interface {
	// Has answers whether sender has the node, and false for decided to leave it to the default.
	Has(sender CommandSender, node string) (has, decided bool)
}

// PermissionAttachment holds transient permission values attached to an online player by a plugin.
type PermissionAttachment interface {
	// Permissions answers a copy of the attachment's current node values.
	Permissions() map[string]bool
	// Set sets node to value on this attachment.
	Set(node string, value bool)
	// Unset removes node from this attachment.
	Unset(node string)
	// Remove detaches this attachment from the player.
	Remove()
}

// BanList is a ban list of players or addresses.
type BanList interface {
	// Ban bans target.
	Ban(target string, reason string, expires time.Time, source string)
	Pardon(target string)
	// Entry answers the ban of target, a name matching ignoring case.
	Entry(target string) (Ban, bool)
	Entries() []Ban
}

// Ban is an entry of a ban list.
type Ban struct {
	// Target is the UUID (empty while only the name is known) or the address.
	Target, Name, Reason, Source string
	Created, Expires             time.Time
}

// Whitelist is whitelist.json and its settings.
type Whitelist interface {
	Enabled() bool
	SetEnabled(bool)
	// Enforced kicks players who are not on the list when it is reloaded.
	Enforced() bool
	SetEnforced(bool)
	Add(id UUID, name string)
	Remove(id UUID)
	Contains(id UUID) bool
}

// Ops is ops.json.
type Ops interface {
	// Level answers the operator level, 0 for none.
	Level(id UUID) int
	// Set makes the player an operator at level.
	Set(id UUID, name string, level int, bypassLimit bool)
}

// Advancement is an advancement of the server's data packs.
type Advancement interface {
	Key() Key
	// Title and Description are the toast's; zero for a hidden one.
	Title() Text
	Description() Text
	Criteria() []string
	Parent() (Advancement, bool)
}

// DataPack is a data pack the server knows, enabled or not.
type DataPack struct {
	// ID is "vanilla", a bundled pack's name, or "file/<folder>", as /datapack shows it.
	ID string
	// Title and Description are the pack's, as /datapack list shows them.
	Title, Description Text
	Source             DataPackSource
	Enabled            bool
}

// DataPackSource is where a pack comes from.
type DataPackSource uint8

const (
	DataPackBuiltIn DataPackSource = iota // vanilla
	DataPackFeature                       // bundled, gated by a feature flag
	DataPackWorld                         // <world>/datapacks
)
