package server

import (
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const playerBaseAttackDamage = 1.0

type spearCharge struct {
	hand    int32
	item    int32
	ticks   int32
	active  bool
	stabbed map[int32]int32
}

func (c *client) handleUseSpear(hand int32) bool {
	if c.player.Vitals().Dead || c.player.GameMode() == protocol.GameModeSpectator {
		return false
	}
	held := c.heldItem(hand)
	if held.Empty() || registry.StackKineticWeapon(held) == nil {
		return false
	}
	c.eatMu.Lock()
	eating := c.eat.ticks > 0
	c.eatMu.Unlock()
	c.bowMu.Lock()
	drawing := c.bow.ticks > 0
	c.bowMu.Unlock()
	c.shieldMu.Lock()
	raised := c.raise.raised
	c.shieldMu.Unlock()
	if eating || drawing || raised {
		return false
	}
	c.spearMu.Lock()
	if c.spear.active {
		c.spearMu.Unlock()
		return false
	}
	c.spear = spearCharge{hand: hand, item: held.ItemID, active: true, stabbed: map[int32]int32{}}
	c.spearMu.Unlock()
	c.updateAppearance(func(a *player.Appearance) { a.Eating = true; a.EatingHand = hand })
	if k := registry.StackKineticWeapon(held); k.Sound != registry.SoundNone {
		pos := c.player.Position()
		c.srv.broadcastSoundIDExcept(c.theWorld(), c, k.Sound, protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z, 1, 1)
	}
	return true
}

func (c *client) releaseSpear() {
	c.spearMu.Lock()
	was := c.spear.active
	c.spear = spearCharge{}
	c.spearMu.Unlock()
	if was {
		c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
	}
}

func (c *client) tickSpearCharge() {
	c.spearMu.Lock()
	sp := c.spear
	c.spearMu.Unlock()
	if !sp.active {
		return
	}
	v := c.player.Vitals()
	held := c.heldItem(sp.hand)
	k := registry.StackKineticWeapon(held)
	if v.Dead || v.GameMode == protocol.GameModeSpectator || held.ItemID != sp.item || k == nil {
		c.releaseSpear()
		return
	}
	c.spearMu.Lock()
	still := c.spear.active
	if still {
		c.spear.ticks++
	}
	c.spearMu.Unlock()
	if !still {
		return
	}
	used := int(sp.ticks)
	if used < int(k.Delay) {
		return
	}
	used -= int(k.Delay)

	w := c.theWorld()
	pos := c.player.Position()
	minReach, maxReach, margin := rules.AttackReach(held, v.GameMode == protocol.GameModeCreative, c.entityRange())
	lx, ly, lz := entity.LookVector(pos.Yaw, pos.Pitch)
	movement := c.player.KnownMovement()
	forward := movement.X*lx + movement.Y*ly + movement.Z*lz
	ray := entity.PiercingRay{
		EyeX: pos.X, EyeY: pos.Y + c.dims(c.player.Appearance().Pose).EyeHeight, EyeZ: pos.Z,
		LookX: lx, LookY: ly, LookZ: lz,
		MinReach: minReach, MaxReach: maxReach, Margin: margin, Forward: forward,
	}
	players, mobs, hits := c.piercingTargets(w, ray)
	damageType := registry.StackDamageType(held)
	if damageType == 0 {
		damageType = rules.DamageTypePlayerAttack
	}
	var mobVel map[int]([3]float64)
	for _, i := range hits {
		if i >= len(players) {
			if mobVel == nil {
				mobVel = map[int][3]float64{}
				c.srv.mobsMu.Lock()
			}
			m := mobs[i-len(players)].mob
			mobVel[i] = m.KnownSpeed()
		}
	}
	if mobVel != nil {
		c.srv.mobsMu.Unlock()
	}
	affected := false
	for _, b := range c.piercingBodies(w, ray) {
		if at, ok := sp.stabbed[b.id]; ok && sp.ticks-at < k.ContactCooldown {
			continue
		}
		sp.stabbed[b.id] = sp.ticks
		stab, damage, ok := entity.KineticContact(k, used, 1, forward*20, 0, playerBaseAttackDamage)
		if !ok {
			continue
		}
		pw := registry.PiercingWeapon{DealsKnockback: stab.Knockback}
		affected = c.stabBody(b, held, pw, damageType, damage, 1, stab.DealsDamage) || affected
	}
	for _, i := range hits {
		var id int32
		var target [3]float64 // the body's movement per tick
		if i < len(players) {
			p := players[i]
			id = p.player.EntityID
			m := p.player.KnownMovement()
			target = [3]float64{m.X, m.Y, m.Z}
		} else {
			m := mobs[i-len(players)].mob
			id = m.ID
			target = mobVel[i]
		}
		if at, ok := sp.stabbed[id]; ok && sp.ticks-at < k.ContactCooldown {
			continue
		}
		sp.stabbed[id] = sp.ticks
		stab, damage, ok := entity.KineticContact(k, used, 1, forward*20,
			(lx*target[0]+ly*target[1]+lz*target[2])*20, playerBaseAttackDamage)
		if !ok {
			continue
		}
		pw := registry.PiercingWeapon{DealsKnockback: stab.Knockback}
		var hit bool
		if i < len(players) {
			hit = c.stabPlayer(players[i], held, pw, damageType, damage, 1, stab.DealsDamage)
			if stab.Dismount {
				players[i].StopRiding()
				hit = true
			}
		} else {
			ent := mobs[i-len(players)]
			hit = c.stabMob(ent, held, pw, damageType, damage, 1, stab.DealsDamage)
			if stab.Dismount && c.srv.dismountStabbed(ent) {
				hit = true
			}
		}
		affected = affected || hit
	}
	if affected {
		c.srv.broadcastWorld(w, protocol.IDPlayEntityEvent, entityEventPayload(c.player.EntityID, protocol.EntityStatusKineticHit))
		if progress := c.advancements.Load(); progress != nil {
			progress.SpearMobs(len(sp.stabbed), time.Now())
		}
	}
}
