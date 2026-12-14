package server

import (
	"cmp"
	"fmt"
	"github.com/golem-mc/golem/internal/server/advancement"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/scoreboard"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func (s *Server) directNameOf(killer *rules.Killer, typeID int32, id uuid.UUID, custom customName) *protocol.Text {
	if killer != nil {
		return nil
	}
	name := entityDisplayName(s.scoreboard, registry.EntityType(typeID).Name(), id, customNameText(custom.tag()))
	return &name
}

type damageCause struct {
	entityID int32

	nonLiving  bool
	sourceUUID uuid.UUID

	exploder *removedBody
	directID int32

	directUUID uuid.UUID

	directType string

	directBurning bool

	directIsSource bool
	x, y, z        float64

	weapon protocol.ItemStack
	killer *rules.Killer

	directName     *protocol.Text
	disableSeconds float32

	piercing bool

	flying                       bool
	flightVX, flightVY, flightVZ float64

	posOnly, eventPos bool

	noEvent bool

	player, creative bool

	blocked bool

	shieldAsked bool

	shove bool
}

const clientLoadTicks = 60

func (c *client) clientLoaded() bool {
	return !c.awaitingRespawn.Load() && c.loadTicks.Load() <= 0
}

func (c *client) hurt(amount float64, damageType registry.DamageType, cause *damageCause) (landed, softened bool) {
	return c.hurtFalling(amount, damageType, cause, c.player.Vitals().FallDistance)
}

func (c *client) hurtFalling(amount float64, damageType registry.DamageType, cause *damageCause, fall float64) (landed, softened bool) {
	original := amount
	if !c.clientLoaded() {
		return false, false
	}
	throughMode := rules.InvulnerabilityBypassed(damageType)
	if v := c.player.Vitals(); v.Dead || ((rules.ModeInvulnerable(v.GameMode) || c.carriedInvulnerable()) && !throughMode) {
		return false, false
	}
	if gate := rules.DamageRuleGate(damageType); gate != world.RuleUnknown && !c.theWorld().BoolRule(gate) {
		return false, false
	}
	effects := c.player.Effects()
	if rules.FireImmune(effects, damageType) {
		return false, false
	}
	if rules.ImmuneToDamage(c.enchPieces(), c.hurtEnchContext(damageType, damageIsDirect(cause))) {
		return false, false
	}
	if attacker := c.playerBlow(cause); attacker != nil &&
		(!c.theWorld().BoolRule(world.RulePvp) || !c.srv.scoreboard.CanHarm(c.player.Name, attacker.player.Name)) {
		return false, false
	}
	c.removeEntitiesOnShoulder()
	if amount == 0 {
		return false, false
	}
	blocked, blockSound := c.shieldBlocks(damageType, cause, amount)
	amount -= blocked
	if cause != nil {
		cause.shieldAsked = true
		cause.blocked = blocked > 0
	}
	c.awardDamageStat(registry.CustomStatDamageBlockedByShield, blocked)
	c.stopSleeping(true, true)
	if damageType.InTag(registry.DamageTypeTagIDDamagesHelmet) && c.hurtHelmet(amount, damageType) {
		amount *= 0.75
	}
	full := amount
	if r := c.srv.plugins; r != nil && r.Has(pluginruntime.EntityDamage) && (cause == nil || !cause.noEvent) {
		var ok bool
		if full, ok = c.pluginDamage(full, damageType, cause, effects); !ok {
			return false, false
		}
	}
	var fresh bool
	responsible, setResponsible := c.srv.playerResponsible(c.theWorld(), causeEntityID(cause))
	c.player.UpdateVitals(func(v *player.Vitals) {
		if v.Dead || (rules.ModeInvulnerable(v.GameMode) && !throughMode) {
			return
		}
		if v.InvulnerableTicks > 0 {
			if full <= v.LastHurt {
				return
			}
			amount = full - v.LastHurt
			softened = true
		} else {
			amount = full
			v.InvulnerableTicks = rules.HurtInvulnerableTicks
			v.HurtTime = rules.HurtInvulnerableTicks
			fresh = true
		}
		v.LastHurt = full
		if setResponsible {
			v.LastHurtByPlayer, v.LastHurtByPlayerAge = responsible, v.AgeTicks
		}
		landed = blocked == 0 || full > 0
		if landed {
			v.LastHurtNoWolfRetaliation = damageType.InTag(registry.DamageTypeTagIDNoWolfRetaliation)
		}
		if id := causeEntityID(cause); id != 0 && !damageType.InTag(registry.DamageTypeTagIDNoAnger) {
			v.LastHurtBy, v.LastHurtByAge = id-1, v.AgeTicks
		}
	})
	if !landed {
		if fresh && blocked > 0 {
			c.hurtAdvancements(damageType, cause, original, 0, true)
			c.playShieldBlock(blockSound)
			c.playHurtSound(damageType.Info().Effects.PlayerHurtSound())
		}
		return false, false
	}
	amount = c.armourAbsorb(amount, damageType, damageIsDirect(cause), effects, causeWeapon(cause), false)

	var died bool
	var tick int
	var absorbed float64
	c.player.UpdateVitals(func(v *player.Vitals) {
		if v.Dead || (rules.ModeInvulnerable(v.GameMode) && !throughMode) {
			return
		}
		tick = v.AgeTicks
		absorbed = amount
		amount = rules.AbsorbDamage(v, amount)
		absorbed -= amount
		if amount != 0 {
			rules.Exhaust(v, rules.DamageExhaustion(damageType))
		}
		v.Health = math.Max(0, v.Health-amount)
		if v.Health == 0 {
			v.Dead = true
			v.DeathTime = 0
			died = true
		}
	})
	c.awardDamageStat(registry.CustomStatDamageAbsorbed, absorbed)
	if amount != 0 {
		c.awardDamageStat(registry.CustomStatDamageTaken, amount)
	}
	if amount > 0 {
		entry := rules.CombatEntry{DamageType: damageType, Damage: amount, FallDistance: fall}
		if cause != nil {
			entry.Attacker = cause.killer
			entry.NonLiving = cause.nonLiving
			if entry.Attacker == nil && cause.directName != nil {
				entry.Attacker, entry.DirectOnly = &rules.Killer{Name: *cause.directName}, true
			}
			entry.AttackerID = causeEntityID(cause)
		}
		c.recordCombat(tick, entry)
	}
	pos := c.player.Position()
	if amount != 0 {
		c.srv.gameEvent(c.theWorld(), rules.GameEventEntityDamage, pos.X, pos.Y, pos.Z, c.gameEventContext(0))
	}
	dying := died
	if died && c.checkTotemDeathProtection(damageType) {
		died = false
	}
	c.sendHealth(c.player.Vitals())
	c.infestedHurt()
	if !softened {
		direct := causeEntityID(cause)
		wireCause := direct
		if cause != nil && cause.directID != 0 {
			direct = cause.directID
			if cause.directIsSource {
				wireCause = direct
			}
		}
		if blocked > 0 {
			c.playShieldBlock(blockSound)
		} else {
			c.srv.broadcastWorld(c.theWorld(), protocol.IDPlayDamageEvent,
				damageEventPayloadAt(c.player.EntityID, damageType, wireCause, direct, damageEventPos(cause)))
		}
		if blocked == 0 && !damageType.InTag(registry.DamageTypeTagIDNoKnockback) {
			c.send(protocol.IDPlayHurtAnimation,
				hurtAnimationPayload(c.player.EntityID, hurtYaw(c, cause)))
		}
		switch {
		case died:
			c.playHurtSound(registry.SoundEntityPlayerDeath)
		case !dying:
			c.playHurtSound(damageType.Info().Effects.PlayerHurtSound())
		}
	}
	if died {
		c.player.UpdateVitals(func(v *player.Vitals) { v.FallDistance = 0 })
		// Release combatMu before resolving attackers, which takes s.mu.
		c.combatMu.Lock()
		ids := c.combat.Attackers()
		c.combatMu.Unlock()
		live := make(map[int32]bool, len(ids))
		for _, id := range ids {
			live[id] = c.srv.attackerAlive(c, id-1, c.theWorld())
		}
		alive := func(id int32) bool { return live[id] }
		credit, creditKiller, remembered := c.srv.rememberedPlayer(c)
		c.combatMu.Lock()
		message := c.combat.DeathMessageAlive(c.DisplayName(), tick, creditKiller, remembered, alive)
		var creditID int32
		if e := c.combat.KillCredit(tick, creditKiller, remembered, alive); e != nil {
			creditID = e.AttackerID
		}
		change := c.combat.End(tick)
		c.combatPending.Store(false)
		c.combatMu.Unlock()
		c.die(message, damageType, cause)
		credited := false
		blow := c.srv.blowOf(c.theWorld(), damageType, cause, 0, 0, false)
		var killer advancement.Entity
		if k := credit; k != nil {
			k.scoreKill(c.scoreHolder(), true)
			k.killedEntityAdvancements(advancement.Entity{Loot: c.LootEntity, Blow: &blow})
			killer = advancement.Entity{Loot: k.LootEntity}
			c.awardStat(player.Stat{Type: registry.StatTypeKilledBy, Key: int32(registry.EntityTypePlayer)}, 1)
			credited = true
		} else if remembered && c.player.Vitals().LastHurtByPlayer == c.player.UUID {
			c.awardStat(player.Stat{Type: registry.StatTypeKilledBy, Key: int32(registry.EntityTypePlayer)}, 1)
		} else if mob := c.srv.mobByEntityID(c.theWorld(), creditID-1); creditID != 0 && mob != nil {
			if mob.mob.IsWither() {
				c.srv.witherRoseLeft(witherRose{w: c.theWorld(), x: pos.X, y: pos.Y, z: pos.Z})
			}
			c.awardStat(player.Stat{Type: registry.StatTypeKilledBy, Key: int32(mob.mob.Type)}, 1)
			killer = advancement.Entity{Loot: c.srv.mobLoot(mob)}
			credited = true
		}
		if credited {
			killer.Blow = &blow
			c.killedByEntityAdvancements(killer)
		}
		c.sendCombatChange(change)
	}
	c.hurtAdvancements(damageType, cause, original, amount, blocked > 0)
	return true, softened
}

