package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

// Collect under the arrow and mob locks, then apply after releasing both.
type arrowEffects struct {
	hitAsks     []arrowHitAsk
	blockHits   []arrowBlockHit
	channelHits []tridentChannelHit
	travels     []portalTravel[*arrowEntity]
	gateways    []gatewayTouch
	track       trackSends
	metas       sendList
	sounds      []pendingSound
	splashes    []projectileSplash
	deflects    []breezeDeflect
	landings    []projectileLanding
	shots       []projectileShot
	pickups     []arrowPickup
	playerHits  []arrowPlayerHit
	mobHits     []arrowMobHit

	ownerHurts    []ownerHurtMark
	frameHits     []arrowFrameHit
	standHits     []arrowStandHit
	mannequinHits []arrowMannequinHit
	crystalHits   []arrowCrystalHit
	bulletHits    []arrowBulletHit
	redirects     []redirectTell
	knotHits      []arrowKnotHit
	paintingHits  []paintingHit
	cushionHits   []cushionProjectileHit
	boatHits      []boatProjectileBlow

	targetHits []targetBlockHit

	cauldronDouses []arrowCauldron

	flakes []snowflakeSpot

	bubbles []bubbleSurface

	snowMelts []projectileBlockHit

	projectileHits []projectileBlockHit

	refused []*arrowEntity

	tridentBounces []*arrowEntity

	orphanDrops []*arrowEntity
}

// Preserve collection order within each kind and kind order across effects.
func (fx *arrowEffects) apply(s *Server, removals map[*world.World][]int32) {
	fx.track.send()
	fx.metas.send()
	applyEach(s, fx.sounds, (*Server).playPending)
	applyEach(s, fx.splashes, (*Server).splashProjectile)
	applyEach(s, fx.deflects, (*Server).playBreezeDeflect)
	// Deferred hurts may take the engine lock.
	s.hitTargetBlocks(fx.targetHits)
	applyEach(s, fx.cauldronDouses, (*Server).douseCauldron)
	s.rollSnowflakes(fx.flakes)
	applyEach(s, fx.bubbles, (*Server).sendBubbleSurface)
	applyEach(s, fx.snowMelts, (*Server).arrowMeltedSnow)
	s.hitProjectileBlocks(fx.projectileHits)
	applyEach(s, fx.ownerHurts, (*Server).noteOwnerHurt)
	applyEach(s, fx.mobHits, (*Server).tellArrowMobHit)
	tellArrowRemovals(s, removals)
	applyEach(s, fx.frameHits, func(s *Server, hit arrowFrameHit) {
		fx.settle(s, hit.w, hit.arrow, hit.hitSound, s.arrowFrameOutcome(hit))
	})
	applyEach(s, fx.bulletHits, func(s *Server, hit arrowBulletHit) {
		s.bulletStruck(hit.bulletStrike)
		fx.settle(s, hit.w, hit.arrow, hit.hitSound, landedOutcome(hit.arrow))
	})
	applyEach(s, fx.redirects, (*Server).tellRedirect)
	applyEach(s, fx.standHits, func(s *Server, hit arrowStandHit) {
		fx.settle(s, hit.w, hit.arrow, hit.hitSound, s.arrowStandOutcome(hit))
	})
	applyEach(s, fx.crystalHits, func(s *Server, hit arrowCrystalHit) {
		fx.settle(s, hit.w, hit.arrow, hit.hitSound, s.arrowCrystalOutcome(hit))
	})
	applyEach(s, fx.knotHits, func(s *Server, hit arrowKnotHit) {
		fx.settle(s, hit.w, hit.arrow, hit.hitSound, s.arrowKnotOutcome(hit))
	})
	applyEach(s, fx.boatHits, func(s *Server, hit boatProjectileBlow) {
		fx.settle(s, hit.w, hit.arrow, hit.hitSound, s.arrowBoatOutcome(hit))
	})
	applyEach(s, fx.paintingHits, func(s *Server, hit paintingHit) {
		fx.settle(s, hit.w, hit.arrow, hit.hitSound, s.arrowPaintingOutcome(hit))
	})
	applyEach(s, fx.cushionHits, func(s *Server, hit cushionProjectileHit) {
		fx.settle(s, hit.w, hit.arrow, hit.hitSound, s.arrowCushionOutcome(hit))
	})
	applyEach(s, fx.mannequinHits, func(s *Server, hit arrowMannequinHit) {
		fx.settle(s, hit.arrow.w, hit.arrow, hit.event.HitSound, s.arrowMannequinOutcome(hit))
	})
	applyEach(s, fx.playerHits, func(s *Server, hit arrowPlayerHit) {
		fx.settle(s, hit.w, hit.arrow, hit.hitSound, s.arrowPlayerOutcome(hit))
	})
	applyEach(s, fx.channelHits, (*Server).applyTridentChanneling)
	fx.bounceRefused(s)
	applyEach(s, fx.tridentBounces, (*Server).deflectTrident)
	applyEach(s, fx.shots, (*Server).projectileShootEvent)
	applyEach(s, fx.landings, (*Server).projectileLandEvent)
	applyEach(s, fx.orphanDrops, (*Server).dropOrphanedTrident)
	applyEach(s, fx.pickups, (*Server).arrowPickup)
	s.touchGateways(fx.gateways)
	applyEach(s, fx.travels, func(s *Server, tr portalTravel[*arrowEntity]) {
		arrowTracker.crossPortalStanding(s, tr.it, tr.kind, func(to *dimension, spot world.SpawnPos) *arrowEntity {
			return s.arrowTwinAt(tr.it, to, standingAt(spot))
		}, func(twin *arrowEntity) {
			twin.arrow.OwnerID = s.resolveOwner(twin.ownerUUID)
			s.registerArrow(twin)
		})
	})
}

