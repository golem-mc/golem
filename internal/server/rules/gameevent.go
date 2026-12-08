package rules

import (
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type GameEvent = registry.GameEvent

const (
	GameEventBlockDestroy GameEvent = registry.GameEventBlockDestroy
	GameEventBlockChange  GameEvent = registry.GameEventBlockChange
	GameEventBlockPlace   GameEvent = registry.GameEventBlockPlace
	GameEventHitGround    GameEvent = registry.GameEventHitGround

	GameEventBlockClose                  GameEvent = world.GameEventBlockClose
	GameEventBlockOpen                   GameEvent = world.GameEventBlockOpen
	GameEventContainerClose              GameEvent = registry.GameEventContainerClose
	GameEventContainerOpen               GameEvent = registry.GameEventContainerOpen
	GameEventLightningStrike             GameEvent = registry.GameEventLightningStrike
	GameEventInstrumentPlay              GameEvent = registry.GameEventInstrumentPlay
	GameEventItemInteractFinish          GameEvent = registry.GameEventItemInteractFinish
	GameEventItemInteractStart           GameEvent = registry.GameEventItemInteractStart
	GameEventEntityMount                 GameEvent = registry.GameEventEntityMount
	GameEventEntityDismount              GameEvent = registry.GameEventEntityDismount
	GameEventEntityPlace                 GameEvent = registry.GameEventEntityPlace
	GameEventEntityInteract              GameEvent = registry.GameEventEntityInteract
	GameEventEntityDamage                GameEvent = registry.GameEventEntityDamage
	GameEventEntityAction                GameEvent = registry.GameEventEntityAction
	GameEventElytraGlide                 GameEvent = registry.GameEventElytraGlide
	GameEventEntityDie                   GameEvent = registry.GameEventEntityDie
	GameEventDrink                       GameEvent = registry.GameEventDrink
	GameEventEat                         GameEvent = registry.GameEventEat
	GameEventEquip                       GameEvent = registry.GameEventEquip
	GameEventUnequip                     GameEvent = registry.GameEventUnequip
	GameEventFluidPickup                 GameEvent = registry.GameEventFluidPickup
	GameEventFluidPlace                  GameEvent = registry.GameEventFluidPlace
	GameEventExplode                     GameEvent = registry.GameEventExplode
	GameEventPrimeFuse                   GameEvent = registry.GameEventPrimeFuse
	GameEventProjectileLand              GameEvent = registry.GameEventProjectileLand
	GameEventProjectileShoot             GameEvent = registry.GameEventProjectileShoot
	GameEventSculkSensorTendrilsClicking GameEvent = registry.GameEventSculkSensorTendrilsClicking
	GameEventBounce                      GameEvent = registry.GameEventBounce
	GameEventFlap                        GameEvent = registry.GameEventFlap
	GameEventSplash                      GameEvent = registry.GameEventSplash
	GameEventShear                       GameEvent = registry.GameEventShear
	GameEventShriek                      GameEvent = registry.GameEventShriek
	GameEventStep                        GameEvent = registry.GameEventStep
	GameEventSwim                        GameEvent = registry.GameEventSwim
	GameEventTeleport                    GameEvent = registry.GameEventTeleport
)

func HiddenBySneaking(ev GameEvent, ctx GameEventContext) bool {
	return ctx.Sneaking && !ctx.Spectator && ev.InTag(registry.GameEventTagIDVibrations) &&
		ev.InTag(registry.GameEventTagIDIgnoreVibrationsSneaking)
}

type GameEventContext struct {
	Spectator, Sneaking bool

	Dampens bool

	Affected uint16

	Player uuid.UUID

	Mob uuid.UUID

	ProjectileOwner uuid.UUID
}

func VibrationOf(ev GameEvent, x, y, z float64, ctx GameEventContext) (world.Vibration, bool) {
	if (!ev.InTag(registry.GameEventTagIDVibrations) && !ev.InTag(registry.GameEventTagIDShriekerCanListen)) ||
		ctx.Spectator || ctx.Dampens || (ctx.Sneaking && ev.InTag(registry.GameEventTagIDIgnoreVibrationsSneaking)) {
		return world.Vibration{}, false
	}
	if registry.BlockOf(ctx.Affected).InTag(registry.TagIDDampensVibrations) {
		return world.Vibration{}, false
	}
	return world.Vibration{
		X: x, Y: y, Z: z, Event: ev, Frequency: world.VibrationFrequency(ev),
		PlaceOrDestroy: ev == GameEventBlockPlace || ev == GameEventBlockDestroy,
		Player:         ctx.Player,
		Mob:            ctx.Mob,
	}, true
}
