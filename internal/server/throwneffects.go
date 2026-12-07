package server

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type thrownEffects struct {
	hitAsks   []arrowHitAsk
	blockHits []arrowBlockHit
	travels   []portalTravel[*thrownEntity]
	gateways  []gatewayTouch
	track     trackSends

	tells   []thrownTell
	tellTo  []*client
	mobHits []thrownMobHit

	ownerHurts []ownerHurtMark

	skullHeals     []skullHeal
	paintingHits   []paintingHit
	cushionHits    []cushionProjectileHit
	frameHits      []arrowFrameHit
	standHits      []thrownStandHit
	boatHits       []boatProjectileBlow
	mannequinHits  []thrownMannequinHit
	knotHits       []arrowKnotHit
	crystalHits    []crystalProjectileHit
	redirects      []redirectTell
	windPlayerHits []windPlayerHit
	fireballs      fireballPass
	windBursts     []windBurst
	deflects       []breezeDeflect
	splashes       []projectileSplash
	fizzles        []burnSpot
	breaks         []thrownBreak
	targetHits     []targetBlockHit
	projectileHits []projectileBlockHit
	blockLandings  []thrownLanding
	bodyLandings   []projectileLanding
	shots          []projectileShot

	vanished   []*thrownEntity
	landings   []pearlLanding
	pearlHolds []*thrownEntity

	bubbles []bubbleSurface
}

func (fx *thrownEffects) takeBubbles(w *world.World, events []entity.ThrownEvent) []entity.ThrownEvent {
	return slices.DeleteFunc(events, func(ev entity.ThrownEvent) bool {
		if ev.Kind != entity.ThrownBubbleSurface {
			return false
		}
		fx.bubbles = append(fx.bubbles, bubbleSurface{w, int32(ev.X), int32(ev.Y), int32(ev.Z)})
		return true
	})
}

type thrownTell struct {
	data     [4][]byte
	power    []byte
	from, to int
}

var thrownTellIDs = [4]int32{protocol.IDPlayEntityPosition, protocol.IDPlayEntityMetadata,
	protocol.IDPlaySetEntityMotion, protocol.IDPlayTeleportEntity}

