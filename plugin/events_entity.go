package plugin

import "github.com/golem-mc/golem/registry"

// EntitySpawnEvent fires when a mob, item, projectile, boat or minecart is added to the world.
type EntitySpawnEvent struct {
	Cancellable
	Entity Entity
	Reason SpawnReason
}

// EntityRemoveEvent fires when an entity leaves the world for good.
type EntityRemoveEvent struct {
	Base
	Entity Entity
	Cause  RemoveCause
}

// RemoveCause is why an entity left the world.
type RemoveCause uint8

const (
	RemoveDeath RemoveCause = iota
	RemoveDespawn
	RemovePickup
	RemoveMerge
	RemoveTransform
	RemoveDiscard
)

// EntityDamageEvent fires when a player or mob is hurt, and when an item entity, item frame or end crystal is hurt.
type EntityDamageEvent struct {
	Cancellable
	Entity Entity
	Source DamageSource
	Amount float32
	Final  float32
	// Critical is a player's critical hit.
	Critical bool
}

// EntityDeathEvent fires when a living entity dies, before its drops spawn.
type EntityDeathEvent struct {
	Base
	Entity     LivingEntity
	Source     DamageSource
	Drops      []ItemStack
	Experience int
}

// PlayerDeathEvent is a player's death, fired in place of EntityDeathEvent.
type PlayerDeathEvent struct {
	EntityDeathEvent
	Player        Player
	Message       *Text
	KeepInventory bool
	KeepLevel     bool
}

// EntityRegainHealthEvent fires when an entity heals; Amount may be changed.
type EntityRegainHealthEvent struct {
	Cancellable
	Entity LivingEntity
	Amount float32
	Reason RegainReason
}

// FoodLevelChangeEvent fires when a player's food level changes; Level may be changed.
type FoodLevelChangeEvent struct {
	Cancellable
	Player Player
	Level  int
	// Item is what was eaten, empty when hunger lowered it.
	Item ItemStack
}

// EntityResurrectEvent fires when a totem would save a dying entity; cancelling lets it die.
type EntityResurrectEvent struct {
	Cancellable
	Entity LivingEntity
	Hand   Hand
}

// EntityExplodeEvent fires when an entity explodes.
type EntityExplodeEvent struct {
	Cancellable
	// Entity may already be removed.
	Entity   Entity
	Type     registry.EntityType
	Location Location
	Pos      Vec3
	Blocks   []Block
	Yield    float32
}

// ExplosionPrimeEvent fires before an entity explodes; Radius and Fire may be changed.
type ExplosionPrimeEvent struct {
	Cancellable
	Entity   Entity
	Type     registry.EntityType
	Location Location
	Radius   float32
	Fire     bool
}

// EntityTargetEvent fires when a mob picks or drops a target, with no lock held.
type EntityTargetEvent struct {
	Cancellable
	Entity Mob
	Target LivingEntity
	Reason TargetReason
}

// TargetReason is why a mob changed target.
type TargetReason uint8

const (
	TargetClosestPlayer TargetReason = iota
	TargetClosestEntity
	TargetAttacked
	TargetDefendOwner
	TargetOwnerAttacked
	TargetOwnerAttackedTarget
	TargetCollision
	TargetTemptation
	TargetForgot
	TargetDied
	TargetCommand
	TargetPlugin
	TargetOther
)

// EntityCombustEvent fires when a mob or player catches fire or has its burn raised.
type EntityCombustEvent struct {
	Cancellable
	Entity   Entity
	Duration int
	// ByEntity is the entity that set it alight.
	ByEntity Entity
	// ByBlock is the fire, lava or lava cauldron block that set it alight, nil when none.
	ByBlock *Block
}

// EntityChangeBlockEvent fires when an entity changes a block.
type EntityChangeBlockEvent struct {
	Cancellable
	Entity   Entity
	Block    Block
	NewState BlockState
}

// EntityBreakDoorEvent fires when a zombie finishes breaking a wooden door.
type EntityBreakDoorEvent struct {
	Cancellable
	Entity Entity
	Block  Block
}

// PlayerPickupArrowEvent fires when a player walks over a stuck arrow.
type PlayerPickupArrowEvent struct {
	Cancellable
	Player Player
	Arrow  Entity
}

// EntityInteractEvent fires when a mob lands on farmland hard enough to trample it.
type EntityInteractEvent struct {
	Cancellable
	Entity Entity
	Block  Block
}

