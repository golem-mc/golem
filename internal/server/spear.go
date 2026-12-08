package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func (c *client) stab() {
	if c.player.GameMode() == protocol.GameModeSpectator {
		return
	}
	held := c.heldItem(protocol.HandMain)
	ticks := int(c.attackStrengthTicks.Load())
	attackSpeed := c.attackSpeed()
	if rules.CannotAttackWithItem(held, ticks, rules.StabChargeTolerance, attackSpeed) {
		return
	}
	pw, ok := registry.StackPiercingWeapon(held)
	if !ok {
		return
	}
	w := c.theWorld()
	pos := c.player.Position()
	minReach, maxReach, margin := rules.AttackReach(held, c.player.GameMode() == protocol.GameModeCreative, c.entityRange())
	lx, ly, lz := entity.LookVector(pos.Yaw, pos.Pitch)
	movement := c.player.KnownMovement()
	ray := entity.PiercingRay{
		EyeX: pos.X, EyeY: pos.Y + c.dims(c.player.Appearance().Pose).EyeHeight, EyeZ: pos.Z,
		LookX: lx, LookY: ly, LookZ: lz,
		MinReach: minReach, MaxReach: maxReach, Margin: margin,
		Forward: movement.X*lx + movement.Y*ly + movement.Z*lz,
	}

	players, mobs, hits := c.piercingTargets(w, ray)

	damageType := registry.StackDamageType(held)
	if damageType == 0 {
		damageType = rules.DamageTypePlayerAttack
	}
	strength := rules.AttackStrengthScale(ticks, attackSpeed)
	attackDamage := c.attackDamage()
	hitSomething := false
	for _, i := range hits {
		var hit bool
		if i < len(players) {
			hit = c.stabPlayer(players[i], held, pw, damageType, attackDamage, strength, true)
		} else {
			hit = c.stabMob(mobs[i-len(players)], held, pw, damageType, attackDamage, strength, true)
		}
		hitSomething = hitSomething || hit
	}
	for _, b := range c.piercingBodies(w, ray) {
		hitSomething = c.stabBody(b, held, pw, damageType, attackDamage, strength, true) || hitSomething
	}
	c.attackStrengthTicks.Store(0)
	c.postPiercingAttack(w, held)
	if hitSomething && pw.HitSound != registry.SoundNone {
		c.srv.broadcastSoundID(w,
			pw.HitSound, protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z, 1, 1)

	}
	if pw.Sound != registry.SoundNone {
		c.srv.broadcastSoundIDExcept(w, c,
			pw.Sound, protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z, 1, 1)

	}
	if c.swing.startIfAble(c.swingDuration(registry.StackAttackAnimation(held))) {
		c.srv.broadcastExcept(c, protocol.IDPlaySwingAnimation, swingAttackArm(c.player, held))
	}
}

func inPiercingRange(r entity.PiercingRay, b entity.AABB) bool {
	minX, minY, minZ, maxX, maxY, maxZ := b.Corners()
	dx := r.EyeX - min(max(r.EyeX, minX), maxX)
	dy := r.EyeY - min(max(r.EyeY, minY), maxY)
	dz := r.EyeZ - min(max(r.EyeZ, minZ), maxZ)
	reach := r.MaxReach + max(0, r.Forward) + r.Margin
	return dx*dx+dy*dy+dz*dz <= reach*reach
}

func piercingChunkArea(r entity.PiercingRay) (chunkArea, bool) {
	far := r.MaxReach + max(0, r.Forward)
	fromX, fromZ := r.EyeX+r.LookX*r.MinReach, r.EyeZ+r.LookZ*r.MinReach
	toX, toZ := r.EyeX+r.LookX*far, r.EyeZ+r.LookZ*far
	padding := max(0, r.Margin) + entity.PiercingMobPadding
	bounds := [6]float64{
		min(fromX, toX) - padding, 0, min(fromZ, toZ) - padding,
		max(fromX, toX) + padding, 0, max(fromZ, toZ) + padding,
	}
	return smallChunkArea(&bounds)
}