func (s *Server) playerResponsible(w *world.World, causeID int32) (id uuid.UUID, set bool) {
	if causeID == 0 {
		return uuid.Nil, false
	}
	if k := s.entityClient(causeID - 1); k != nil {
		return k.player.UUID, true
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if ent := s.mobByEntityIDLocked(w, causeID-1); ent != nil && ent.mob.Type == entity.TypeWolf && ent.mob.Tamable.Tame {
		return ent.mob.Tamable.Owner, true
	}
	return uuid.Nil, false
}

// Exclude the victim from kill credit lookup. Vanilla can return the victim.
func (s *Server) rememberedPlayer(victim *client) (k *client, killer *rules.Killer, remembered bool) {
	v := victim.player.Vitals()
	if v.LastHurtByPlayer == uuid.Nil || v.AgeTicks-v.LastHurtByPlayerAge > 100 {
		return nil, nil, false
	}
	k = s.clientByUUID(v.LastHurtByPlayer)
	if k == nil || k == victim {
		return nil, nil, true
	}
	return k, &rules.Killer{Name: k.DisplayName(), Weapon: k.heldItem(protocol.HandMain)}, true
}

func (s *Server) attackerAlive(victim *client, entityID int32, w *world.World) bool {
	if k := s.entityClient(entityID); k != nil {
		return k != victim && !k.player.Vitals().Dead
	}
	return s.mobByEntityID(w, entityID) != nil
}

func (c *client) awardDamageStat(key registry.CustomStat, damage float64) {
	if damage > 0 && damage < math.MaxFloat32/1e3 {
		c.awardStat(player.Custom(key), rules.DamageStat(damage))
	}
}

func (c *client) recordCombat(tick int, entry rules.CombatEntry) {
	c.combatMu.Lock()
	climbed, cell := c.hasLastClimbable, c.lastClimbable
	c.combatMu.Unlock()
	switch {
	case climbed:
		entry.Location = rules.BlockFallLocation(c.theWorld().BlockAt(cell[0], cell[1], cell[2]))
	case c.waterAt(c.player.Position()) != rules.Dry:
		entry.Location = rules.FallLocationWater
	}
	c.combatMu.Lock()
	change := c.combat.Record(tick, entry)
	c.combatPending.Store(true)
	c.combatMu.Unlock()
	c.sendCombatChange(change)
}

func (c *client) sendCombatChange(change rules.CombatChange) {
	if change.Ended {
		c.send(protocol.IDPlayCombatEnd, combatEndPayload(change.Duration))
	}
	if change.Entered {
		c.send(protocol.IDPlayCombatEnter, nil)
	}
}

func (c *client) endCombat() rules.CombatChange {
	tick := c.player.Vitals().AgeTicks
	c.combatMu.Lock()
	defer c.combatMu.Unlock()
	c.combatPending.Store(false)
	return c.combat.End(tick)
}

func (c *client) playerBlow(cause *damageCause) *client {
	if cause == nil || cause.posOnly {
		return nil
	}
	return c.srv.entityClient(cause.entityID)
}

func (c *client) checkTotemDeathProtection(damageType registry.DamageType) bool {
	if !c.totemAllowed(damageType) {
		return false
	}
	var payload []byte
	var death []registry.ConsumeEffect
	var saved bool
	var totem protocol.ItemStack
	c.player.Inventory(func(inv *player.Inventory) {
		hand, effects := rules.TotemHand(damageType,
			inv.Slots[rules.SlotOfHand(inv, protocol.HandMain)], inv.Slots[player.OffHandSlot])
		if hand < 0 {
			return
		}
		saved = true
		death = effects
		slot := rules.SlotOfHand(inv, hand)
		stack := inv.Slots[slot]
		totem = stack
		stack.Count--
		if stack.Count <= 0 {
			stack = protocol.ItemStack{}
		}
		inv.Set(slot, stack)
		payload = inv.WindowSlot(playerWindowID, int32(slot), stack)
	})
	if !saved {
		return false
	}
	c.awardItemStat(registry.StatTypeUsed, totem.ItemID, 1)
	c.usedTotemAdvancements(totem)
	c.useVibration(totem, rules.GameEventItemInteractFinish)
	c.send(protocol.IDPlayContainerSlot, payload)
	c.broadcastEquipment()
	c.player.UpdateVitals(func(v *player.Vitals) {
		v.Dead = false
		v.Health = 1
	})
	c.applyConsumeEffects(death)
	c.srv.broadcastWorld(c.theWorld(), protocol.IDPlayEntityEvent,
		entityEventPayload(c.player.EntityID, protocol.EntityStatusTotem))
	return true
}

func causeEntityID(cause *damageCause) int32 {
	if cause == nil || cause.posOnly {
		return 0
	}
	return cause.entityID + 1
}

func damageIsDirect(cause *damageCause) bool {
	if cause == nil || cause.posOnly {
		return true
	}
	return cause.directID == 0 || cause.directIsSource || cause.directID == cause.entityID+1
}

func meleeDamageType(held protocol.ItemStack) registry.DamageType {
	if d := registry.StackDamageType(held); d != 0 {
		return d
	}
	return rules.DamageTypePlayerAttack
}

func (c *client) hurtEnchContext(damageType registry.DamageType, direct bool) *rules.EnchContext {
	return &rules.EnchContext{DamageType: damageType, Direct: direct, Victim: protocol.EntityTypePlayer, BodyOf: victimLoot(c)}
}

func (c *client) attackEnchContext(damageType registry.DamageType, victimType int32, victim func() *rules.LootEntity) rules.EnchContext {
	ctx := rules.EnchContext{
		DamageType:     damageType,
		Direct:         true,
		Victim:         victimType,
		Attacker:       protocol.EntityTypePlayer,
		DirectAttacker: protocol.EntityTypePlayer,
	}
	c.bindLootBodies(&ctx, victim)
	return ctx
}

func causeWeapon(cause *damageCause) protocol.ItemStack {
	if cause == nil {
		return protocol.ItemStack{}
	}
	return cause.weapon
}

var armorSlotNames = [player.ArmorSlots]string{"head", "chest", "legs", "feet"}

func (c *client) armourAbsorb(damage float64, damageType registry.DamageType, direct bool, effects []effect.Instance, weapon protocol.ItemStack, dry bool) float64 {
	c.refreshAttributes(effects)
	var points, toughness float64
	c.player.Attributes(func(a *player.Attributes) {
		points, toughness = rules.ArmourValue(a)
	})
	var enchPieces []rules.EnchPiece
	var worn []slotWear
	bypassed := rules.ArmourBypassed(damageType)
	perPiece := rules.ArmourWearPerPiece(damage)
	var asked []int32
	if !dry && !bypassed {
		asked = c.askWear(perPiece, func(s protocol.ItemStack) bool { return registry.StackSparedHurtWear(s, damageType) },
			player.ArmorSlot, player.ArmorSlot+1, player.ArmorSlot+2, player.ArmorSlot+3)
	}
	c.player.Inventory(func(inv *player.Inventory) {
		for i := range player.ArmorSlots {
			slot := player.ArmorSlot + i
			wornStack := inv.Slots[slot]
			if wornStack.Empty() {
				continue
			}
			enchPieces = append(enchPieces, rules.EnchPiece{Stack: wornStack, Slot: armorSlotNames[i]})
			if dry || bypassed || registry.StackSparedHurtWear(wornStack, damageType) {
				continue
			}
			pieceWear := perPiece
			if asked != nil {
				pieceWear = asked[i]
			}
			wear := rules.ProcessDurabilityChange(wornStack, pieceWear, c.ownDice())
			worn = append(worn, c.wearUnder(inv, slot, wear))
		}
		enchPieces = append(enchPieces,
			rules.EnchPiece{Stack: inv.Slots[player.HotbarSlot+int(inv.Selected)], Slot: "mainhand"},
			rules.EnchPiece{Stack: inv.Slots[player.OffHandSlot], Slot: "offhand"})
	})
	for _, w := range worn {
		c.tellWear(w)
	}
	if points > 0 && !bypassed {
		damage = rules.DamageAfterArmourEffective(damage, points, toughness,
			rules.ArmourEffectiveness(weapon, c.hurtEnchContext(damageType, direct)))
	}
	resisted := damage
	damage = rules.Resist(effects, damageType, damage)
	if !dry {
		c.awardDamageStat(registry.CustomStatDamageResisted, resisted-damage)
	}
	if damage <= 0 {
		return 0
	}
	if rules.ProtectionBypassed(damageType) {
		return damage
	}
	ctx := c.hurtEnchContext(damageType, direct)
	if protection := rules.DamageProtection(enchPieces, ctx, c.ownDice()); protection > 0 {
		damage = rules.DamageAfterEnchantmentProtection(damage, protection)
	}
	return damage
}

func (c *client) tickVitals() {
	if c.loadTicks.Load() > 0 {
		c.loadTicks.Add(-1)
	}
	if c.deadHealthPending.Load() && c.chunkFillSent.Load() {
		c.deadHealthPending.Store(false)
		if v := c.player.Vitals(); v.Dead {
			c.sendHealth(v)
		}
	}
	if d := c.takeXpDelay.Load(); d > 0 {
		c.takeXpDelay.Store(d - 1)
	}
	pos := c.player.Position()
	before := c.player.Vitals()
	if sh := c.player.Shoulders(); hasShoulder(sh.Left) || hasShoulder(sh.Right) {
		c.shoulderAmbient(sh)
		inWater, inSnow := c.perchState(pos)
		if before.FallDistance > 0.5 || inWater || inSnow || c.flying.Load() || c.player.Sleep().Lying {
			c.removeEntitiesOnShoulder()
		}
	}
	difficulty := c.theWorld().Difficulty()
	voidY := c.theWorld().VoidY()
	around := c.habitat(pos)
	c.bubbleSurfaceSplash(pos)
	if around.OnGround && !around.Sneaking {
		c.trampleTurtleEgg(world.TurtleEggStepOdds)
	}
	var headArmor protocol.ItemStack
	c.player.Inventory(func(inv *player.Inventory) {
		headArmor = inv.Slots[player.ArmorSlot]
	})

	var event rules.VitalsEvent
	var hurts []rules.Hurt
	var douse rules.Douse
	var changes []effect.Change
	passenger := c.isPassenger()
	var fellFrom *[3]float64
	var preTickFire, postTickFire int
	c.player.UpdateBody(func(v *player.Vitals, effects *effect.Set, a *player.Attributes) {
		if passenger {
			v.FallDistance = 0
			fellFrom = fallEnded(v, pos)
		}
		preTickFire = v.FireTicks
		event, hurts, douse, changes = rules.TickVitals(v, effects, a, difficulty, pos.Y < float64(voidY), around,
			c.srv.envRng, a.Value(registry.AttributeOxygenBonus), c.theWorld().BoolRule(world.RuleNaturalRegen))
		postTickFire = v.FireTicks
		if in, ok := rules.TurtleHelmetBreathing(headArmor, around.EyesInWater); ok {
			if change, ok := rules.AddEffect(v, effects, in); ok {
				changes = append(changes, change)
			}
		}
		if len(changes) > 0 {
			rules.UpdateEffectAttributes(a, effects.All())
		}
	})
	if fellFrom != nil {
		c.fellAdvancements(*fellFrom, pos)
	}
	c.pluginVitalsTick(before, pos, preTickFire, postTickFire)
	c.tellEffects(changes)
	if !before.Dead && around.EyesInWater && !around.EyesInBubbleColumn && c.mountDismountsUnderwater() {
		c.dismountMob(true)
	}
	c.stepOnRedstoneOre(pos, around)
	c.stepOnShrieker(pos, around)
	c.stepOnSculkSensor(pos, around)
	c.powderSnowFlakes(pos, around.PowderSnows)
	c.tickWardenSpawn()
	if !before.Dead && !slices.ContainsFunc(hurts, func(h rules.Hurt) bool { return h.DamageType == rules.DamageTypeInWall }) {
		if h, ok := c.borderHurt(pos.X, pos.Z); ok {
			at := slices.IndexFunc(hurts, func(h rules.Hurt) bool { return h.DamageType != rules.DamageTypeOnFire })
			if at < 0 {
				at = len(hurts)
			}
			hurts = slices.Insert(hurts, at, h)
		}
	}
	if !before.Dead {
		if h, ok := c.crammingHurt(); ok {
			hurts = append(hurts, h)
		}
	}
	for _, cell := range douse.Cauldrons {
		w := c.theWorld()
		c.srv.cauldronDoused(w, cell.X, cell.Y, cell.Z)
	}

	for _, cell := range douse.PowderSnows {
		c.srv.meltPowderSnow(c.theWorld(), cell.X, cell.Y, cell.Z)
	}

	if app := c.player.Appearance(); app.Eating {
		var held protocol.ItemStack
		c.player.Inventory(func(inv *player.Inventory) { held = inv.Slots[rules.SlotOfHand(inv, app.EatingHand)] })
		c.usingItemAdvancements(held)
	}

	if use, hand, ok, bite := c.eatDue(); ok {
		hurts = append(hurts, c.finishEating(hand, use)...)
	} else if bite {
		pos := c.player.Position()
		c.srv.broadcastSoundPacketExcept(c.theWorld(), c,
			c.srv.eatBiteSoundAt(use, pos.X, pos.Y, pos.Z))

	}

	c.tickBowDraw()
	c.tickBrush()
	c.tickShield()
	c.tickSpearCharge()

	w := c.theWorld()
	var landed bool
	for _, h := range hurts {
		if h.DamageType == rules.DamageTypeDrown {
			c.srv.broadcastWorld(w, protocol.IDPlayEntityEvent,
				entityEventPayload(c.player.EntityID, protocol.EntityEventDrown))
		}
		var cause *damageCause
		if h.DamageType == rules.DamageTypeIndirectMagic {
			cause = &damageCause{entityID: c.player.EntityID,
				killer: &rules.Killer{Name: c.DisplayName()}}
		}
		landedHit, softened := c.hurt(h.Amount, h.DamageType, cause)
		if landedHit && !softened && !h.DamageType.InTag(registry.DamageTypeTagIDNoKnockback) {
			c.knockbackFromPoint(w, pos.X, pos.Y, pos.Z, syncVelocityNow)
		}
		if landedHit {
			landed = true
			if h.DamageType == rules.DamageTypeLava {
				c.srv.broadcastSoundPacketExcept(w, nil,
					c.srv.burnSound(protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z))

			}
		}
	}
	if douse.Sound {
		c.srv.broadcastSoundPacketExcept(w, nil,
			c.srv.extinguishSound(protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z))

	}

	if event == rules.VitalsStarved {
		if landedHit, _ := c.hurt(1, rules.DamageTypeStarve, nil); landedHit {
			landed = true
		}
	}

	if tick := before.AgeTicks + 1; tick%20 == 0 && c.combatPending.Load() && !before.Dead {
		c.combatMu.Lock()
		change := c.combat.Recheck(tick)
		c.combatPending.Store(c.combat.TakingDamage())
		c.combatMu.Unlock()
		c.sendCombatChange(change)
	}
	c.tellEnvironment(c.player.Vitals())
	c.tellBody()

	if !landed {
		after := c.player.Vitals()
		if !after.Dead && c.lastHealth.differs(after) {
			c.sendHealth(after)
		}
	}
}

func (c *client) broadcastDeathMessage(message protocol.Text) {
	board := c.srv.scoreboard
	visibility := scoreboard.VisibleAlways
	myTeam, onTeam := board.PlayerTeam(c.player.Name)
	if onTeam {
		if t, ok := board.Team(myTeam); ok {
			visibility = t.DeathMessage
		}
	}
	if visibility == scoreboard.VisibleNever {
		return
	}
	if visibility == scoreboard.VisibleAlways {
		c.srv.broadcastSystemMessage(message)
		return
	}
	payload := systemChatPayload(message, false)
	c.srv.mu.RLock()
	recipients := make([]*client, 0, len(c.srv.clients))
	for _, o := range c.srv.clients {
		team, in := board.PlayerTeam(o.player.Name)
		sameTeam := in && team == myTeam
		if visibility == scoreboard.HideForOtherTeams && (!sameTeam || o == c) ||
			visibility == scoreboard.HideForOwnTeam && sameTeam {
			continue
		}
		recipients = append(recipients, o)
	}
	c.srv.mu.RUnlock()
	for _, o := range recipients {
		o.send(protocol.IDPlaySystemChat, payload)
	}
}

func (c *client) die(message protocol.Text, damageType registry.DamageType, cause *damageCause) {
	c.removeEntitiesOnShoulder()
	at := c.player.Position()
	c.srv.gameEvent(c.theWorld(), rules.GameEventEntityDie, at.X, at.Y, at.Z, c.gameEventContext(0))
	c.clearCamera()
	c.resetStat(player.Custom(registry.CustomStatTimeSinceRest))
	c.dismountBoat(true)
	c.dismountMinecart(true)
	c.dismountCushion(true)
	c.awaitingRespawn.Store(true)
	c.awardStat(player.Custom(registry.CustomStatDeaths), 1)
	c.resetStat(player.Custom(registry.CustomStatTimeSinceDeath))
	c.scoreDeath()
	plan := c.deathPlan(message, damageType, cause)
	at = c.player.Position()
	xpTaken, _ := c.srv.physicsFor(c.theWorld()).SculkCatalystDeath(at.X, at.Y, at.Z, func() int {
		if plan.keepLevel {
			return 0
		}
		return plan.experience
	})
	var emptied [][]byte
	if !plan.keepInventory {
		emptied = c.dropInventory(plan.drops)
	}
	if !plan.keepLevel && !xpTaken && plan.experience > 0 {
		c.srv.spawnOrbs(c.theWorld(), at.X, at.Y, at.Z, plan.experience)
	}
	c.deathKeeps.Store(&deathKeeps{inventory: plan.keepInventory, level: plan.keepLevel})
	if plan.showMessage {
		c.send(protocol.IDPlayCombatDeath, combatDeathPayload(c.player.EntityID, plan.message))
	} else {
		c.send(protocol.IDPlayCombatDeath, combatDeathPayload(c.player.EntityID, protocol.Text{}))
	}
	for _, payload := range emptied {
		c.send(protocol.IDPlayContainerSlot, payload)
	}
	if plan.showMessage {
		c.broadcastDeathMessage(plan.message)
	}
	pos := c.player.Position()
	c.player.UpdateVitals(func(v *player.Vitals) {
		v.FireTicks = 0
		v.TicksFrozen = 0
		v.LastDeath = player.DeathLocation{
			Set: true, Dimension: c.dimension().name,
			X: int32(math.Floor(pos.X)), Y: int32(math.Floor(pos.Y)), Z: int32(math.Floor(pos.Z)),
		}
	})
	c.srv.broadcastWorld(c.theWorld(), protocol.IDPlayEntityEvent,
		entityEventPayload(c.player.EntityID, protocol.EntityStatusDeath))
	c.srv.broadcastWorldExcept(c.theWorld(), c, protocol.IDPlayEntityMetadata,
		playerMetadata(c.player, true))
}

func (c *client) deathExperience() int {
	if c.player.GameMode() == protocol.GameModeSpectator {
		return 0
	}
	return rules.XpDeathDrops(c.player.Vitals().ExperienceLevel)
}

type respawnPlacement struct {
	x, y, z    float64
	yaw, pitch float32
	block      registry.Block
}

func (p respawnPlacement) position() player.Position {
	return player.Position{X: p.x, Y: p.y, Z: p.z, Yaw: p.yaw, Pitch: p.pitch}
}

func (c *client) respawnPlacement(own *respawnPos, consumeAnchor bool) (respawnPlacement, *dimension, bool) {
	if own == nil {
		return c.worldSpawnFallback(false)
	}

	pointDim := c.srv.findDimension(own.dim)
	if pointDim == nil {
		return c.worldSpawnFallback(false)
	}
	if !inWorld(float64(own.pos.X), float64(own.pos.Y), float64(own.pos.Z)) {
		return c.worldSpawnFallback(false)
	}

	w := pointDim.w
	x, y, z := own.pos.X, own.pos.Y, own.pos.Z
	chunk := world.ChunkPos{X: world.ChunkOf(float64(x)), Z: world.ChunkOf(float64(z))}
	w.Acquire(chunk)
	defer w.Release(chunk)

	state, charges, anchor := anchorState(w, x, y, z)
	if anchor && w.RespawnAnchorWorks(x, y, z) {
		if place, ok := c.anchorRespawn(w, own, state, charges, consumeAnchor); ok {
			return place, pointDim, false
		}
		return c.worldSpawnFallback(true)
	}
	if own.dim == world.EndName && !own.forced {
		return c.worldSpawnFallback(true)
	}
	if block := registry.BlockOf(state); block.InGroup(registry.GroupBed) &&
		rules.BedRuleOf(w.DimensionTypeName(), block).CanSetSpawn.Holds(!w.BrightOutside()) {
		if forward, known := facingDelta[registry.StateValue(state, registry.PropFacing)]; known {
			release := holdChunksAround(w, x, z, 3)
			defer release()
			if px, py, pz, ok := rules.BedStandUpSpot(w, x, y, z, forward, own.yaw); ok {
				return respawnPlacement{
					x: px, y: py, z: pz,
					yaw:   rules.LookAtYaw(px, py, pz, own.pos),
					block: block,
				}, pointDim, false
			}
		}
		return c.worldSpawnFallback(true)
	}

	if own.forced {
		top := w.BlockAt(x, y+1, z)
		if rules.PossibleToRespawnInThis(state) && rules.PossibleToRespawnInThis(top) {
			return respawnPlacement{
				x:   float64(x) + 0.5,
				y:   float64(y) + 0.1,
				z:   float64(z) + 0.5,
				yaw: own.yaw, pitch: own.pitch,
			}, pointDim, false
		}
		return c.worldSpawnFallback(true)
	}

	return c.worldSpawnFallback(true)
}

func holdChunksAround(w *world.World, x, z, r int32) func() {
	minX, minZ := world.ChunkOf(float64(x-r)), world.ChunkOf(float64(z-r))
	maxX, maxZ := world.ChunkOf(float64(x+r)), world.ChunkOf(float64(z+r))
	var held []world.ChunkPos
	for cx := minX; cx <= maxX; cx++ {
		for cz := minZ; cz <= maxZ; cz++ {
			pos := world.ChunkPos{X: cx, Z: cz}
			w.Acquire(pos)
			held = append(held, pos)
		}
	}
	return func() {
		for _, pos := range held {
			w.Release(pos)
		}
	}
}

func (c *client) worldSpawnFallback(missing bool) (respawnPlacement, *dimension, bool) {
	dim, spawn := c.srv.worldSpawn()
	spot := c.srv.adjustSpawnLocation(dim.w, spawn)
	return respawnPlacement{
		x: float64(spot.X) + 0.5, y: float64(spot.Y), z: float64(spot.Z) + 0.5,
		yaw: spawn.Yaw, pitch: spawn.Pitch,
	}, dim, missing
}

func (s *Server) worldSpawn() (*dimension, world.SpawnPos) {
	spot, name := s.world.SpawnIn()
	dim := s.dimensionByName(name)
	return dim, borderAdjustedSpawn(dim, spot)
}

func borderAdjustedSpawn(dim *dimension, spot world.SpawnPos) world.SpawnPos {
	if dim.border.ContainsBlock(spot.X, spot.Z) {
		return spot
	}
	st := dim.border.State()
	spot.X, spot.Z = int32(math.Floor(st.CenterX)), int32(math.Floor(st.CenterZ))
	pos := world.ChunkPos{X: world.ChunkOf(float64(spot.X)), Z: world.ChunkOf(float64(spot.Z))}
	dim.w.Acquire(pos)
	spot.Y = dim.w.MotionBlockingHeight(spot.X, spot.Z) + 1
	dim.w.Release(pos)
	return spot
}

func (c *client) sendNoRespawnBlock() {
	c.send(protocol.IDPlayGameEvent, gameEventPayload(protocol.GameEventNoRespawnBlockAvailable, 0))
}

func (c *client) respawn() error {
	if !c.player.Vitals().Dead {
		c.log.Debug("ignoring a respawn from a player who is alive")
		return nil
	}

	c.trackMu.Lock()
	started := c.traveling.CompareAndSwap(false, true)
	c.trackMu.Unlock()
	if !started {
		return nil
	}
	defer c.traveling.Store(false)
	c.waterSeen = false

	if err := c.closeWindows(false, true, true); err != nil {
		return err
	}

	c.clearPostEffects()
	defer func() { c.logPostEffects(c.sendPostEffects()) }()

	point := c.spawnPoint.Load()
	place, dest, missing := c.respawnPlacement(point, true)
	if missing {
		c.sendNoRespawnBlock()
		c.spawnPoint.Store(nil)
	}

	c.srv.fireMobEffectTrigger(c.takeDeathEffects())

	pos := place.position()
	if c.pluginListening(pluginruntime.PlayerRespawn) {
		pos, dest = c.pluginRespawn(pos, dest, place.block)
	}
	sameDimension := c.dimension() == dest
	if sameDimension {
		release, err := c.holdWriter()
		defer release()
		if err != nil {
			return err
		}
	}

	c.srv.mu.Lock()
	c.srv.appendToPlayerList(c)
	c.srv.mu.Unlock()

	if !sameDimension {
		if err := c.enterDimensionHeld(dest, command.Move{Pos: pos}, respawnDeath, false); err != nil {
			return err
		}
		c.spectateAfterHardcoreDeath()
		return nil
	}

	if kept := c.resetRespawnBody(pos, respawnDeath); kept {
		c.player.Inventory(func(inv *player.Inventory) {
			c.send(protocol.IDPlayContainerContent, inv.ContainerContent())
		})
	}

	// Remove observers before same-dimension Respawn because the client keeps the existing world.
	if ids := c.srv.observerRemovals(c); len(ids) > 0 {
		if err := c.writePacket(protocol.IDPlayRemoveEntities, "remove entities", removeEntitiesPayload(ids)); err != nil {
			return err
		}
	}
	c.srv.forgetObserver(c)
	c.srv.forgetWaypoints(c, c.theWorld())

	c.srv.appendToLevel(c)

	if err := c.writePacket(protocol.IDPlayRespawn, "respawn",
		respawnPayload(c.dimension(), c.srv.world, c.player.Vitals(), 0, 0)); err != nil {
		return err
	}
	if err := c.writeHealth(); err != nil {
		return err
	}
	if err := c.sendExperience(); err != nil {
		return err
	}
	if err := c.sendAbilities(); err != nil {
		return err
	}
	if err := c.syncPosition(); err != nil {
		return err
	}
	if err := c.sendInitializeBorder(); err != nil {
		return err
	}
	if err := c.sendUpdateTime(); err != nil {
		return err
	}
	if err := c.sendSpawnPosition(); err != nil {
		return err
	}
	if err := c.sendWeather(c.dimension().w); err != nil {
		return err
	}
	if err := c.writePacket(protocol.IDPlayGameEvent, "game event", gameEventStartWaitingPayload()); err != nil {
		return err
	}
	c.player.ResetAttributes()
	if err := c.introduceAttributes(); err != nil {
		return err
	}
	if payload := c.anchorDepletePayload(); payload != nil {
		c.send(protocol.IDPlaySoundEffect, payload)
	}

	w := c.theWorld()
	c.srv.broadcastWorldExcept(w, c, protocol.IDPlayRemoveEntities, removeEntity(c.player))
	c.resetEquipSent()
	c.srv.broadcastBodyWorldExcept(w, c, playerPairing(c.player, spawnPlayer(c.player)), true)
	c.srv.recordBody(w, c)
	c.sendChunksAsync()

	c.spectateAfterHardcoreDeath()
	c.log.Info("player respawned", "x", place.x, "y", place.y, "z", place.z)
	return nil
}

func (c *client) spectateAfterHardcoreDeath() {
	if c.srv.world.Hardcore() {
		c.SetGameMode(protocol.GameModeSpectator)
	}
}

func (c *client) respawnFromCredits() error {
	if !c.traveling.CompareAndSwap(false, true) {
		return nil
	}
	defer c.traveling.Store(false)
	c.wonGame.Store(false)

	place, dest, missing := c.respawnPlacement(c.spawnPoint.Load(), false)
	if missing {
		c.sendNoRespawnBlock()
		c.spawnPoint.Store(nil)
	}

	c.srv.mu.Lock()
	c.srv.appendToPlayerList(c)
	c.srv.mu.Unlock()

	return c.enterDimensionHeld(dest,
		command.Move{Pos: place.position()}, respawnCredits, false)
}

func (c *client) takeDeathEffects() mobEffectTrigger {
	var dying []effect.Instance
	c.player.UpdateBody(func(_ *player.Vitals, effects *effect.Set, _ *player.Attributes) {
		for _, id := range [...]int32{effectOozing, effectWeaving, effectWindCharged} {
			if in, ok := effects.Get(id); ok {
				dying = append(dying, in)
			}
		}
		effects.Clear()
	})
	if len(dying) == 0 {
		return mobEffectTrigger{}
	}
	pos := c.player.Position()
	minX, minY, minZ, maxX, maxY, maxZ := c.Box()
	return mobEffectTrigger{
		w:      c.theWorld(),
		player: true,
		box:    entity.NewAABB(minX, minY, minZ, maxX, maxY, maxZ).Inflate(2),
		x:      pos.X, y: pos.Y, z: pos.Z,
		dice:    c.ownDice(),
		effects: dying,
		killed:  true,
		height:  maxY - minY,
	}
}

func (c *client) resetRespawnBody(pos player.Position, respawn respawnKind) bool {
	var kept bool
	if respawn == respawnDeath {
		keep := c.takeDeathKeeps()
		c.player.UpdateBody(func(v *player.Vitals, _ *effect.Set, attrs *player.Attributes) {
			*v, kept = rules.RespawnVitalsKeeping(*v, keep.inventory, keep.level)
			v.Health = attrs.Base(registry.AttributeMaxHealth)
		})
		c.player.UpdateBody(func(_ *player.Vitals, effects *effect.Set, _ *player.Attributes) { effects.Clear() })
	} else {
		c.player.UpdateVitals(func(v *player.Vitals) { v.DeathTime = 0 })
	}
	c.shieldMu.Lock()
	c.raise = raiseSession{}
	c.cooldowns = nil
	c.shieldMu.Unlock()
	c.spearMu.Lock()
	c.spear = spearCharge{}
	c.spearMu.Unlock()
	c.trackMu.Lock()
	if respawn == respawnDeath {
		c.bodyGone.Store(false)
		c.holdsDropped.Store(false)
	}
	c.sentFire = false
	c.sentAir = rules.MaxAirSupply
	c.sentFrozen = 0
	c.sentArrows = 0
	c.sentStingers = 0
	c.sentScore = 0
	c.shown = bodyNow(c.player, bodyShown{})
	c.trackMu.Unlock()
	c.resetDig()
	c.awaitingRespawn.Store(false)
	c.scoreResample.Store(true)
	c.loadTicks.Store(clientLoadTicks)
	c.player.SetPosition(pos)
	c.portalPrevStale.Store(true)
	c.trackMu.Lock()
	c.tracked = track(pos)
	c.trackMu.Unlock()
	return kept
}

func (c *client) trackMovement(was, now player.Position) {
	look := c.player.Appearance()

	water := c.waterAt(now)
	climbing := c.climbableAt(was)
	netherPortalInstant := c.theWorld().IntRule(world.RulePlayersNetherPortalDefaultDelay) == 0
	carried := c.player.Vitals().FallDistance
	swept := rules.FallResetSweep(c.theWorld(), carried, was, now, true, netherPortalInstant)
	if swept {
		carried = 0
	}
	landing := c.landingAt(now, was, carried+max(0, was.Y-now.Y))
	impulseReset := look.FallFlying || look.SpinAttack
	if !impulseReset && c.player.Vitals().ImpulseImpact != nil && now.Y-was.Y < 1e-5 {
		dims := c.dims(look.Pose)
		impulseReset = entity.BoxInLava(c.theWorld(), now.X, now.Y, now.Z, dims.Width, dims.Height)
	}
	honeyX, honeyY, honeyZ, honeySliding := c.honeySlideAt(was, now, look.Pose)
	var fallDamage float64
	var landedFall float64
	var safeFall float64
	var fellFrom *[3]float64
	var blastAt [3]float64
	var blastCause string
	var blasted bool
	c.player.UpdateBody(func(v *player.Vitals, effects *effect.Set, a *player.Attributes) {
		safeFall = a.Value(registry.AttributeSafeFallDistance)
		fallMultiplier := a.Value(registry.AttributeFallDamageMultiplier)
		_, slowFalling := effects.Amplifier(registry.MobEffectSlowFalling)
		_, levitation := effects.Amplifier(registry.MobEffectLevitation)
		fallDamage, landedFall = rules.TrackMovement(v, slowFalling || levitation, was, now, c.flying.Load(), look.Sprinting, water, look.Swimming, climbing, swept, safeFall, fallMultiplier, landing)
		if honeySliding {
			v.FallDistance = 0
		}
		if impulseReset {
			rules.TryResetImpulse(v)
		}
		blastAt, blastCause, blasted = fallBegan(v, now)
		fellFrom = fallEnded(v, now)
	})
	if blasted {
		c.fellAfterExplosion(blastAt, blastCause, now)
	}
	c.countMovement(was, now, look, water)
	c.countFall(landedFall, landing.Ground)
	if climbing {
		c.combatMu.Lock()
		c.lastClimbable = [3]int32{int32(math.Floor(was.X)), int32(math.Floor(was.Y)), int32(math.Floor(was.Z))}
		c.hasLastClimbable = true
		c.combatMu.Unlock()
	}
	powder := false
	if now.OnGround && landedFall > 0 {
		powder = rules.FallOn(landing.Ground).Powder
		c.smashDust(landing.Ground, now, landedFall)
		if count := rules.LandingParticleCount(landedFall, safeFall); count > 0 && registry.BlockOf(landing.Ground) != registry.BlockAir {
			x, z := rules.LandingParticleXZ(now.X, now.Z, landing.GroundX, landing.GroundZ)
			c.srv.sendBlockParticles(c.theWorld(), protocol.ParticleBlock, landing.Ground, x, now.Y, z, 0, 0, 0, 0.15, count)
		}
	}
	if powder {
		if sound, ok := rules.PowderFallSound(landedFall, rules.FallPlayer); ok {
			c.srv.broadcastSoundIDExcept(c.theWorld(), c, sound, protocol.SoundCategoryPlayer, now.X, now.Y, now.Z, 1, 1)
		}
	}
	if fallDamage > 0 {
		w := c.theWorld()
		c.srv.broadcastSoundIDExcept(w, c, rules.FallSound(fallDamage, rules.FallPlayer),
			protocol.SoundCategoryPlayer, now.X, now.Y, now.Z, 1, 1)
		if fall, volume, pitch, ok := blockFallSound(w, now.X, now.Y, now.Z); ok {
			c.srv.broadcastSoundIDExcept(w, c, fall, protocol.SoundCategoryPlayer, now.X, now.Y, now.Z, volume, pitch)
		}
		c.hurtFalling(fallDamage, rules.FallOn(landing.Ground).DamageType, nil, landedFall)
	}
	if now.OnGround {
		c.combatMu.Lock()
		c.hasLastClimbable = false
		c.combatMu.Unlock()
	}
	if now.OnGround && landedFall > 0 && registry.BlockOf(landing.Ground) == registry.BlockHoneyBlock {
		c.honeyLanded(fallDamage > 0)
	}
	bounced := false
	if now.OnGround && now.Y < was.Y && !look.Sneaking && rules.BlockBounceRestitution(landing.Ground, true) > 0 {
		var gravity float64
		c.player.Attributes(func(a *player.Attributes) { gravity = a.Value(registry.AttributeGravity) })
		bounced = -math.Float64frombits(c.priorDY.Load()) > gravity
	}
	if bounced {
		c.bouncedAt.Store(c.srv.ticksRun.Load() + 1)
	} else {
		c.bouncedAt.Store(0)
	}
	if now.OnGround && landedFall > 0 && !look.Sneaking {
		c.bounceLanded(now)
	}
	if honeySliding {
		c.honeySlideAdvancements(honeyX, honeyY, honeyZ)
	}
	c.splashEvent(was, now, water != rules.Dry)
	c.stepEvent(was, now, look, water != rules.Dry)
	if landedFall > 0 {
		c.trampleUnderfoot(landedFall, landing)
		c.trampleTurtleEgg(world.TurtleEggLandOdds)
		c.srv.gameEvent(c.theWorld(), rules.GameEventHitGround, now.X, now.Y, now.Z, c.gameEventContext(landing.Ground))
	}
	c.walkLocated(landedFall > 0, false)
	if fellFrom != nil {
		c.fellAdvancements(*fellFrom, now)
	}
}

func (c *client) honeyLanded(damaged bool) {
	w := c.theWorld()
	pos := c.player.Position()
	c.srv.broadcastSoundIDExcept(w, c,
		registry.SoundBlockHoneyBlockSlide, protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z, 1, 1)

	c.srv.broadcastWorld(w, protocol.IDPlayEntityEvent,
		entityEventPayload(c.player.EntityID, protocol.EntityEventHoneySlide))
	if !damaged {
		return
	}
	if fall, volume, pitch, ok := rules.BlockFallSound(registry.BlockHoneyBlock); ok {
		c.srv.broadcastSoundIDExcept(w, c,
			fall, protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z, volume, pitch)

	}
}

func (c *client) bounceLanded(now player.Position) {
	w := c.theWorld()
	dims := c.dims(c.player.Appearance().Pose)
	x, y, z, state := rules.OnPosCell(w, now.X, now.Y, now.Z, dims.Width/2)
	if sound := rules.BounceSound(state); sound != registry.SoundNone {
		c.srv.broadcastSoundID(w, sound, protocol.SoundCategoryBlock, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1, 1)
	}
}

// Skip the trample roll for protected farmland or small player poses. Vanilla rolls first.
func (c *client) trampleUnderfoot(fallDistance float64, landing rules.Landing) {
	w := c.theWorld()
	dims := c.dims(c.player.Appearance().Pose)
	x, ground, z := landing.GroundX, landing.GroundY, landing.GroundZ
	if c.underSpawnProtection(x, z) {
		return
	}
	if bw, bh := float32(dims.Width), float32(dims.Height); bw*bw*bh <= 0.512 {
		return
	}
	changes := c.srv.physicsFor(w).FarmlandFallenOn(x, ground, z, fallDistance)
	if len(changes) > 0 {
		c.gameEventAt(rules.GameEventBlockChange, float64(x)+0.5, float64(ground)+0.5, float64(z)+0.5, w.BlockAt(x, ground, z))
	}
	c.srv.tellBlockChanges(w, changes)
}

func (c *client) powderSnowFlakes(pos player.Position, snows []rules.CauldronCell) {
	if len(snows) == 0 || c.player.GameMode() == protocol.GameModeSpectator {
		return
	}
	if m := c.player.KnownMovement(); m.X == 0 && m.Z == 0 {
		return
	}
	w := c.theWorld()
	if registry.BlockOf(w.BlockAt(int32(math.Floor(pos.X)), int32(math.Floor(pos.Y)), int32(math.Floor(pos.Z)))) != registry.BlockPowderSnow {
		return
	}
	s := c.srv
	for _, cell := range snows {
		if s.levelRng.Intn(2) == 0 {
			continue
		}
		s.sendSnowflake(w, pos.X, float64(cell.Y+1), pos.Z)
	}
}

func (s *Server) sendSnowflake(w *world.World, x, y, z float64) {
	sx := (s.levelRng.Float32()*2 - 1) * 0.083333336
	sz := (s.levelRng.Float32()*2 - 1) * 0.083333336
	s.sendParticlePayload(w, motionParticlesPayload(protocol.ParticleSnowflake, x, y, z,
		0, 0, 0, sx, 0.05, sz, 1, particleRandomAlternative), x, y, z)
}

type snowflakeSpot struct {
	w       *world.World
	x, y, z float64
}

func (s *Server) rollSnowflakes(spots []snowflakeSpot) {
	for _, f := range spots {
		if s.levelRng.Intn(2) == 1 {
			s.sendSnowflake(f.w, f.x, f.y, f.z)
		}
	}
}

func (s *Server) meltPowderSnow(w *world.World, x, y, z int32) {
	state := w.BlockAt(x, y, z)
	if registry.BlockOf(state) != registry.BlockPowderSnow {
		return
	}
	s.broadcastLevelEvent(w,
		protocol.WorldEventBlockBreak, x, y, z, int32(state))

	s.setBlockAndTell(w, x, y, z, airBlockState)
	s.blockDestroyed(w, x, y, z, state)
}

func (s *Server) mobMeltedSnow(g mobGraze) {
	if g.w.BoolRule(world.RuleMobGriefing) {
		s.meltPowderSnow(g.w, g.x, g.y, g.z)
	}
}

// Check only the current pose's cells. Vanilla sweeps the path between reports.
func (c *client) habitat(pos player.Position) rules.Habitat {
	w := c.theWorld()
	dims := c.dims(c.player.Appearance().Pose)
	raining := rules.RainsOnBody(w, pos.X, pos.Y, pos.Z, pos.Y+dims.Height)
	effects := c.player.Effects()
	freezeImmune := c.player.GameMode() == protocol.GameModeSpectator
	if !freezeImmune {
		c.player.Inventory(func(inv *player.Inventory) {
			freezeImmune = rules.FreezeImmuneWearables(
				inv.Slots[player.ArmorSlot], inv.Slots[player.ArmorSlot+1],
				inv.Slots[player.ArmorSlot+2], inv.Slots[player.ArmorSlot+3])
		})
	}
	overlapped, cauldrons, snows := c.overlapCells(pos, dims.Width/2, dims.Height)
	_, inLava, eyesIn, bubbleAtEyes := entity.BoxFluidContact(w, pos.X, pos.Y, pos.Z,
		dims.Width, dims.Height, pos.Y+dims.EyeHeight)
	known := c.player.KnownMovement()
	return rules.Habitat{
		Overlapped:         overlapped,
		InLava:             inLava,
		Ground:             rules.OnPos(w, pos.X, pos.Y, pos.Z, dims.Width/2),
		EyesInWater:        eyesIn,
		EyesInBubbleColumn: bubbleAtEyes,
		WaterBreathing:     rules.HasWaterBreathing(effects),
		HoldAir:            !rules.ShouldRefillAirSupply(effects),
		EyesInWall:         c.eyesInWall(pos),
		Raining:            raining,
		Sneaking:           c.player.Appearance().Sneaking,
		Moving:             rules.BerryBushMoving(known.X, known.Z),
		OnGround:           pos.OnGround,
		FreezeImmune:       freezeImmune,
		Cauldrons:          cauldrons,
		PowderSnows:        snows,
		BurningTimeDelta:   c.burningTime() - 1,
	}
}

func (c *client) bubbleSurfaceSplash(pos player.Position) {
	if c.player.GameMode() == protocol.GameModeSpectator || c.flying.Load() {
		return
	}
	dims := c.dims(c.player.Appearance().Pose)
	w := c.theWorld()
	entity.BubbleSurfaceCells(w, pos.X, pos.Y, pos.Z, dims.Width, dims.Height, func(x, y, z int32) {
		c.srv.sendBubbleSurface(bubbleSurface{w, x, y, z})
	})
}

func (c *client) burningTime() float64 {
	var v float64
	c.player.Attributes(func(a *player.Attributes) {
		v = a.Value(rules.BurningTimeAttribute)
	})
	return v
}

func (c *client) overlapCells(pos player.Position, halfWidth, height float64) ([]uint16, []rules.CauldronCell, []rules.CauldronCell) {
	w := c.theWorld()
	minX, maxX := rules.CellRange(pos.X-halfWidth, pos.X+halfWidth)
	minY, maxY := rules.CellRange(pos.Y, pos.Y+height)
	minZ, maxZ := rules.CellRange(pos.Z-halfWidth, pos.Z+halfWidth)
	var cells []uint16
	var cauldrons, snows []rules.CauldronCell
	for y := minY; y <= maxY; y++ {
		for z := minZ; z <= maxZ; z++ {
			for x := minX; x <= maxX; x++ {
				state := w.BlockAt(x, y, z)
				cells = append(cells, state)
				if rules.IsLayeredCauldron(state) {
					cauldrons = append(cauldrons, rules.CauldronCell{X: x, Y: y, Z: z})
				}
				if registry.BlockOf(state) == registry.BlockPowderSnow {
					snows = append(snows, rules.CauldronCell{X: x, Y: y, Z: z})
				}
			}
		}
	}
	return cells, cauldrons, snows
}

func (c *client) eyesInWall(pos player.Position) bool {
	dims := c.dims(c.player.Appearance().Pose)
	return rules.EyesInWall(c.theWorld(), pos.X, pos.Y, pos.Z, dims.Width, dims.EyeHeight)
}

func (c *client) tellEnvironment(v player.Vitals) {
	c.trackMu.Lock()
	fire := rules.OnFire(&v)
	burn := fire != c.sentFire
	air := v.AirSupply != c.sentAir
	frozen := v.TicksFrozen != c.sentFrozen
	arrows := v.ArrowCount != c.sentArrows
	stingers := v.StingerCount != c.sentStingers
	score := v.Score != c.sentScore
	if !burn && !air && !frozen && !arrows && !stingers && !score {
		c.trackMu.Unlock()
		return
	}
	c.sentFire = fire
	c.sentAir = v.AirSupply
	c.sentFrozen = v.TicksFrozen
	c.sentArrows = v.ArrowCount
	c.sentStingers = v.StingerCount
	c.sentScore = v.Score
	// Release trackMu before broadcasting, which takes s.mu.
	c.trackMu.Unlock()
	c.srv.broadcastWorld(c.theWorld(), protocol.IDPlayEntityMetadata,
		burningMetadata(c.player, burn, fire, air, v.AirSupply, frozen, v.TicksFrozen, arrows, v.ArrowCount, stingers, v.StingerCount, score, v.Score))
}

func (c *client) exhaust(amount float64) {
	c.player.UpdateVitals(func(v *player.Vitals) { rules.Exhaust(v, amount) })
}

func (c *client) tickAttackStrength() {
	c.attackStrengthTicks.Add(1)
	c.swing.tick()
	held := c.heldItem(protocol.HandMain)
	if !sameAttackItem(held, c.lastAttackItem) {
		c.lastAttackItem = held
		c.attackStrengthTicks.Store(0)
	}
}

func sameAttackItem(a, b protocol.ItemStack) bool {
	if a.Empty() || b.Empty() {
		return a.Empty() == b.Empty()
	}
	return a.ItemID == b.ItemID
}

func (c *client) waterAt(pos player.Position) rules.Water {
	dims := c.dims(c.player.Appearance().Pose)
	inWater, eyesIn, _ := entity.BoxInWater(c.theWorld(), pos.X, pos.Y, pos.Z,
		dims.Width, dims.Height, pos.Y+dims.EyeHeight)
	switch {
	case eyesIn:
		return rules.Submerged
	case inWater:
		return rules.Wading
	}
	return rules.Dry
}

func (c *client) climbableAt(pos player.Position) bool {
	return rules.ClimbableAt(c.theWorld(), pos.X, pos.Y, pos.Z)
}

func (c *client) honeySlideAt(was, now player.Position, pose int32) (int32, int32, int32, bool) {
	dy := now.Y - was.Y
	if !rules.HoneyStepFalling(dy, now.OnGround) {
		return 0, 0, 0, false
	}
	dims := c.dims(pose)
	half := dims.Width / 2
	w := c.theWorld()
	minX, maxX := rules.CellRange(now.X-half, now.X+half)
	minY, maxY := rules.CellRange(now.Y, now.Y+dims.Height)
	minZ, maxZ := rules.CellRange(now.Z-half, now.Z+half)
	for y := minY; y <= maxY; y++ {
		for z := minZ; z <= maxZ; z++ {
			for x := minX; x <= maxX; x++ {
				if registry.BlockOf(w.BlockAt(x, y, z)) == registry.BlockHoneyBlock &&
					rules.HoneyStepSliding(x, y, z, now.X, now.Y, now.Z, dy, dims.Width, now.OnGround) {
					return x, y, z, true
				}
			}
		}
	}
	return 0, 0, 0, false
}

func (c *client) attackDamage() float64 {
	if c.player.Appearance().SpinAttack {
		return rules.SpinAttackDamage
	}
	var damage float64
	c.player.Attributes(func(a *player.Attributes) {
		damage = a.Value(registry.AttributeAttackDamage)
	})
	return damage
}

func (c *client) attackKnockbackBase() float64 {
	var base float64
	c.player.Attributes(func(a *player.Attributes) {
		base = a.Value(registry.AttributeAttackKnockback)
	})
	return base
}

func (c *client) attackSpeed() float64 {
	var speed float64
	c.player.Attributes(func(a *player.Attributes) {
		speed = a.Value(registry.AttributeAttackSpeed)
	})
	return speed
}

func (c *client) landingAt(now, was player.Position, fall float64) rules.Landing {
	if !now.OnGround {
		c.onGroundNoBlocks = false
		if now.Y >= was.Y {
			return rules.Landing{}
		}
	}
	w := c.theWorld()
	dims := c.dims(c.player.Appearance().Pose)
	overlapped, _, _ := c.overlapCells(now, dims.Width/2, dims.Height)
	gx, gy, gz, ground, noBlocks := rules.OnPosCellMoved(w, now.X, now.Y, now.Z, dims.Width/2, now.X-was.X, now.Z-was.Z, fall, c.onGroundNoBlocks)
	if now.OnGround {
		c.onGroundNoBlocks = noBlocks
	}
	return rules.Landing{
		Ground:     ground,
		GroundX:    gx,
		GroundY:    gy,
		GroundZ:    gz,
		Feet:       w.BlockAt(int32(math.Floor(now.X)), int32(math.Floor(now.Y)), int32(math.Floor(now.Z))),
		Overlapped: overlapped,
	}
}

func (c *client) handleAttack(r *protocol.Reader) error {
	target := r.ReadVarInt()
	if err := r.Err(); err != nil {
		return c.decodeFailure("attack", err)
	}
	if !c.clientLoaded() {
		return nil
	}
	if c.player.GameMode() == protocol.GameModeSpectator {
		return nil
	}
	if c.player.Vitals().Dead {
		return nil
	}
	if c.targetOutsideBorder(target) {
		return nil
	}
	if _, ok := registry.StackPiercingWeapon(c.heldItem(protocol.HandMain)); ok {
		return nil
	}
	if !c.pluginAttack(target) {
		return nil
	}
	victim := c.srv.entityClient(target)
	if victim == c {
		return nil
	}
	if victim == nil {
		if c.attackPainting(target) {
			return nil
		}
		if c.attackItemFrame(target) {
			return nil
		}
		if c.attackKnot(target) {
			return nil
		}
		if c.attackArmorStand(target) {
			return nil
		}
		if c.attackMannequin(target) {
			return nil
		}
		if c.attackEndCrystal(target) {
			return nil
		}
		if c.attackInteraction(target, true) {
			return nil
		}
		if c.attackCushion(target) {
			return nil
		}
		if boatTracker.byID(c.srv, c.theWorld(), target) != nil {
			c.attackBoat(target)
			return nil
		}
		if minecartTracker.byID(c.srv, c.theWorld(), target) != nil {
			c.attackMinecart(target)
			return nil
		}
		if c.attackFireball(target) {
			return nil
		}
		c.attackMob(target)
		return nil
	}
	c.attackClient(victim)
	return nil
}

func (c *client) noteHurtMob(id int32) {
	c.player.UpdateVitals(func(v *player.Vitals) {
		v.LastHurtMob, v.LastHurtMobAge = id, v.AgeTicks
	})
}

type ownerHurtMark struct {
	owner *client
	id    int32
}

func markOwnerHurt(marks []ownerHurtMark, clients map[int32]*client, ownerID, id int32) []ownerHurtMark {
	if c := clients[ownerID]; c != nil {
		marks = append(marks, ownerHurtMark{c, id})
	}
	return marks
}

func (*Server) noteOwnerHurt(m ownerHurtMark) { m.owner.noteHurtMob(m.id) }

func (c *client) attackClient(victim *client) {
	minX, minY, minZ, maxX, maxY, maxZ := victim.Box()
	if !c.withinAttackRange(minX, minY, minZ, maxX, maxY, maxZ) {
		return
	}
	held := c.attackWeapon()
	blow, ok := c.prepareAttack(held, protocol.EntityTypePlayer, true, victimLoot(victim))
	if !ok {
		return
	}
	from := c.player.Position()
	healthBefore := victim.player.Vitals().Health
	damageType := rules.DamageTypePlayerAttack
	if blow.smash {
		damageType = rules.DamageTypeMaceSmash
	}
	if d := registry.StackDamageType(held); d != 0 {
		damageType = d
	}
	landedHit, softened := victim.hurt(blow.damage, damageType, &damageCause{
		entityID: c.player.EntityID,
		x:        from.X, y: from.Y, z: from.Z,
		weapon:         held,
		killer:         &rules.Killer{Name: c.DisplayName(), Weapon: held},
		disableSeconds: disableSeconds(held),
		shove:          true,
	})
	if !landedHit {
		c.attackSound(soundAttackNoDamage)
		return
	}
	extra := rules.AttackKnockback(rules.EnchantedKnockback(held, &blow.context, c.attackKnockbackBase()), blow.feedback.Knockback)
	c.endSprintAfterKnockback(extra)
	if softened {
		if extra > 0 {
			victim.knockbackFromPointExtraOnlyBy(c.theWorld(), c.player.UUID, float64(from.Yaw), extra, syncVelocityNow)
		}
	} else {
		victim.knockbackFromPointExtraBy(c.theWorld(), c.player.UUID, from.X, from.Y, from.Z, float64(from.Yaw), extra, syncVelocityNow)
	}
	if blow.feedback.Sweep {
		c.sweepHurt(c.theWorld(), held, blow.baseDamage, victim.player.EntityID,
			minX, minY, minZ, maxX, maxY, maxZ, blow.strength)
	}
	c.noteHurtMob(victim.player.EntityID)
	c.landedBlowFeedback(blow.feedback, victim.player.EntityID)
	if blow.smash {
		to := victim.player.Position()
		c.landSmash(c.theWorld(), blow.fall, smashVictim{
			id: victim.player.EntityID, x: to.X, y: to.Y, z: to.Z, onGround: to.OnGround,
			halfWidth: victim.dims(victim.player.Appearance().Pose).Width / 2, damage: blow.damage,
			player: victim.player.UUID})
	}
	c.srv.postAttack(c.theWorld(), attackBody{player: c}, attackBody{player: victim}, held, &blow.context, syncVelocityNow)
	c.resetSmashFall(blow.smash)
	c.awardWeaponHit(held)
	c.wearAttackWeapon(registry.StackDamagePerAttack(held))
	to := victim.player.Position()
	c.damageDealt(c.theWorld(), to.X, to.Y+playerHeight(victim)/2, to.Z,
		healthBefore-victim.player.Vitals().Health)
	c.exhaust(rules.AttackExhaustion)
}

const (
	soundAttackCrit      = registry.SoundEntityPlayerAttackCrit
	soundAttackKnockback = registry.SoundEntityPlayerAttackKnockback
	soundAttackNoDamage  = registry.SoundEntityPlayerAttackNodamage
	soundAttackStrong    = registry.SoundEntityPlayerAttackStrong
	soundAttackSweep     = registry.SoundEntityPlayerAttackSweep
	soundAttackWeak      = registry.SoundEntityPlayerAttackWeak
)

func (c *client) canCriticalAttack(living bool) bool {
	if !living || c.isPassenger() ||
		rules.HasBlindness(c.player.Effects()) {
		return false
	}
	pos := c.player.Position()
	return c.player.Vitals().FallDistance > 0 && !pos.OnGround &&
		!c.climbableAt(pos) && c.waterAt(pos) == rules.Dry &&
		!c.player.Appearance().Sprinting
}

func (c *client) endSprintAfterKnockback(extra float64) {
	if extra <= 0 {
		return
	}
	c.updateAppearance(func(a *player.Appearance) {
		a.Sprinting = false
		a.Swimming = c.swimmingNow(*a)
	})
}

func playerHeight(c *client) float64 {
	return c.dims(c.player.Appearance().Pose).Height
}

func playerWidth(c *client) float64 {
	return c.dims(c.player.Appearance().Pose).Width
}

func (c *client) attackSound(sound registry.Sound) {
	pos := c.player.Position()
	c.srv.broadcastSoundID(c.theWorld(),
		sound, protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z, 1, 1)

}

func (c *client) blowFeedback(held protocol.ItemStack, strength float64, critical bool, magicBoost float64) rules.AttackFeedback {
	movement := c.player.KnownMovement()
	var speed float64
	c.player.Attributes(func(a *player.Attributes) { speed = a.Value(registry.AttributeMovementSpeed) })
	fx := rules.Blow{
		Strength:     strength,
		Critical:     critical,
		Sprinting:    c.player.Appearance().Sprinting,
		OnGround:     c.player.Position().OnGround,
		KnownSpeedSq: movement.X*movement.X + movement.Z*movement.Z,
		Speed:        speed,
		Sword:        !held.Empty() && registry.Item(held.ItemID).InTag(registry.ItemTagIDSwords),
		MagicBoost:   magicBoost,
	}.Feedback()
	if fx.Knockback {
		c.attackSound(soundAttackKnockback)
	}
	return fx
}

func (c *client) landedBlowFeedback(fx rules.AttackFeedback, targetID int32) {
	w := c.theWorld()
	if fx.Sweep {
		c.attackSound(soundAttackSweep)
		pos := c.player.Position()
		yaw := float64(pos.Yaw) * math.Pi / 180
		dx, dz := -math.Sin(yaw), math.Cos(yaw)
		c.srv.sendParticles(w, protocol.ParticleSweepAttack,
			pos.X+dx, pos.Y+playerHeight(c)/2, pos.Z+dz, float32(dx), 0, float32(dz), 0, 0)
	}
	switch {
	case fx.Critical:
		c.attackSound(soundAttackCrit)
		c.srv.broadcastWorld(w, protocol.IDPlayEntityAnimation,
			entityAnimationPayload(targetID, protocol.AnimationCriticalHit))
	case fx.Sweep:
	case fx.Strong:
		c.attackSound(soundAttackStrong)
	default:
		c.attackSound(soundAttackWeak)
	}
	if fx.Magic {
		c.srv.broadcastWorld(w, protocol.IDPlayEntityAnimation,
			entityAnimationPayload(targetID, protocol.AnimationMagicCriticalHit))
	}
}

func (c *client) sweepHurt(w *world.World, held protocol.ItemStack, attackDamage float64, targetID int32,
	vMinX, vMinY, vMinZ, vMaxX, vMaxY, vMaxZ, strength float64) {
	from := c.player.Position()
	var ratio float64
	c.player.Attributes(func(a *player.Attributes) { ratio = a.Value(registry.AttributeSweepingDamageRatio) })
	sweep := rules.SweepDamage(ratio, rules.AttackDamage(attackDamage, false, strength))
	volMin, volMax := rules.SweptVolume(vMinX, vMinY, vMinZ, vMaxX, vMaxY, vMaxZ)

	c.srv.mu.RLock()
	var players, inWorld []*client
	for _, v := range c.srv.clients {
		if v == c || v.theWorld() != w {
			continue
		}
		inWorld = append(inWorld, v)
		if v.player.EntityID != targetID {
			players = append(players, v)
		}
	}
	c.srv.mu.RUnlock()
	myTeam, allies := c.alliesAmong(inWorld)
	ctx := c.attackEnchContext(meleeDamageType(held), protocol.EntityTypePlayer, nil)
	cause := &damageCause{entityID: c.player.EntityID, x: from.X, y: from.Y, z: from.Z,
		weapon: held, killer: &rules.Killer{Name: c.DisplayName(), Weapon: held}, shove: true}
	for _, v := range players {
		if allies[v.player.UUID] {
			continue
		}
		at := v.player.Position()
		bMinX, bMinY, bMinZ, bMaxX, bMaxY, bMaxZ := v.Box()
		if !rules.SweepReaches(from.X, from.Y, from.Z, at.X, at.Y, at.Z,
			volMin, volMax,
			[3]float64{bMinX, bMinY, bMinZ}, [3]float64{bMaxX, bMaxY, bMaxZ}) {
			continue
		}
		ctx.Body, ctx.BodyOf = nil, victimLoot(v)
		landed, softened := v.hurt(rules.EnchantedDamage(held, &ctx, sweep)*strength,
			ctx.DamageType, cause)
		if !landed {
			continue
		}
		if softened {
			v.knockbackFromPointExtraOnlyBy(w, c.player.UUID, float64(from.Yaw), rules.SweepShove, syncVelocityNow)
		} else {
			v.knockbackFromPointExtraBy(w, c.player.UUID, from.X, from.Y, from.Z, float64(from.Yaw), rules.SweepShove, syncVelocityNow)
		}
		c.srv.postAttack(w, attackBody{player: c}, attackBody{player: v}, held, &ctx, syncVelocityNow)
	}

	c.sweepStands(float64(from.Yaw), func(ent *armorStandEntity) bool {
		bMinX, bMinY, bMinZ, bMaxX, bMaxY, bMaxZ := ent.stand.BlastBox()
		return ent.stand.ID != targetID && rules.SweepReaches(from.X, from.Y, from.Z, ent.stand.X, ent.stand.Y, ent.stand.Z,
			volMin, volMax,
			[3]float64{bMinX, bMinY, bMinZ}, [3]float64{bMaxX, bMaxY, bMaxZ})
	})

	for _, ent := range c.srv.mannequinsWhere(w, func(m *entity.Mannequin) bool {
		bMinX, bMinY, bMinZ, bMaxX, bMaxY, bMaxZ := m.BlastBox()
		return m.ID != targetID && rules.SweepReaches(from.X, from.Y, from.Z, m.X, m.Y, m.Z,
			volMin, volMax,
			[3]float64{bMinX, bMinY, bMinZ}, [3]float64{bMaxX, bMaxY, bMaxZ})
	}) {
		ctx.Body, ctx.BodyOf = nil, nil
		swept := rules.EnchantedDamage(held, &ctx, sweep) * strength
		fx, landed := c.srv.hurtMannequinFx(ent, swept, ctx.DamageType, c.player.EntityID+1, c.player.EntityID+1, nil,
			c.player.GameMode() == protocol.GameModeCreative,
			&mannequinKnockback{x: from.X, z: from.Z, yaw: float64(from.Yaw), extra: rules.SweepShove})
		if landed {
			c.hurtEntityAdvancements(c.srv.mannequinVictim(ent, fx, c.LootEntity, c.LootEntity, false))
		}
	}

	attacker := entity.Player{
		X: from.X, Y: from.Y, Z: from.Z,
		Yaw:      float64(from.Yaw),
		Pitch:    float64(from.Pitch),
		EntityID: c.player.EntityID,
		UUID:     c.player.UUID,
		Huntable: true,
		Creative: c.player.GameMode() == protocol.GameModeCreative,
	}
	attacker = c.sized(attacker)
	var statuses sendList
	var bodies []*mobHurt
	var kbs []*mobKnockback
	var inks []mobInk
	var thorns []mobThorns
	var pricks []guardianPrick
	var struck []advancement.Entity
	self := c.LootEntity
	c.srv.mobsMu.Lock()
	herd := c.srv.herdOf(w)
	box := [6]float64{volMin[0] - mobIndexMargin, volMin[1], volMin[2] - mobIndexMargin,
		volMax[0] + mobIndexMargin, volMax[1], volMax[2] + mobIndexMargin}
	area, indexed := smallChunkArea(&box)
	var reached []*entity.Mob
	herd.mobsInArea(area, indexed, func(m *entity.Mob) bool {
		if m.ID == targetID || m.Dead || alliedTo(c.player.UUID, myTeam, allies, m) {
			return true
		}
		bMinX, bMinY, bMinZ, bMaxX, bMaxY, bMaxZ := m.BlastBox()
		if rules.SweepReaches(from.X, from.Y, from.Z, m.X, m.Y, m.Z,
			volMin, volMax,
			[3]float64{bMinX, bMinY, bMinZ}, [3]float64{bMaxX, bMaxY, bMaxZ}) {
			reached = append(reached, m)
		}
		return true
	})
	slices.SortFunc(reached, func(a, b *entity.Mob) int { return cmp.Compare(a.ID, b.ID) })
	for _, m := range reached {
		ent := herd.record(m)
		if ent == nil {
			continue
		}
		mobCtx := c.attackEnchContext(meleeDamageType(held), mobEntityType(m.Type), func() *rules.LootEntity { return c.srv.mobLootLocked(ent) })
		if m.ThornsOut() {
			pricks = append(pricks, guardianPrick{id: m.ID, x: m.X, y: m.Y, z: m.Z, killer: c.srv.mobKiller(ent)})
		}
		oldVX, oldVY, oldVZ, oldImpulse := m.VX, m.VY, m.VZ, m.Impulse
		healthBefore := m.Health
		swept := rules.EnchantedDamage(held, &mobCtx, sweep) * strength
		hurt, ink, laid, _ := landMobHurt(&statuses, ent, swept,
			attacker, rules.SweepShove, held, mobCtx, nil)
		kb := c.srv.holdMobKnockback(ent, c.player.UUID, oldVX, oldVY, oldVZ, oldImpulse)
		if laid {
			struck = append(struck, advancement.Entity{Loot: c.srv.mobLoot(ent), Blow: &advancement.Blow{
				Dealt: swept, Taken: healthBefore - m.Health, Type: mobCtx.DamageType, Attacker: self, Direct: self}})
			c.awardDamageStat(registry.CustomStatDamageDealtResisted, m.BlowResisted)
			c.awardDamageStat(registry.CustomStatDamageDealtAbsorbed, m.BlowAbsorbed)
			thorns = append(thorns, mobRetaliations(ent, &mobCtx, held))
		}
		if hurt != nil {
			bodies = append(bodies, hurt)
			kbs = append(kbs, kb)
		} else if kb != nil {
			bodies = append(bodies, nil)
			kbs = append(kbs, kb)
		}
		if ink != nil {
			inks = append(inks, mobInk{w: w, kind: m.Type, cloud: ink})
		}
	}
	protection := c.srv.takeMobProtection()
	c.srv.mobsMu.Unlock()
	statuses.send()
	for _, v := range struck {
		c.hurtEntityAdvancements(v)
	}
	for _, p := range pricks {
		c.srv.guardianThorns(c, p.id, p.x, p.y, p.z, p.killer)
	}
	for i, body := range bodies {
		if kb := kbs[i]; kb != nil {
			vx, vy, vz := c.srv.applyMobKnockback(kb)
			if body != nil {
				body.vx, body.vy, body.vz = vx, vy, vz
			}
		}
		if body != nil {
			c.srv.broadcastMobHurt(w, body)
		}
	}
	protection.tell()
	for _, ink := range inks {
		c.srv.sendInk(ink.w, ink.kind, ink.cloud)
	}
	for _, t := range thorns {
		c.thornsFromMob(w, t, syncVelocityNow)
	}
}

func (c *client) alliesAmong(others []*client) (string, map[uuid.UUID]bool) {
	myTeam, _ := c.srv.scoreboard.PlayerTeam(c.player.Name)
	allies := map[uuid.UUID]bool{c.player.UUID: true}
	for _, v := range others {
		if t, ok := c.srv.scoreboard.PlayerTeam(v.player.Name); ok && t == myTeam {
			allies[v.player.UUID] = true
		}
	}
	return myTeam, allies
}

func alliedTo(attacker uuid.UUID, team string, allies map[uuid.UUID]bool, m *entity.Mob) bool {
	return team != "" && m.Team == team ||
		m.Tamable.Tame && allies[m.Tamable.Owner] ||
		m.AllayLikesPlayer(attacker)
}

type mobHurt struct {
	id                  int32
	attackerID          int32
	x, y, z, vx, vy, vz float64
	sound               protocol.SoundHolder
	volume, pitch, tilt float32
	kind                entity.MobType
	silent              bool
	health              []byte

	ink *inkCloud

	damageType registry.DamageType
}

func landMobHurt(statuses *sendList, ent *mobEntity, damage float64, attacker entity.Player, extra float64,
	held protocol.ItemStack, ctx rules.EnchContext, stab *stabBlow, part ...int) (*mobHurt, *inkCloud, bool, bool) {
	m := ent.mob
	var hurt entity.HurtResult
	attacker.ArmourEffectiveness = rules.ArmourEffectiveness(held, &ctx)
	if len(part) > 0 {
		m.AimDragonPart(part[0])
		defer m.AimDragonPart(entity.DragonBody)
	}
	if stab != nil {
		hurt = m.TakeAttack(damage, stab.damageType, attacker, 0, false)
		if stab.knockback {
			m.KnockbackAlong(attacker.Yaw, rules.StabKnockback)
			if extra > 0 {
				m.KnockbackAlong(attacker.Yaw, extra)
			}
		}
	} else {
		damageType := ctx.DamageType
		if damageType == 0 {
			damageType = rules.DamageTypePlayerAttack
		}
		hurt = m.TakeAttack(damage, damageType, attacker, extra, true)
	}
	if !hurt.Accepted {
		return nil, nil, false, false
	}
	ent.collectHurtStatus(statuses, hurt.Status)
	ink := takeInk(m)
	if hurt.Softened {
		return nil, ink, true, true
	}
	ent.updateShownMetadata(func(state *mobMetadataState) { state.health = float32(m.Health) })
	sound := mobSound(m, true)
	return &mobHurt{
		id:         m.ID,
		attackerID: attacker.EntityID,
		x:          m.X, y: m.Y, z: m.Z,
		vx: m.VX, vy: m.VY, vz: m.VZ,
		sound:      sound,
		volume:     m.SoundVolume(),
		pitch:      m.VoicePitch(),
		tilt:       mobHurtYaw(attacker, m),
		kind:       m.Type,
		silent:     m.Silent,
		health:     mobHealthPayload(ent),
		damageType: ctx.DamageType,
		ink:        ink,
	}, nil, true, false
}

func (ent *mobEntity) collectHurtStatus(sends *sendList, status uint8) {
	if status == 0 {
		return
	}
	p := outbound{id: protocol.IDPlayEntityEvent, data: entityEventPayload(ent.mob.ID, status)}
	for c := range ent.tracked.clients() {
		sends.addIn(c, ent.w, p)
	}
}

func (s *Server) broadcastMobHurt(w *world.World, h *mobHurt) {
	damageType := h.damageType
	if damageType == 0 {
		damageType = rules.DamageTypePlayerAttack
	}
	s.broadcastWorld(w, protocol.IDPlayDamageEvent,
		damageEventPayload(h.id, damageType, h.attackerID+1, h.attackerID+1))
	s.broadcastWorld(w, protocol.IDPlayHurtAnimation,
		hurtAnimationPayload(h.id, h.tilt))
	s.broadcastWorld(w, protocol.IDPlaySetEntityMotion,
		entityVelocityPayload(h.id, h.vx, h.vy, h.vz))
	s.broadcastWorld(w, protocol.IDPlayEntityMetadata, h.health)
	s.broadcastVoice(w, h.kind, h.silent, h.x, h.y, h.z, h.sound, h.volume, h.pitch)
	s.sendInk(w, h.kind, h.ink)
}

func (c *client) damageDealt(w *world.World, x, y, z, dealt float64) {
	c.awardStat(player.Custom(registry.CustomStatDamageDealt), rules.DamageStat(dealt))
	c.srv.damageIndicator(w, x, y, z, dealt)
}

func (s *Server) damageIndicator(w *world.World, x, y, z, dealt float64) {
	if n := rules.DamageIndicatorCount(dealt); n > 0 {
		s.sendParticles(w, protocol.ParticleDamageIndicator, x, y, z, 0.1, 0, 0.1, 0.2, n)
	}
}

type velocitySync uint8

const (
	syncVelocityNow velocitySync = iota
	syncVelocityAfterTravel
	syncVelocityBeforeTravel
)

func (c *client) stepVelocity(w *world.World, onGround bool) {
	if c.velocityFlushFirst {
		c.velocityFlushFirst = false
		c.sendVelocity(w, c.player.Velocity())
		c.velocityDirty = false
	}
	c.player.StepVelocity(onGround)
	if c.velocityDirty {
		c.velocityDirty = false
		c.sendVelocity(w, c.player.Velocity())
	}
}

func (c *client) syncVelocity(w *world.World, v player.Velocity, when velocitySync) {
	switch when {
	case syncVelocityAfterTravel:
		c.velocityDirty = true
		return
	case syncVelocityBeforeTravel:
		c.velocityDirty, c.velocityFlushFirst = true, true
		return
	}
	c.sendVelocity(w, v)
}

func (c *client) sendVelocity(w *world.World, v player.Velocity) {
	c.sendIn(w, protocol.IDPlaySetEntityMotion,
		entityVelocityPayload(c.player.EntityID, v.X, v.Y, v.Z))
}

func (c *client) setVelocity(w *world.World, vx, vy, vz float64) {
	v := player.Velocity{X: vx, Y: vy, Z: vz}
	c.player.SetVelocity(v)
	c.sendVelocity(w, v)
}

func (c *client) addVelocity(w *world.World, vx, vy, vz float64) {
	c.player.AddVelocity(vx, vy, vz)
	c.sendVelocity(w, c.player.Velocity())
}

func (c *client) knockVelocity(w *world.World, vx, vy, vz float64, when velocitySync) {
	c.syncVelocity(w, c.player.Knock(vx, vy, vz, c.player.Position().OnGround), when)
}

func (c *client) knockbackFromPoint(w *world.World, x, y, z float64, when velocitySync) {
	c.knockbackFromPointExtraBy(w, uuid.Nil, x, y, z, 0, 0, when)
}

func (c *client) knockbackFromPointExtraBy(w *world.World, pusher uuid.UUID, x, y, z, yaw, extra float64, when velocitySync) {
	var scale float64
	c.player.Attributes(func(a *player.Attributes) { scale = rules.KnockbackScale(a) })
	if scale == 0 {
		return
	}
	to := c.player.Position()
	vx, vy, vz := rules.KnockbackExtra(to.X-x, to.Z-z, 0, 0, scale, to.OnGround, c.srv.levelRng)
	if c.srv.listeningKnockback() {
		old := c.player.Velocity()
		v := player.KnockStep(old, vx, vy, vz, to.OnGround)
		if extra > 0 {
			vx, vy, vz = rules.KnockbackExtraOnly(yaw, extra, scale, to.OnGround)
			v = player.KnockStep(v, vx, vy, vz, to.OnGround)
		}
		c.applyPlayerKnockback(w, pusher, old, v, when)
		return
	}
	v := c.player.Knock(vx, vy, vz, to.OnGround)
	if extra > 0 {
		vx, vy, vz = rules.KnockbackExtraOnly(yaw, extra, scale, to.OnGround)
		v = c.player.Knock(vx, vy, vz, to.OnGround)
	}
	c.syncVelocity(w, v, when)
}

func (c *client) knockbackFromPointExtraOnlyBy(w *world.World, pusher uuid.UUID, yaw, extra float64, when velocitySync) {
	var scale float64
	c.player.Attributes(func(a *player.Attributes) { scale = rules.KnockbackScale(a) })
	if scale == 0 {
		return
	}
	onGround := c.player.Position().OnGround
	vx, vy, vz := rules.KnockbackExtraOnly(yaw, extra, scale, onGround)
	if c.srv.listeningKnockback() {
		old := c.player.Velocity()
		v := player.KnockStep(old, vx, vy, vz, onGround)
		c.applyPlayerKnockback(w, pusher, old, v, when)
		return
	}
	c.knockVelocity(w, vx, vy, vz, when)
}

func (c *client) arrowKnockback(w *world.World, flightVX, flightVZ, punch float64, full bool, when velocitySync) {
	c.arrowKnockbackBy(w, uuid.Nil, flightVX, flightVZ, punch, full, when)
}

func (c *client) arrowKnockbackBy(w *world.World, pusher uuid.UUID, flightVX, flightVZ, punch float64, full bool, when velocitySync) {
	var scale float64
	c.player.Attributes(func(a *player.Attributes) { scale = rules.KnockbackScale(a) })
	if scale == 0 {
		return
	}
	px, py, pz := rules.ArrowPunch(flightVX, flightVZ, punch, scale)
	var kx, ky, kz float64
	onGround := c.player.Position().OnGround
	if full {
		kx, ky, kz = rules.ArrowDefaultKnockback(flightVX, flightVZ, scale, onGround, c.srv.levelRng)
	}
	if kx == 0 && ky == 0 && kz == 0 && px == 0 && py == 0 && pz == 0 {
		return
	}
	if c.srv.listeningKnockback() {
		old := c.player.Velocity()
		v := old
		if full {
			v = player.KnockStep(v, kx, ky, kz, onGround)
		}
		v.X += px
		v.Y += py
		v.Z += pz
		c.applyPlayerKnockback(w, pusher, old, v, when)
		return
	}
	if full {
		c.player.Knock(kx, ky, kz, onGround)
	}
	c.player.AddVelocity(px, py, pz)
	c.syncVelocity(w, c.player.Velocity(), when)
}

func (c *client) applyPlayerKnockback(w *world.World, pusher uuid.UUID, old, target player.Velocity, when velocitySync) {
	dx, dy, dz := target.X-old.X, target.Y-old.Y, target.Z-old.Z
	if dx == 0 && dy == 0 && dz == 0 {
		return
	}
	kx, ky, kz, ok := c.srv.knockbackEvent(c.pluginSelf(), pusher, dx, dy, dz)
	if !ok {
		return
	}
	nv := player.Velocity{X: old.X + kx, Y: old.Y + ky, Z: old.Z + kz}
	c.player.SetVelocity(nv)
	c.syncVelocity(w, nv, when)
}

func (c *client) igniteForTicks(ticks int32) {
	c.igniteForTicksBy(ticks, nil)
}

func (c *client) handleClientCommand(r *protocol.Reader) error {
	action := r.ReadVarInt()
	if err := r.Err(); err != nil {
		return c.decodeFailure("client_command", err)
	}
	if action < 0 || action > protocol.ClientCommandRequestGameRuleValues {
		return c.decodeFailure("client_command",
			fmt.Errorf("client command carries action %d, which is not an action", action))
	}
	switch action {
	case protocol.ClientCommandPerformRespawn:
		if c.wonGame.Load() && !c.player.Vitals().Dead {
			return c.respawnFromCredits()
		}
		c.wonGame.Store(false)
		return c.respawn()
	case protocol.ClientCommandRequestStats:
		c.sendStats()
	case protocol.ClientCommandRequestGameRuleValues:
		c.sendGameRuleValues()
	}
	return nil
}

func setHealthPayload(v player.Vitals) []byte {
	var b protocol.Buffer
	b.PutF32(float32(v.Health))
	b.PutVarInt(v.Food)
	b.PutF32(float32(v.Saturation))
	return b.Bytes()
}

type sentHealth struct {
	mu      sync.Mutex
	set     bool
	health  float32
	food    int32
	satZero bool
}

func (s *sentHealth) record(v player.Vitals) {
	s.mu.Lock()
	s.set, s.health, s.food, s.satZero = true, float32(v.Health), v.Food, v.Saturation == 0
	s.mu.Unlock()
}

func (s *sentHealth) differs(v player.Vitals) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.set || float32(v.Health) != s.health || v.Food != s.food || (v.Saturation == 0) != s.satZero
}