func (s *Server) douseCauldron(c arrowCauldron) {
	s.cauldronDoused(c.w, c.x, c.y, c.z)
}

func (s *Server) arrowMeltedSnow(hit projectileBlockHit) {
	if hit.w.BoolRule(world.RuleMobGriefing) && s.mayProjectileInteract(hit) {
		s.meltPowderSnow(hit.w, hit.block.X, hit.block.Y, hit.block.Z)
	}
}

func (s *Server) tellArrowMobHit(hit arrowMobHit) {
	if hit.hurt.Status != 0 {
		s.tellWatchers(hit.w, hit.watchers, []outbound{{id: protocol.IDPlayEntityEvent, data: entityEventPayload(hit.victimID, hit.hurt.Status)}})
	}
	if hit.kb != nil {
		hit.vx, hit.vy, hit.vz = s.applyMobKnockback(hit.kb)
	}
	if !hit.hurt.Softened {
		s.tellWatchers(hit.w, hit.watchers, []outbound{
			{id: protocol.IDPlayDamageEvent, data: damageEventPayload(hit.victimID, hit.damageType, hit.wireCause, hit.directID)},
			{id: protocol.IDPlayHurtAnimation, data: hurtAnimationPayload(hit.victimID, hit.yaw)},
			{id: protocol.IDPlaySetEntityMotion, data: entityVelocityPayload(hit.victimID, hit.vx, hit.vy, hit.vz)},
		})
		s.broadcastVoice(hit.w, hit.kind, hit.silent, hit.x, hit.y, hit.z, hit.sound, hit.volume, hit.pitch)
	}
	s.sendInk(hit.w, hit.kind, hit.ink)
	if hit.shaftSound != nil {
		s.playPending(*hit.shaftSound)
	}
	s.tellWatchers(hit.w, hit.watchers, []outbound{{id: protocol.IDPlayEntityMetadata, data: hit.health}})
	for _, t := range hit.effects {
		s.tellSplashMob(hit.w, t)
	}
	if hit.victimID != 0 && !hit.refused {
		thrown := rules.LootEntity{Type: hit.direct}
		blow := advancement.Blow{Dealt: hit.dealt, Taken: hit.taken, Type: hit.damageType, Indirect: true,
			Attacker: s.entityLoot(hit.w, hit.causeID), Direct: func() rules.LootEntity { return thrown }}
		victim := advancement.Entity{Loot: s.lazyMobLoot(hit.w, hit.victimID), Blow: &blow}
		s.arrowHitAdvancements(s.entityClient(hit.shooter), hit.killed, hit.weapon, &victim)
	}
	if hit.thorns.mob == nil {
		return
	}
	if shooter := s.clientByEntityID(hit.shooter); shooter != nil && shooter.theWorld() == hit.w {
		shooter.thornsFromMob(hit.w, hit.thorns, syncVelocityAfterTravel)
	}
}