func (c *client) piercingTargets(w *world.World, ray entity.PiercingRay) (players []*client, mobs []*mobEntity, hits []int) {
	pvp := c.theWorld().BoolRule(world.RulePvp)
	mount, boat, cart := c.mount.Load(), c.vehicle.Load(), c.minecart.Load()
	var boxes []entity.AABB
	c.srv.mu.RLock()
	for _, v := range c.srv.clients {
		if v == c || !pvp || v.theWorld() != w || v.player.Vitals().Dead ||
			v.player.GameMode() == protocol.GameModeSpectator ||
			!c.srv.scoreboard.CanHarm(v.player.Name, c.player.Name) {
			continue
		}
		if mount != nil && v.mount.Load() == mount || boat != nil && v.vehicle.Load() == boat ||
			cart != nil && v.minecart.Load() == cart {
			continue
		}
		box := entity.NewAABB(v.Box())
		if !inPiercingRange(ray, box) {
			continue
		}
		players = append(players, v)
		boxes = append(boxes, box)
	}
	c.srv.mu.RUnlock()
	addMob := func(ent *mobEntity) {
		if ent == nil {
			return
		}
		m := ent.mob
		if m.Dead || m.Invulnerable {
			return
		}
		if mount != nil && (ent == mount || m.Vehicle == mount.mob || mount.mob.Vehicle == m) ||
			boat != nil && ent.vehicle == boat || cart != nil && ent.cart == cart {
			return
		}
		box := entity.NewAABB(m.BlastBox())
		if !inPiercingRange(ray, box) {
			return
		}
		mobs = append(mobs, ent)
		boxes = append(boxes, box)
	}
	h := c.srv.herdOf(w)
	c.srv.mobsMu.Lock()
	if len(h.book) != 0 {
		if area, indexed := piercingChunkArea(ray); indexed {
			h.mobsInArea(area, true, func(m *entity.Mob) bool {
				if len(h.widePiercingBodies) == 0 || !m.MayExceedPiercingPadding() {
					addMob(h.record(m))
				}
				return true
			})
			for _, m := range h.widePiercingBodies {
				addMob(h.record(m))
			}
		} else {
			for _, ent := range h.book {
				addMob(ent)
			}
		}
	}
	c.srv.mobsMu.Unlock()

	return players, mobs, entity.PiercingHits(w, ray, boxes)
}

type stabBody struct {
	id, typeID int32
	box        entity.AABB
	hurt       func(damage float64) bool

	push func(x, y, z float64)
}

func addStabBodies[B comparable, S any](s *Server, k *trackedKind[B, S], w *world.World, add func(B)) {
	mu := k.lock(s)
	mu.Lock()
	defer mu.Unlock()
	for b := range k.bodies(s) {
		if k.world(b) == w {
			add(b)
		}
	}
}