func (c *client) sendHealth(v player.Vitals) {
	c.lastHealth.record(v)
	c.send(protocol.IDPlaySetHealth, setHealthPayload(v))
}

func (c *client) writeHealth() error {
	v := c.player.Vitals()
	c.lastHealth.record(v)
	return c.writePacket(protocol.IDPlaySetHealth, "set health", setHealthPayload(v))
}

func setExperiencePayload(v player.Vitals) []byte {
	var b protocol.Buffer
	b.PutF32(v.ExperienceProgress)
	b.PutVarInt(int32(v.ExperienceLevel))
	b.PutVarInt(int32(v.ExperienceTotal))
	return b.Bytes()
}

func (c *client) sendExperience() error {
	return c.writePacket(protocol.IDPlaySetExperience, "set experience", setExperiencePayload(c.player.Vitals()))
}

func damageEventPayload(victimID int32, damageType registry.DamageType, causeID, directID int32) []byte {
	return damageEventPayloadAt(victimID, damageType, causeID, directID, nil)
}

func damageEventPos(cause *damageCause) *[3]float64 {
	if cause == nil || !cause.eventPos {
		return nil
	}
	return &[3]float64{cause.x, cause.y, cause.z}
}

func damageEventPayloadAt(victimID int32, damageType registry.DamageType, causeID, directID int32, at *[3]float64) []byte {
	var b protocol.Buffer
	b.PutVarInt(victimID)
	b.PutVarInt(int32(damageType) - 1)
	b.PutVarInt(causeID)  // the entity responsible
	b.PutVarInt(directID) // the one that directly dealt it
	b.PutBool(at != nil)
	if at != nil {
		b.PutF64(at[0])
		b.PutF64(at[1])
		b.PutF64(at[2])
	}
	return b.Bytes()
}