// Apply in packet order once the projectile and mob locks are released.
func (fx *thrownEffects) apply(s *Server) {
	fx.track.send()
	for i, id := range thrownTellIDs {
		for _, tell := range fx.tells {
			data := tell.data[i]
			if data == nil {
				continue
			}
			for _, c := range fx.tellTo[tell.from:tell.to] {
				if id == protocol.IDPlaySetEntityMotion && tell.power != nil {
					c.send(protocol.IDPlayBundleDelimiter, nil)
					c.send(id, data)
					c.send(protocol.IDPlayProjectilePower, tell.power)
					c.send(protocol.IDPlayBundleDelimiter, nil)
					continue
				}
				c.send(id, data)
			}
		}
	}
	applyEach(s, fx.bubbles, (*Server).sendBubbleSurface)
	applyEach(s, fx.splashes, (*Server).splashProjectile)
	applyEach(s, fx.fizzles, (*Server).fizzleVehicle)
	applyEach(s, fx.deflects, (*Server).playBreezeDeflect)
	applyEach(s, fx.ownerHurts, (*Server).noteOwnerHurt)
	applyEach(s, fx.mobHits, (*Server).tellThrownMobHit)
	applyEach(s, fx.redirects, (*Server).tellRedirect)
	applyEach(s, fx.skullHeals, (*Server).healSkullOwner)
	applyEach(s, fx.paintingHits, func(s *Server, hit paintingHit) { s.hitPainting(hit) })
	applyEach(s, fx.cushionHits, func(s *Server, hit cushionProjectileHit) { s.projectileHitCushion(hit) })
	applyEach(s, fx.frameHits, func(s *Server, hit arrowFrameHit) { s.arrowHitFrame(hit) })
	applyEach(s, fx.standHits, (*Server).thrownHitArmorStand)
	applyEach(s, fx.mannequinHits, (*Server).thrownHitMannequin)
	applyEach(s, fx.knotHits, func(s *Server, hit arrowKnotHit) { s.arrowHitKnot(hit) })
	applyEach(s, fx.crystalHits, func(s *Server, hit crystalProjectileHit) { _, _ = s.projectileHitEndCrystal(hit) })
	applyEach(s, fx.boatHits, func(s *Server, hit boatProjectileBlow) { s.boatProjectileHit(hit) })
	applyEach(s, fx.windPlayerHits, (*Server).windHitPlayer)
	// Release the entity locks before block hooks and run hooks before the blast.
	s.hitTargetBlocks(fx.targetHits)
	s.hitProjectileBlocks(fx.projectileHits)
	s.finishFireballs(&fx.fireballs)
	applyEach(s, fx.windBursts, (*Server).burstWindCharge)
	applyEach(s, fx.breaks, (*Server).breakThrown)
	applyEach(s, fx.blockLandings, (*Server).thrownLandEvent)
	applyEach(s, fx.shots, (*Server).projectileShootEvent)
	applyEach(s, fx.bodyLandings, (*Server).projectileLandEvent)
	applyEach(s, fx.vanished, (*Server).removeVanishedThrown)
	applyEach(s, fx.landings, (*Server).landPearl)
	applyEach(s, fx.pearlHolds, (*Server).followPearlHold)
	s.touchGateways(fx.gateways)
	applyEach(s, fx.travels, func(s *Server, tr portalTravel[*thrownEntity]) {
		it := tr.it
		if tr.kind == rules.PortalEnd && it.w.DimensionTypeName() == world.EndType && it.throwable.Kind == entity.ThrownEnderPearl {
			if owner := s.clientByUUID(it.ownerUUID); owner != nil && !owner.player.SeenCredits() {
				thrownTracker.putBack(s, it)
				return
			}
		}
		thrownTracker.crossPortalStanding(s, it, tr.kind, func(to *dimension, spot world.SpawnPos) *thrownEntity {
			twin := s.thrownTwinAt(it, to, standingAt(spot))
			if twin != nil {
				twin.portal = rules.EntityPortal{Cooldown: projectileCooldownTicks}
			}
			return twin
		}, func(twin *thrownEntity) {
			twin.throwable.OwnerID = s.resolveOwner(twin.ownerUUID)
			s.registerThrown(twin)
		})
	})
}

func (fx *thrownEffects) vanish(it *thrownEntity) bool {
	it.throwable.Dead = true
	fx.vanished = append(fx.vanished, it)
	return false
}

type thrownStandHit struct {
	arrowStandHit
	heal skullHeal
}

func (s *Server) thrownHitArmorStand(hit thrownStandHit) {
	if landed, _ := s.arrowHitArmorStand(hit.arrowStandHit); landed {
		s.healSkullOwner(hit.heal)
	}
}

type skullHeal struct {
	w      *world.World
	mob    int32
	player *client
}

func skullHealOf(tw *thrownWorld, it *thrownEntity) skullHeal {
	h := skullHeal{w: it.w, player: tw.bodies.clients[it.throwable.OwnerID]}
	if tw.bodies.mobs[it.throwable.OwnerID] != nil {
		h.mob = it.throwable.OwnerID
	}
	return h
}

func (s *Server) healSkullOwner(h skullHeal) {
	if h.mob != 0 {
		s.mobsMu.Lock()
		if ent := s.mobByEntityIDLocked(h.w, h.mob); ent != nil {
			ent.mob.Heal(entity.WitherSkullKillHeal)
		}
		s.mobsMu.Unlock()
	}
	if h.player != nil {
		h.player.changeEffects(func(v *player.Vitals, e *effect.Set, a *player.Attributes) []effect.Change {
			rules.Heal(v, e, a, entity.WitherSkullKillHeal)
			return nil
		})
	}
}