func (c *client) piercingBodies(w *world.World, ray entity.PiercingRay) []stabBody {
	s := c.srv
	creative := c.player.GameMode() == protocol.GameModeCreative
	ownBoat, ownCart := c.vehicle.Load(), c.minecart.Load()
	var bodies []stabBody
	var boxes []entity.AABB
	add := func(b stabBody) {
		if inPiercingRange(ray, b.box) {
			bodies = append(bodies, b)
			boxes = append(boxes, b.box)
		}
	}
	s.boatsMu.Lock()
	for _, it := range s.boats {
		if it.w != w || it.boat.Dead || it == ownBoat {
			continue
		}
		add(stabBody{id: it.boat.ID, typeID: it.entityTypeID(), box: entity.NewAABB(it.boat.Box()),
			hurt: func(damage float64) bool {
				landed, metadata := s.boatHurt(it, damage, registry.DamageTypeSpear, creative, c.player.EntityID)
				if metadata != nil {
					s.broadcastWorld(w, protocol.IDPlayEntityMetadata, metadata)
				}
				return landed
			},
			push: func(x, y, z float64) { s.pushBoat(it, x, y, z) }})
	}
	s.boatsMu.Unlock()
	s.minecartsMu.Lock()
	for _, it := range s.minecarts {
		if it.w != w || it.cart.Dead || it == ownCart {
			continue
		}
		add(stabBody{id: it.cart.ID, typeID: it.entityTypeID(), box: entity.NewAABB(it.cart.Box()),
			hurt: func(damage float64) bool {
				return s.minecartHurtBy(it, w, damage, creative, entity.TNTCartHit{OwnerID: c.player.EntityID})
			},
			push: func(x, y, z float64) { s.pushMinecart(it, x, y, z) }})
	}
	s.minecartsMu.Unlock()
	s.endCrystalsMu.Lock()
	for _, ent := range s.endCrystals {
		if ent.w != w || ent.crystal.Dead || ent.crystal.Invulnerable {
			continue
		}
		id := ent.crystal.ID
		add(stabBody{id: id, typeID: protocol.EntityTypeEndCrystal, box: entity.NewAABB(ent.crystal.BlastBox()),
			hurt: func(float64) bool {
				s.endCrystalsMu.Lock()
				ent := endCrystalTracker.byIDLocked(s, w, id)
				if ent != nil && s.entityDamageListened() {
					uid := ent.uuid
					s.endCrystalsMu.Unlock()
					if _, ok := s.askNonlivingDamage(w, uid, registry.DamageTypeSpear, &damageCause{entityID: c.player.EntityID}, 1); !ok {
						return false
					}
					s.endCrystalsMu.Lock()
					ent = endCrystalTracker.byIDLocked(s, w, id)
				}
				if ent == nil {
					s.endCrystalsMu.Unlock()
					return false
				}
				endCrystalTracker.removeLocked(s, ent)
				s.endCrystalsMu.Unlock()
				s.destroyEndCrystal(ent, c.player.EntityID)
				s.explodeEndCrystal(ent, c.player.EntityID, c.player.Name, c.player.UUID)
				return true
			}})
	}
	s.endCrystalsMu.Unlock()
	addStabBodies(s, &standTracker, w, func(ent *armorStandEntity) {
		if ent.stand.Dead || ent.stand.Marker {
			return
		}
		id := ent.stand.ID
		add(stabBody{id: id, typeID: protocol.EntityTypeArmorStand, box: entity.NewAABB(ent.stand.BlastBox()),
			hurt: func(float64) bool { return c.attackArmorStand(id) }})
	})
	addStabBodies(s, &mannequinTracker, w, func(ent *mannequinEntity) {
		if ent.mannequin.Dead {
			return
		}
		add(stabBody{id: ent.mannequin.ID, typeID: protocol.EntityTypeMannequin, box: entity.NewAABB(ent.mannequin.BlastBox()),
			hurt: func(damage float64) bool {
				_, landed := s.hurtMannequinFx(ent, damage, registry.DamageTypeSpear, c.player.EntityID+1, c.player.EntityID+1, nil, creative, nil)
				return landed
			}})
	})
	addStabBodies(s, &paintingTracker, w, func(p *paintingEntity) {
		id := p.id
		add(stabBody{id: id, typeID: protocol.EntityTypePainting, box: entity.NewAABB(p.minX, p.minY, p.minZ, p.maxX, p.maxY, p.maxZ),
			hurt: func(float64) bool { return c.attackPainting(id) }})
	})
	addStabBodies(s, &frameTracker, w, func(f *frameEntity) {
		id, typeID := f.id, int32(protocol.EntityTypeItemFrame)
		if f.glow {
			typeID = protocol.EntityTypeGlowItemFrame
		}
		add(stabBody{id: id, typeID: typeID, box: entity.NewAABB(f.minX, f.minY, f.minZ, f.maxX, f.maxY, f.maxZ),
			hurt: func(float64) bool { return c.attackItemFrame(id) }})
	})
	addStabBodies(s, &knotTracker, w, func(k *knotEntity) {
		id := k.id
		add(stabBody{id: id, typeID: protocol.EntityTypeLeashKnot, box: entity.NewAABB(knotTellOf(k).box()),
			hurt: func(float64) bool { return c.attackKnot(id) }})
	})
	addStabBodies(s, &fixtureTracker, w, func(ent *fixtureEntity) {
		if ent.dead || ent.kind != entity.FixtureInteraction {
			return
		}
		id := ent.id
		add(stabBody{id: id, typeID: protocol.EntityTypeInteraction, box: entity.NewAABB(entity.FixtureBox(ent.kind, ent.tag, ent.x, ent.y, ent.z)),
			hurt: func(float64) bool { return c.attackInteraction(id, false) }})
	})
	hits := entity.PiercingHits(w, ray, boxes)
	out := make([]stabBody, len(hits))
	for i, h := range hits {
		out[i] = bodies[h]
	}
	return out
}