func hurtAnimationPayload(victimID int32, yaw float32) []byte {
	var b protocol.Buffer
	b.PutVarInt(victimID)
	b.PutF32(yaw)
	return b.Bytes()
}

func hurtYaw(victim *client, cause *damageCause) float32 {
	var xd, zd float64
	switch {
	case cause == nil:
	case cause.flying:
		xd, zd = -cause.flightVX, -cause.flightVZ
	default:
		to := victim.player.Position()
		xd, zd = cause.x-to.X, cause.z-to.Z
	}
	return float32(math.Atan2(zd, xd)*57.2957763671875 - float64(victim.player.Position().Yaw))
}

func entityEventPayload(entityID int32, status uint8) []byte {
	var b protocol.Buffer
	b.PutI32(entityID)
	b.PutU8(status)
	return b.Bytes()
}

func combatEndPayload(duration int) []byte {
	var b protocol.Buffer
	b.PutVarInt(int32(duration))
	return b.Bytes()
}

func combatDeathPayload(entityID int32, message protocol.Text) []byte {
	var b protocol.Buffer
	b.PutVarInt(entityID)
	b.PutText(message)
	return b.Bytes()
}

func systemChatPayload(message protocol.Text, overlay bool) []byte {
	var b protocol.Buffer
	b.PutText(message)
	b.PutBool(overlay)
	return b.Bytes()
}