func (s *Server) tellThrownMobHit(hit thrownMobHit) {
	if hit.hurt.Status != 0 {
		s.tellWatchers(hit.w, hit.watchers, []outbound{{id: protocol.IDPlayEntityEvent, data: entityEventPayload(hit.victimID, hit.hurt.Status)}})
	}
	if hit.kb != nil {
		hit.vx, hit.vy, hit.vz = s.applyMobKnockback(hit.kb)
	}
	if !hit.hurt.Softened {
		s.tellWatchers(hit.w, hit.watchers, []outbound{
			{id: protocol.IDPlayDamageEvent, data: damageEventPayload(hit.victimID, hit.damageType, hit.causeID, hit.directID)},
			{id: protocol.IDPlaySetEntityMotion, data: entityVelocityPayload(hit.victimID, hit.vx, hit.vy, hit.vz)},
		})
		s.broadcastVoice(hit.w, hit.kind, hit.silent, hit.x, hit.y, hit.z, hit.sound, hit.volume, hit.pitch)
	}
	if hit.health != nil {
		s.tellWatchers(hit.w, hit.watchers, []outbound{{id: protocol.IDPlayEntityMetadata, data: hit.health}})
	}
	if hit.award {
		thrown := rules.LootEntity{Type: hit.direct}
		blow := advancement.Blow{Dealt: hit.dealt, Taken: hit.taken, Type: hit.damageType, Indirect: true,
			Attacker: s.entityLoot(hit.w, hit.causeID), Direct: func() rules.LootEntity { return thrown }}
		s.arrowHitAdvancements(s.entityClient(hit.causeID-1), nil, protocol.ItemStack{}, &advancement.Entity{Loot: s.lazyMobLoot(hit.w, hit.victimID), Blow: &blow})
	}
}

func (s *Server) windHitPlayer(hit windPlayerHit) {
	w := hit.victim.theWorld()
	damage := hit.damage
	if hit.ownerMob {
		damage = rules.ScaledWithDifficulty(damage, w.Difficulty())
	}
	killer := s.entityKiller(w, hit.ownerID)
	if landed, softened := hit.victim.hurt(damage, rules.DamageTypeWindCharge, &damageCause{
		entityID: hit.ownerID, directID: hit.id + 1, x: hit.x, y: hit.y, z: hit.z,
		killer: killer, directName: s.directNameOf(killer, hit.kind.EntityType(), hit.uuid, hit.custom),
		flying: true, flightVX: hit.vx, flightVZ: hit.vz}); landed {
		hit.victim.arrowKnockbackBy(w, hit.uuid, hit.vx, hit.vz, 0, !softened, syncVelocityAfterTravel)
		s.thornsOnOwner(w, hit.victim, hit.ownerID, rules.DamageTypeWindCharge, -1)
	}
}

func (s *Server) burstWindCharge(b windBurst) {
	if b.radius == 0 {
		b.radius = windChargeRadius
	}
	knockback, directType, typeID := windChargeKnockback, "minecraft:wind_charge", int32(protocol.EntityTypeWindCharge)
	if b.breeze {
		knockback, directType, typeID = 1, "minecraft:breeze_wind_charge", protocol.EntityTypeBreezeWindCharge
	}
	killer := s.entityKiller(b.w, b.ownerID)
	s.broadcastWorld(b.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{b.id}))
	s.runExplosion(blast{w: b.w, x: b.x, y: b.y, z: b.z, radius: b.radius,
		causeID: b.ownerID, causeKiller: killer, causeUUID: b.ownerUUID, directID: b.id,
		directType: directType, directName: s.directNameOf(killer, typeID, b.uuid, b.custom),
		interaction: rules.ExplosionTrigger, damageType: rules.DamageTypePlayerExplosion, rng: b.rng,
		directRemoved: &removedBody{id: b.uuid, typ: registry.EntityType(typeID)},
		breezeBurst:   b.breeze, harmless: true, knockbackScale: knockback, burst: true, blockResist: windChargeResistanceOf(b.w)})
}