func (c *client) stabBody(b stabBody, held protocol.ItemStack, pw registry.PiercingWeapon,
	damageType registry.DamageType, attackDamage, strength float64, dealsDamage bool) bool {
	ctx := c.attackEnchContext(damageType, b.typeID, nil)
	damage, magic := rules.StabDamage(held, &ctx, attackDamage, strength)
	landed := dealsDamage && b.hurt(damage)
	c.stabEndsSprint(pw)
	if pw.DealsKnockback && b.push != nil {
		yaw := float64(c.player.Position().Yaw)
		for _, k := range [...]float64{rules.StabKnockback,
			rules.AttackKnockback(rules.EnchantedKnockback(held, &ctx, c.attackKnockbackBase()), false)} {
			if k > 0 {
				b.push(rules.ExtraKnockbackPush(yaw, k))
			}
		}
	}
	if !rules.StabCountsAsHit(landed, pw.DealsKnockback) {
		return false
	}
	if magic > 0 {
		c.srv.broadcastWorld(c.theWorld(), protocol.IDPlayEntityAnimation,
			entityAnimationPayload(b.id, protocol.AnimationMagicCriticalHit))
	}
	c.exhaust(rules.AttackExhaustion)
	return true
}

func (c *client) postPiercingAttack(w *world.World, held protocol.ItemStack) {
	pos := c.player.Position()
	vitals := c.player.Vitals()
	user := rules.EnchUser{
		Riding:     c.vehicleKind() != "",
		FallFlying: c.player.Appearance().FallFlying,
		InWater:    c.waterAt(pos) != rules.Dry,
		IsPlayer:   true,
		GameMode:   [...]string{"survival", "creative", "adventure", "spectator"}[c.player.GameMode()],
		Food:       vitals.Food,
	}
	for _, a := range rules.PostPiercingAttack(held, user, pos.Yaw, pos.Pitch) {
		if a.Wear != 0 {
			c.wearHeld(protocol.HandMain, a.Wear)
		}
		if a.Exhaustion != 0 {
			c.exhaust(a.Exhaustion)
		}
		c.srv.applyPackEffects(w, a.Effect, a.Level, enchantTarget{uuid: c.player.UUID, name: c.player.Name, player: true, x: pos.X, y: pos.Y, z: pos.Z,
			width: playerWidth(c), height: playerHeight(c), entityID: c.player.EntityID})
		if a.HasImpulse {
			c.addVelocity(w, a.Impulse[0], a.Impulse[1], a.Impulse[2])
			c.player.UpdateVitals(func(v *player.Vitals) { rules.ApplyImpulseGrace(v, 10) })
		}
		if a.Sound.Name != "" || a.Sound.ID >= 0 {
			c.srv.broadcastSoundHolder(w, a.Sound, protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z, 1, 1)
		}
	}
}

type stabBlow struct {
	damageType registry.DamageType

	knockback bool
}