func entityVelocityPayload(entityID int32, vx, vy, vz float64) []byte {
	var b protocol.Buffer
	b.Grow(5 + 6 + 5)
	b.PutVarInt(entityID)
	b.PutLpVec3(vx, vy, vz)
	return b.Bytes()
}

func gameEventPayload(event uint8, value float32) []byte {
	var b protocol.Buffer
	b.PutU8(event)
	b.PutF32(value)
	return b.Bytes()
}

func (s *Server) entityClient(entityID int32) *client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.clients {
		if c.player.EntityID == entityID {
			return c
		}
	}
	return nil
}

func (c *client) abilityFlags() int8 {
	mayFly := c.abilityState().mayFly
	switch c.player.GameMode() {
	case protocol.GameModeCreative:
		flags := int8(protocol.AbilityInvulnerable | protocol.AbilityAllowFlying | protocol.AbilityCreative)
		if mayFly < 0 {
			flags &^= protocol.AbilityAllowFlying
		} else if c.flying.Load() {
			flags |= protocol.AbilityFlying
		}
		return flags
	case protocol.GameModeSpectator:
		return int8(protocol.AbilityInvulnerable | protocol.AbilityAllowFlying | protocol.AbilityFlying)
	default: // survival, adventure
		if mayFly > 0 {
			flags := int8(protocol.AbilityAllowFlying)
			if c.flying.Load() {
				flags |= protocol.AbilityFlying
			}
			return flags
		}
		return 0
	}
}