func (s *Server) breakThrown(br thrownBreak) {
	switch {
	case br.kind == entity.ThrownExperienceBottle:
		s.broadcastLevelEvent(br.w, protocol.WorldEventPotionSplash,
			rules.BlockOf(br.x), rules.BlockOf(br.y), rules.BlockOf(br.z), thrownBottleColour)
		s.shatterSound(br, protocol.WorldEventPotionBreakSound)
		s.spawnOrbsDirected(br.w, br.x, br.y, br.z, br.dirX, br.dirY, br.dirZ, s.fireExpBottle(br))
	case br.kind.IsPotion():
		if br.potion != nil {
			s.shatterPotion(br)
		}
	default:
		s.broadcastWorld(br.w, protocol.IDPlayEntityEvent, entityEventPayload(br.id, protocol.EntityStatusDeath))
	}
	s.broadcastWorld(br.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{br.id}))
	chicks := br.chicks
	if br.kind == entity.ThrownEgg {
		chicks = s.fireEggThrow(br)
	}
	if chicks == 0 {
		return
	}
	dim := s.dimensionOfWorld(br.w)
	for range chicks {
		s.spawnMobArriving(dim, entity.TypeChicken, br.x, br.y, br.z, 0, nil, true, br.variant, false, func(e *mobEntity) {
			e.spawnReason = spawnReasonCode(plugin.SpawnEgg)
			e.mob.Yaw, e.mob.Pitch = br.yaw, 0
		})
	}
}

func (s *Server) shatterPotion(br thrownBreak) {
	shl := br.potion
	s.resolveSplash(br)
	applyEach(s, shl.mannequins, (*Server).landMannequinEffects)
	for _, ent := range shl.waterMannequins {
		s.douseMannequin(br.w, ent)
	}
	for _, id := range shl.waterStands {
		s.douseArmorStand(br.w, id)
	}
	for _, tell := range shl.mobs {
		s.tellSplashMob(br.w, tell)
	}
	for _, tell := range shl.players {
		s.landPlayerTell(tell)
	}
	for _, hit := range shl.instantHurts {
		s.tellThrownMobHit(hit)
	}
	for _, hit := range shl.waterHurts {
		s.tellThrownMobHit(hit)
	}
	shl.protection.tell()
	for _, douse := range shl.waterMobs {
		s.broadcastSoundPacketExcept(douse.w, nil, s.extinguishSound(mobSoundCategory(douse.kind), douse.x, douse.y, douse.z))
	}
	for _, c := range shl.waterPlayers {
		c.extinguishFire()
	}
	if shl.water && br.onBlock {
		s.dowseWaterFire(br.w, br.blockHit.X, br.blockHit.Y, br.blockHit.Z, br.blockHit.Face)
	}
	if shl.cloud != nil && s.lingeringAllowed(br) {
		cloud := s.newCloud(br.w, shl.cloudX, shl.cloudY, shl.cloudZ, shl.cloud, shl.colour, shl.contents, shl.durationScale, shl.ownerUUID)
		cloud.custom, cloud.look.customData = customNameOfStack(shl.stack), shl.stack.CustomData()
		cloudTracker.register(s, cloud)
	}
	event, sound := int32(protocol.WorldEventPotionSplash), int32(protocol.WorldEventPotionBreakSound)
	if shl.instant {
		event, sound = protocol.WorldEventPotionSplashInstant, protocol.WorldEventInstantPotionBreakSound
	}
	s.broadcastLevelEvent(br.w, event, rules.BlockOf(br.x), rules.BlockOf(br.y), rules.BlockOf(br.z), shl.colour)
	s.shatterSound(br, sound)
}