func (c *client) stabMob(ent *mobEntity, held protocol.ItemStack, pw registry.PiercingWeapon,
	damageType registry.DamageType, attackDamage, strength float64, hurts bool) bool {
	ctx := c.attackEnchContext(damageType, mobEntityType(ent.mob.Type), func() *rules.LootEntity { return c.srv.mobAttackLoot(ent) })
	damage, magic := rules.StabDamage(held, &ctx, attackDamage, strength)
	if !hurts {
		damage = 0
	}
	pos := c.player.Position()
	attacker := entity.Player{
		X: pos.X, Y: pos.Y, Z: pos.Z,
		Yaw:      float64(pos.Yaw),
		Pitch:    float64(pos.Pitch),
		EntityID: c.player.EntityID,
		UUID:     c.player.UUID,
		Huntable: true,
		Creative: c.player.GameMode() == protocol.GameModeCreative,
	}
	attacker = c.sized(attacker)
	c.srv.mobsMu.Lock()
	if ent.mob.Dead {
		c.srv.mobsMu.Unlock()
		return false
	}
	healthBefore := ent.mob.Health
	var pricks *rules.Killer
	if hurts && ent.mob.ThornsOut() {
		pricks = c.srv.mobKiller(ent)
	}
	extra := rules.AttackKnockback(rules.EnchantedKnockback(held, &ctx, c.attackKnockbackBase()), false)
	oldVX, oldVY, oldVZ, oldImpulse := ent.mob.VX, ent.mob.VY, ent.mob.VZ, ent.mob.Impulse
	var statuses sendList
	hurt, ink, laid, softened := landMobHurt(&statuses, ent, damage, attacker, extra, held, ctx,
		&stabBlow{damageType: damageType, knockback: pw.DealsKnockback})
	kb := c.srv.holdMobKnockback(ent, c.player.UUID, oldVX, oldVY, oldVZ, oldImpulse)
	var thorns mobThorns
	if laid && hurts {
		thorns = mobRetaliations(ent, &ctx, held)
	}
	mx, my, mz := ent.mob.X, ent.mob.Y, ent.mob.Z
	kind := ent.mob.Type
	_, lowY, _, _, highY, _ := ent.mob.BlastBox()
	dealt := healthBefore - ent.mob.Health
	resisted, absorbed := ent.mob.BlowResisted, ent.mob.BlowAbsorbed
	protection := c.srv.takeMobProtection()
	c.srv.mobsMu.Unlock()
	statuses.send()
	if kb != nil {
		vx, vy, vz := c.srv.applyMobKnockback(kb)
		if hurt != nil {
			hurt.vx, hurt.vy, hurt.vz = vx, vy, vz
		}
	}
	if pricks != nil {
		c.srv.guardianThorns(c, ent.mob.ID, mx, my, mz, pricks)
	}
	if laid {
		c.awardDamageStat(registry.CustomStatDamageDealtResisted, resisted)
		c.awardDamageStat(registry.CustomStatDamageDealtAbsorbed, absorbed)
	}
	if laid && hurts {
		self := c.LootEntity
		c.hurtEntityAdvancements(advancement.Entity{Loot: c.srv.mobLoot(ent), Blow: &advancement.Blow{
			Dealt: damage, Taken: dealt, Type: damageType, Attacker: self, Direct: self}})
	}
	c.stabEndsSprint(pw)

	w := c.theWorld()
	if laid {
		if softened {
			c.srv.sendInk(w, kind, ink)
		} else {
			hurt.damageType = damageType
			c.srv.broadcastMobHurt(w, hurt)
		}
		c.thornsFromMob(w, thorns, syncVelocityNow)
	}
	protection.tell()
	if !rules.StabCountsAsHit(laid, pw.DealsKnockback) {
		return false
	}
	c.stabFeedback(w, ent.mob.ID, held, magic, mx, (lowY+highY)/2, mz, dealt)
	return true
}

func (c *client) stabEndsSprint(pw registry.PiercingWeapon) {
	if pw.DealsKnockback {
		c.endSprintAfterKnockback(rules.StabKnockback)
	}
}

func (c *client) stabPlayer(victim *client, held protocol.ItemStack, pw registry.PiercingWeapon,
	damageType registry.DamageType, attackDamage, strength float64, hurts bool) bool {
	ctx := c.attackEnchContext(damageType, protocol.EntityTypePlayer, victimLoot(victim))
	damage, magic := rules.StabDamage(held, &ctx, attackDamage, strength)
	if !hurts {
		damage = 0
	}
	c.stabEndsSprint(pw)
	from := c.player.Position()
	healthBefore := victim.player.Vitals().Health
	var landed, softened bool
	if hurts {
		landed, softened = victim.hurt(damage, damageType, &damageCause{
			entityID: c.player.EntityID,
			x:        from.X, y: from.Y, z: from.Z,
			weapon:         held,
			killer:         &rules.Killer{Name: c.DisplayName(), Weapon: held},
			disableSeconds: disableSeconds(held),
			shove:          true,
		})
	}
	w := c.theWorld()
	if pw.DealsKnockback && landed && !softened {
		victim.knockbackFromPointExtraOnlyBy(w, c.player.UUID, float64(from.Yaw), rules.StabKnockback, syncVelocityNow)
	}
	if landed {
		c.srv.postAttack(w, attackBody{player: c}, attackBody{player: victim}, held, &ctx, syncVelocityNow)
	}
	if !rules.StabCountsAsHit(landed, pw.DealsKnockback) {
		return false
	}
	to := victim.player.Position()
	c.stabFeedback(w, victim.player.EntityID, held, magic,
		to.X, to.Y+playerHeight(victim)/2, to.Z, healthBefore-victim.player.Vitals().Health)
	return true
}

func (c *client) stabFeedback(w *world.World, targetID int32, held protocol.ItemStack, magic, x, y, z, dealt float64) {
	if magic > 0 {
		c.srv.broadcastWorld(w, protocol.IDPlayEntityAnimation,
			entityAnimationPayload(targetID, protocol.AnimationMagicCriticalHit))
	}
	c.wearHeld(protocol.HandMain, registry.StackDamagePerAttack(held))
	c.awardWeaponHit(held)
	c.damageDealt(w, x, y, z, dealt)
	c.exhaust(rules.AttackExhaustion)
}