func (c *client) abilitiesPayload() []byte {
	var b protocol.Buffer
	b.PutI8(c.abilityFlags())
	st := c.abilityState()
	b.PutF32(st.flySpeed)
	b.PutF32(st.walkSpeed) // field of view modifier
	return b.Bytes()
}

var gameModeNames = []string{
	"survival",
	"creative",
	"adventure",
	"spectator",
}

func configGameMode(name string) int32 {
	for mode, candidate := range gameModeNames {
		if strings.EqualFold(candidate, name) {
			return int32(mode)
		}
	}
	return protocol.GameModeSurvival
}

func (c *client) stepOnRedstoneOre(pos player.Position, around rules.Habitat) {
	if c.player.GameMode() == protocol.GameModeSpectator || !around.OnGround || around.Sneaking || !rules.IsRedstoneOre(around.Ground) {
		return
	}
	dims := c.dims(c.player.Appearance().Pose)
	x, y, z, _ := rules.OnPosCell(c.theWorld(), pos.X, pos.Y, pos.Z, dims.Width/2)
	c.lightRedstoneOre(x, y, z)
}

func (c *client) stepEvent(was, now player.Position, look player.Appearance, inWater bool) {
	if c.flying.Load() || now.OnGround && look.Sneaking {
		return
	}
	w := c.theWorld()
	crouching := look.Pose == protocol.PoseSneaking
	gx, gy, gz, ground := rules.OnPosCell(w, now.X, now.Y, now.Z, c.dims(look.Pose).Width/2)
	dx, dy, dz := now.X-was.X, now.Y-was.Y, now.Z-was.Z
	stepped, swam := c.steps.Advance(rules.Stride{
		DX: dx, DY: dy, DZ: dz,
		Climbing: rules.IsClimbableSupport(ground), InWater: inWater, SupportAir: ground == 0,
		OnGround: now.OnGround, Crouching: crouching, Swimming: look.Swimming,
	})
	play := func(snd rules.StepSound) {
		if snd.Event != registry.SoundNone {
			c.srv.broadcastLazySoundIDExcept(w, c, snd.Event, protocol.SoundCategoryPlayer, now.X, now.Y, now.Z, snd.Volume, snd.Pitch)
		}
	}
	swim := func() {
		play(rules.StepSound{Event: registry.SoundEntityPlayerSwim, Volume: rules.SwimSoundVolume(dx, dy, dz),
			Pitch: rules.SwimSoundPitch(rand.Float32(), rand.Float32())})
	}
	switch {
	case stepped:
		step, muffled := rules.PlayerStepSounds(ground, w.BlockAt(gx, gy+1, gz), inWater)
		if inWater {
			swim()
		}
		play(step)
		play(muffled)
		if chime, ok := c.crystal.Chime(ground, int64(c.srv.ticksRun.Load()), rand.Float32); ok {
			play(chime)
		}
		c.srv.gameEvent(w, rules.GameEventStep, now.X, now.Y, now.Z, c.gameEventContext(ground))
	case swam:
		swim()
		c.srv.gameEvent(w, rules.GameEventSwim, now.X, now.Y, now.Z, c.gameEventContext(ground))
	}
}