func tellArrowRemovals(s *Server, removals map[*world.World][]int32) {
	for w, ids := range removals {
		s.broadcastWorld(w, protocol.IDPlayRemoveEntities, removeEntitiesPayload(ids))
	}
}

type arrowOutcome uint8

const (
	arrowFliesOn arrowOutcome = iota
	arrowSpent
	arrowRefused
	arrowDeflects
	arrowChannels
)

func landedOutcome(it *arrowEntity) arrowOutcome {
	if it.arrow.Trident {
		return arrowChannels
	}
	return arrowSpent
}

func refusedOutcome(it *arrowEntity) arrowOutcome {
	if it.arrow.Trident {
		return arrowDeflects
	}
	return arrowRefused
}

func (fx *arrowEffects) settle(s *Server, w *world.World, it *arrowEntity, hitSound registry.Sound, out arrowOutcome) {
	switch out {
	case arrowSpent:
		s.playPending(arrowHitSound(w, it.arrow, hitSound))
		s.spendArrow(it)
	case arrowRefused:
		fx.refused = append(fx.refused, it)
	case arrowChannels:
		fx.landChanneling(it)
		fx.tridentBounces = append(fx.tridentBounces, it)
	case arrowDeflects:
		fx.tridentBounces = append(fx.tridentBounces, it)
	}
}

func (s *Server) arrowFrameOutcome(hit arrowFrameHit) arrowOutcome {
	if !s.arrowHitFrame(hit) {
		return refusedOutcome(hit.arrow)
	}
	return landedOutcome(hit.arrow)
}

func (s *Server) arrowStandOutcome(hit arrowStandHit) arrowOutcome {
	landed, wasRefused := s.arrowHitArmorStand(hit)
	switch {
	case wasRefused:
		return refusedOutcome(hit.arrow)
	case !landed:
		return arrowFliesOn
	}
	return landedOutcome(hit.arrow)
}

type arrowCrystalHit struct {
	hitSound registry.Sound
	crystalProjectileHit
	arrow *arrowEntity
}

func (s *Server) arrowCrystalOutcome(hit arrowCrystalHit) arrowOutcome {
	landed, wasRefused := s.projectileHitEndCrystal(hit.crystalProjectileHit)
	switch {
	case wasRefused:
		return refusedOutcome(hit.arrow)
	case !landed:
		return arrowFliesOn
	}
	return landedOutcome(hit.arrow)
}

func (s *Server) arrowKnotOutcome(hit arrowKnotHit) arrowOutcome {
	if s.arrowHitKnot(hit) {
		return arrowSpent
	}
	return arrowRefused
}

func (s *Server) arrowBoatOutcome(hit boatProjectileBlow) arrowOutcome {
	if !s.boatProjectileHit(hit) {
		return arrowFliesOn
	}
	return landedOutcome(hit.arrow)
}

func (s *Server) arrowPaintingOutcome(hit paintingHit) arrowOutcome {
	if !s.hitPainting(hit) {
		return refusedOutcome(hit.arrow)
	}
	return landedOutcome(hit.arrow)
}

func (s *Server) arrowCushionOutcome(hit cushionProjectileHit) arrowOutcome {
	if !s.projectileHitCushion(hit) {
		return refusedOutcome(hit.arrow)
	}
	return landedOutcome(hit.arrow)
}