// EntityBreedEvent fires when two animals breed, with no lock held.
type EntityBreedEvent struct {
	Cancellable
	Child          LivingEntity
	Mother, Father LivingEntity
	Breeder        Player // nil when none fed them
	Experience     int
}

// EntityTameEvent fires when a player tames an animal.
type EntityTameEvent struct {
	Cancellable
	Entity Tameable
	Owner  Player
}

// EntityTransformEvent fires when an entity turns into another.
type EntityTransformEvent struct {
	Cancellable
	Entity Entity
	Into   []Entity
	Reason TransformReason
}

// TransformReason is why an entity transformed.
type TransformReason uint8

const (
	TransformDrowned TransformReason = iota
	TransformLightning
	TransformCured
	TransformInfection
	TransformFrozen
	TransformPiglinZombified
	TransformSplit
	TransformSheared
	TransformMetamorphosis
	TransformOther
)

// EntityPotionEffectEvent fires when an effect is added, changed or removed, with no lock held.
type EntityPotionEffectEvent struct {
	Cancellable
	Entity   LivingEntity
	Old, New *EffectInstance
	Cause    EffectCause
}

// EffectCause is what changed an effect.
type EffectCause uint8

const (
	EffectPotion EffectCause = iota
	EffectSplashPotion
	EffectAreaCloud
	EffectArrow
	EffectFood
	EffectMilk
	EffectBeacon
	EffectConduit
	EffectAttack
	EffectCommand
	EffectExpired
	EffectTotem
	EffectPlugin
	EffectOther
)

// EntityShootBowEvent fires when an entity shoots a bow or crossbow.
type EntityShootBowEvent struct {
	Cancellable
	Entity     LivingEntity
	Bow        ItemStack
	Projectile Entity
	Force      float32
	// Consume is whether the ammunition is used up.
	Consume bool
}

// ProjectileLaunchEvent fires when any projectile is launched.
type ProjectileLaunchEvent struct {
	Cancellable
	Projectile Projectile
}

// ProjectileHitEvent fires when an arrow, trident.
type ProjectileHitEvent struct {
	Cancellable
	Projectile Projectile
	Hit        RayHit
}

// EntityDropItemEvent fires when a mob drops an item by itself.
type EntityDropItemEvent struct {
	Cancellable
	Entity Entity
	Item   ItemEntity
}

// ItemDespawnEvent fires when an item entity is about to despawn.
type ItemDespawnEvent struct {
	Cancellable
	Item ItemEntity
}

// ItemMergeEvent fires when two item entities merge.
type ItemMergeEvent struct {
	Cancellable
	Item, Target ItemEntity
}

// EntityMountEvent and EntityDismountEvent fire when an entity gets on or off another.
type EntityMountEvent struct {
	Cancellable
	Entity, Vehicle Entity
}

type EntityDismountEvent struct {
	Cancellable
	Entity, Vehicle Entity
}

// EntityAirChangeEvent fires when an entity's air changes.
type EntityAirChangeEvent struct {
	Cancellable
	Entity LivingEntity
	Air    int
}

// EntityToggleGlideEvent fires when an entity starts or stops gliding.
type EntityToggleGlideEvent struct {
	Cancellable
	Entity LivingEntity
	On     bool
}

// EntityEnterLoveModeEvent fires when an animal is fed into love mode; Ticks may be changed.
type EntityEnterLoveModeEvent struct {
	Cancellable
	Entity Breedable
	Player Player
	Ticks  int
}

// VillagerAcquireTradeEvent fires when a villager gains a trade; Trade may be changed.
type VillagerAcquireTradeEvent struct {
	Cancellable
	Villager Villager
	Trade    Trade
}

// VillagerCareerChangeEvent fires when a villager takes or loses a profession.
type VillagerCareerChangeEvent struct {
	Cancellable
	Villager   Villager
	Profession Key
}

// PlayerTradeEvent fires when a player trades with a merchant.
type PlayerTradeEvent struct {
	Cancellable
	Player   Player
	Merchant Entity
	Trade    Trade
}

// PiglinBarterEvent fires when a piglin finishes bartering; Outcome may be changed.
type PiglinBarterEvent struct {
	Cancellable
	Piglin  Mob
	Input   ItemStack
	Outcome []ItemStack
}

// SheepDyeWoolEvent fires when a player dyes a sheep.
type SheepDyeWoolEvent struct {
	Cancellable
	Sheep  Mob
	Player Player
	Color  DyeColor
}