func (s *Server) shatterSound(br thrownBreak, event int32) {
	if !br.silent {
		s.broadcastLevelEvent(br.w, event, rules.BlockOf(br.x), rules.BlockOf(br.y), rules.BlockOf(br.z), 0)
	}
}

func (s *Server) landPlayerTell(tell splashPlayerTell) {
	w := tell.c.theWorld()
	for _, in := range tell.effects {
		if !registry.MobEffectOf(in.ID).Instant {
			tell.c.effectCause = effect.CauseSplashPotion
			tell.c.AddEffect(in)
			continue
		}
		saturated := false
		tell.c.player.UpdateBody(func(v *player.Vitals, _ *effect.Set, _ *player.Attributes) {
			saturated = rules.ApplyInstantSaturation(v, in)
		})
		if saturated {
			continue
		}
		amount, hurt := rules.InstantEffect(protocol.EntityTypePlayer, in.ID, in.Amplifier, tell.scale)
		if !hurt {
			tell.c.changeEffects(func(v *player.Vitals, e *effect.Set, a *player.Attributes) []effect.Change {
				rules.Heal(v, e, a, amount)
				return nil
			})
			continue
		}
		src := tell.src
		cause := &damageCause{entityID: src.ownerID, directID: src.bodyID + 1, killer: s.entityKiller(w, src.ownerID)}
		if src.ownerID == 0 {
			cause = &damageCause{posOnly: true, directID: src.bodyID + 1,
				directName: &protocol.Text{Translate: src.bodyName}}
		}
		cause.x, cause.z = src.bodyX, src.bodyZ
		if src.ownerMob {
			amount = rules.ScaledWithDifficulty(amount, w.Difficulty())
		}
		if landed, softened := tell.c.hurt(amount, rules.DamageTypeIndirectMagic, cause); landed && !softened {
			tell.c.knockbackFromPoint(w, src.bodyX, tell.c.player.Position().Y, src.bodyZ, syncVelocityAfterTravel)
		}
	}
}

func (s *Server) thrownLandEvent(l thrownLanding) {
	s.projectileLandEvent(blockProjectileLanding(l.w, l.hit, l.ownerUUID))
}

type shotMark struct{ shot bool }

func (m *shotMark) queue(shots *[]projectileShot, w *world.World, x, y, z float64, owner uuid.UUID) {
	if !m.shot {
		*shots = append(*shots, projectileShot{w, x, y, z, owner})
	}
	m.shot = true
}

type projectileShot struct {
	w         *world.World
	x, y, z   float64
	ownerUUID uuid.UUID
}

func (s *Server) projectileShootEvent(p projectileShot) {
	var ctx rules.GameEventContext
	if c := s.clientByUUID(p.ownerUUID); c != nil {
		ctx = c.gameEventContext(0)
	} else if p.ownerUUID != uuid.Nil {
		ctx.Mob = p.ownerUUID
	}
	s.gameEvent(p.w, rules.GameEventProjectileShoot, p.x, p.y, p.z, ctx)
}

type projectileLanding struct {
	w         *world.World
	x, y, z   float64
	state     uint16
	ownerUUID uuid.UUID
}

func blockProjectileLanding(w *world.World, hit entity.BlockHit, owner uuid.UUID) projectileLanding {
	return projectileLanding{w, float64(hit.X) + 0.5, float64(hit.Y) + 0.5, float64(hit.Z) + 0.5, hit.State, owner}
}

func (s *Server) projectileLandEvent(l projectileLanding) {
	s.gameEvent(l.w, rules.GameEventProjectileLand, l.x, l.y, l.z,
		rules.GameEventContext{Affected: l.state, Player: l.ownerUUID, ProjectileOwner: l.ownerUUID})
}

func (s *Server) removeVanishedThrown(it *thrownEntity) {
	s.broadcastWorld(it.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{it.throwable.ID}))
}