func (s *Server) arrowPlayerOutcome(hit arrowPlayerHit) arrowOutcome {
	shooterID, shooterKiller, shooterClient := hit.shooterOf()
	damageType := rules.DamageTypeArrow
	if hit.arrow.arrow.Trident {
		damageType = rules.DamageTypeTrident
	}
	damage := hit.damage
	if shooterClient == nil && shooterID != 0 && s.mobByEntityID(hit.w, shooterID) != nil {
		damage = rules.ScaledWithDifficulty(damage, hit.w.Difficulty())
	}
	directType := int32(protocol.EntityTypeArrow)
	if hit.arrow.arrow.Trident {
		directType = protocol.EntityTypeTrident
	}
	cause := &damageCause{entityID: shooterID, x: hit.x, y: hit.y, z: hit.z, killer: shooterKiller, directID: hit.arrow.arrow.ID + 1, directType: arrowTypeName(hit.arrow), directBurning: hit.igniteTicks > 0,
		directIsSource: shooterID == 0,
		directName:     s.directNameOf(shooterKiller, directType, hit.arrow.uuid, hit.custom),
		weapon:         hit.arrow.arrow.Weapon,
		piercing:       hit.arrow.piercingHit,
		flying:         true, flightVX: hit.vx, flightVY: hit.vy, flightVZ: hit.vz}
	priorFire := hit.victim.player.Vitals().FireTicks
	if hit.igniteTicks > 0 {
		hit.victim.igniteForTicksBy(hit.igniteTicks, pluginEntity{id: hit.arrow.uuid})
	}
	punch := rules.EnchantedKnockback(hit.arrow.arrow.Weapon, &rules.EnchContext{
		DamageType:     damageType,
		Victim:         protocol.EntityTypePlayer,
		DirectAttacker: directType,
	}, 0)
	landedHit, softened := hit.victim.hurt(damage, damageType, cause)
	if landedHit {
		hit.victim.arrowKnockbackBy(hit.w, hit.arrow.uuid, hit.vx, hit.vz, punch, !softened, syncVelocityAfterTravel)
		for _, in := range hit.effects {
			hit.victim.effectCause = effect.CauseArrow
			hit.victim.AddEffect(in)
		}
		s.thornsOnOwner(hit.w, hit.victim, shooterID, damageType, directType)
		if shooterClient != nil {
			s.arrowsMu.Lock()
			killed := hit.arrow.killedByArrow(hit.victim.player.Vitals().Health <= 0, "minecraft:player")
			s.arrowsMu.Unlock()
			s.arrowHitAdvancements(shooterClient, killed, hit.arrow.arrow.Weapon, nil)
		}
		if hit.arrow.arrow.Trident {
			return landedOutcome(hit.arrow)
		}
		if !hit.arrow.piercingHit {
			hit.victim.player.UpdateVitals(func(v *player.Vitals) { v.ArrowCount++ })
		}
		if shooterClient != nil && shooterClient != hit.victim {
			shooterClient.send(protocol.IDPlayGameEvent,
				gameEventPayload(protocol.GameEventArrowHit, 0))
		}
		return arrowSpent
	}
	if hit.arrow.arrow.Trident {
		return arrowDeflects
	}
	hit.victim.player.UpdateVitals(func(v *player.Vitals) { v.FireTicks = priorFire })
	return arrowRefused
}

func (fx *arrowEffects) bounceRefused(s *Server) {
	s.arrowsMu.Lock()
	for _, it := range fx.refused {
		it.arrow.Bounce(it.w)
		it.needsSync = true
	}
	s.arrowsMu.Unlock()
}

func (s *Server) deflectTrident(it *arrowEntity) {
	if !it.look.silent {
		s.broadcastSoundID(it.w, registry.SoundItemTridentHit, protocol.SoundCategoryNeutral,
			it.arrow.X, it.arrow.Y, it.arrow.Z, 1.0, 1.0)
	}
	s.arrowsMu.Lock()
	it.arrow.TridentDeflect(it.w)
	it.needsSync = true
	s.arrowsMu.Unlock()
}

func (s *Server) dropOrphanedTrident(it *arrowEntity) {
	s.spawnItem(it.w, it.arrow.Weapon,
		it.arrow.X, it.arrow.Y+0.1, it.arrow.Z,
		(s.popRng.Float64()-0.5)*0.2, 0.2, (s.popRng.Float64()-0.5)*0.2,
		entity.BreakPickupDelay)
}