// SlimeSplitEvent fires when a slime or magma cube dies and splits; Count may be changed.
type SlimeSplitEvent struct {
	Cancellable
	Slime Mob
	Count int
}

// CreeperPowerEvent fires when lightning charges a creeper.
type CreeperPowerEvent struct {
	Cancellable
	Creeper Mob
}

// ExpBottleEvent fires when a bottle o' enchanting lands; Experience may be changed.
type ExpBottleEvent struct {
	Base
	Bottle     Projectile
	Experience int
}

// PlayerEggThrowEvent fires when a thrown egg breaks.
type PlayerEggThrowEvent struct {
	Base
	Player Player
	// Egg is already removed when the break fires, but answers Type.
	Egg      Entity
	Hatching bool
	Hatches  int
}

// HangingPlaceEvent and HangingBreakEvent fire when a painting.
type HangingPlaceEvent struct {
	Cancellable
	Entity Hanging
	Player Player
	Block  Block
	Face   BlockFace
}

type HangingBreakEvent struct {
	Cancellable
	Entity Hanging
	// Remover is the entity that broke it, whatever its kind.
	Remover Entity
	Cause   HangingBreakCause
}

// HangingBreakCause is why a hanging entity broke.
type HangingBreakCause uint8

const (
	// HangingBreakPhysics is a hanging entity whose support is gone.
	HangingBreakPhysics HangingBreakCause = iota
	// HangingBreakEntity is a blow or a projectile.
	HangingBreakEntity
	// HangingBreakExplosion is a blast.
	HangingBreakExplosion
)

// VehicleEvent fires when an entity enters, exits, damages or destroys a minecart or boat.
type VehicleEvent struct {
	Cancellable
	Vehicle Vehicle
	Entity  Entity
	Action  VehicleAction
	// Damage may be changed for VehicleDamage.
	Damage float32
}

// VehicleMoveEvent fires after a tick in which a boat or minecart changed position or rotation,
// once per vehicle.
type VehicleMoveEvent struct {
	Base
	Vehicle  Vehicle
	From, To Location
}

// EntityMoveEvent fires after a tick in which a mob changed position or rotation, once per mob.
type EntityMoveEvent struct {
	Cancellable
	Entity   LivingEntity
	From, To Location
}

// VehicleAction is what happened to a vehicle.
type VehicleAction uint8

const (
	VehicleEnter VehicleAction = iota
	VehicleExit
	VehicleDamage
	VehicleDestroy
)

// RaidEvent fires as a raid starts, gains a wave, ends and stops.
type RaidEvent struct {
	Cancellable // only RaidTrigger can be cancelled
	World       World
	Center      BlockPos
	Stage       RaidStage
	Wave        int
	Player      Player // the player who triggered it, at RaidTrigger
	Winners     []Player
}

// RaidStage is a stage of a raid.
type RaidStage uint8

const (
	RaidTrigger RaidStage = iota
	RaidWave
	RaidVictory
	RaidLoss
	RaidStopped
)

// PotionSplashEvent fires when a splash potion breaks.
type PotionSplashEvent struct {
	Cancellable
	// Potion is the thrown potion; its Shooter is the thrower.
	Potion   Projectile
	Item     ItemStack
	Affected map[LivingEntity]float64
}

// LingeringPotionSplashEvent fires when a lingering potion breaks into its cloud.
type LingeringPotionSplashEvent struct {
	Cancellable
	Potion Projectile
	Item   ItemStack
	// Cloud is nil: the cloud does not exist until the event is done.
	Cloud Entity
}

// AreaEffectCloudApplyEvent fires, with no lock held, when a cloud applies its effects.
type AreaEffectCloudApplyEvent struct {
	Cancellable
	Cloud Entity
	// Source is who made the cloud, nil when unknown.
	Source   Entity
	Effects  []EffectInstance
	Affected []LivingEntity
}

// PlayerLeashEntityEvent fires when a player leashes a mob or ties it to a fence.
type PlayerLeashEntityEvent struct {
	Cancellable
	Player Player
	Entity Entity
	// Holder is the player or the knot the mob is tied to.
	Holder  Entity
	Unleash bool
}

// EntityKnockbackEvent fires when an entity is pushed by another's blow or a wind charge.
type EntityKnockbackEvent struct {
	Cancellable
	Entity, Pusher Entity
	// Knockback is the velocity added to the entity.
	Knockback Vec3
}