func (c *client) splashEvent(was, now player.Position, inWater bool) {
	entered := inWater && !c.wasInWater && c.waterSeen
	c.wasInWater, c.waterSeen = inWater, true
	if !entered || c.player.GameMode() == protocol.GameModeSpectator {
		return
	}
	w := c.theWorld()
	event, volume := rules.PlayerSplashSound(now.X-was.X, now.Y-was.Y, now.Z-was.Z)
	c.srv.broadcastSoundIDExcept(w, c, event, protocol.SoundCategoryPlayer, now.X, now.Y, now.Z,
		volume, rules.SwimSoundPitch(rand.Float32(), rand.Float32()))
	c.srv.gameEvent(w, rules.GameEventSplash, now.X, now.Y, now.Z, c.gameEventContext(0))
}

func (c *client) playHurtSound(sound registry.Sound) {
	pos := c.player.Position()
	c.srv.broadcastSoundIDExcept(c.theWorld(), c, sound, protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z, 1, 1)
}

func (c *client) smashDust(ground uint16, now player.Position, fall float64) {
	pending := false
	c.player.UpdateVitals(func(v *player.Vitals) {
		pending = v.SpawnExtraParticlesOnFall
		v.SpawnExtraParticlesOnFall = false
	})
	if !pending {
		return
	}
	w := c.theWorld()
	bx, by, bz := rules.StandingBlock(w, now.X, now.Y, now.Z, playerWidth(c)/2)
	c.srv.sendBlockParticles(w, protocol.ParticleBlock, ground,
		float64(bx)+0.5, float64(by)+1.0, float64(bz)+0.5, 0.3, 0.3, 0.3, 0.15,
		int32(math.Min(math.Max(50*fall, 0), 200)))
}
