package server

import (
	"fmt"
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/chatsecurity"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const (
	actionAddPlayer      = 0x01
	actionInitializeChat = 0x02
	actionUpdateGameMode = 0x04
	actionUpdateListed   = 0x08
	actionUpdateLatency  = 0x10
	actionUpdateHat      = 0x80

	skinPartHat = 0x40
)

func putProperties(b *protocol.Buffer, props []player.Property) {
	b.PutVarInt(int32(len(props)))
	for _, prop := range props {
		b.PutString(prop.Name)
		b.PutString(prop.Value)
		b.PutBool(prop.Signature != "")
		if prop.Signature != "" {
			b.PutString(prop.Signature)
		}
	}
}

type playerInfoEntry struct {
	player  *player.Player
	session *chatsecurity.Session
}

func playerInfo(players ...playerInfoEntry) []byte {
	var b protocol.Buffer
	b.PutU8(actionAddPlayer | actionInitializeChat | actionUpdateGameMode | actionUpdateListed | actionUpdateLatency | actionUpdateHat)
	b.PutVarInt(int32(len(players)))

	for _, entry := range players {
		p := entry.player
		b.PutUUID(p.UUID)

		b.PutString(p.Name)
		putProperties(&b, p.Properties)
		putChatSession(&b, entry.session)
		b.PutVarInt(p.GameMode())                            // Update Game Mode
		b.PutBool(true)                                      // Update Listed
		b.PutVarInt(p.Latency())                             // Update Latency
		b.PutBool(p.Appearance().SkinParts&skinPartHat != 0) // Update Hat
	}
	return b.Bytes()
}

func playerInfoLatency(players []*player.Player) []byte {
	var b protocol.Buffer
	b.PutU8(actionUpdateLatency)
	b.PutVarInt(int32(len(players)))
	for _, p := range players {
		b.PutUUID(p.UUID)
		b.PutVarInt(p.Latency())
	}
	return b.Bytes()
}

func playerInfoHat(p *player.Player) []byte {
	var b protocol.Buffer
	b.PutU8(actionUpdateHat)
	b.PutVarInt(1)
	b.PutUUID(p.UUID)
	b.PutBool(p.Appearance().SkinParts&skinPartHat != 0)
	return b.Bytes()
}

func playerInfoGameMode(p *player.Player) []byte {
	var b protocol.Buffer
	b.PutU8(actionUpdateGameMode)
	b.PutVarInt(1)
	b.PutUUID(p.UUID)
	b.PutVarInt(p.GameMode())
	return b.Bytes()
}

func playerInfoRemove(p *player.Player) []byte {
	var b protocol.Buffer
	b.PutVarInt(1)
	b.PutUUID(p.UUID)
	return b.Bytes()
}

func spawnPlayer(p *player.Player) []byte {
	pos := p.Position()

	var b protocol.Buffer
	b.PutVarInt(p.EntityID)
	b.PutUUID(p.UUID)
	b.PutVarInt(protocol.EntityTypePlayer)
	b.PutF64(pos.X)
	b.PutF64(pos.Y)
	b.PutF64(pos.Z)
	b.PutLpVec3(0, 0, 0) // velocity, which the client works out from the moves we send
	b.PutAngle(pos.Pitch)
	b.PutAngle(pos.Yaw)
	b.PutAngle(pos.Yaw)
	b.PutVarInt(0) // no type-specific data
	return b.Bytes()
}

func spawnPlayerAt(p *player.Player, t trackedPosition) []byte {
	var b protocol.Buffer
	b.PutVarInt(p.EntityID)
	b.PutUUID(p.UUID)
	b.PutVarInt(protocol.EntityTypePlayer)
	b.PutF64(float64(t.x) / positionStep)
	b.PutF64(float64(t.y) / positionStep)
	b.PutF64(float64(t.z) / positionStep)
	b.PutLpVec3(0, 0, 0)
	b.PutU8(t.pitch)
	b.PutU8(t.yaw)
	b.PutU8(t.yaw)
	b.PutVarInt(0)
	return b.Bytes()
}

func appearanceFlags(look player.Appearance) uint8 {
	var flags uint8
	if look.Sneaking {
		flags |= protocol.EntityFlagSneaking
	}
	if look.Sprinting {
		flags |= protocol.EntityFlagSprinting
	}
	if look.Swimming {
		flags |= protocol.EntityFlagSwimming
	}
	if look.FallFlying {
		flags |= protocol.EntityFlagFlying
	}
	return flags
}

func playerFlags(p *player.Player, fire bool) uint8 {
	effects := p.Effects()
	return playerFlagsFrom(p, fire, rules.InvisibleToOthers(p.GameMode(), effects), rules.Glowing(effects))
}

func playerFlagsFrom(p *player.Player, fire, invisible, glowing bool) uint8 {
	look := p.Appearance()
	flags := appearanceFlags(look) | onFireBit(fire)
	if invisible {
		flags |= protocol.EntityFlagInvisible
	}
	if glowing || look.Glowing {
		flags |= protocol.EntityFlagGlowing
	}
	return flags
}

func playerMetadata(p *player.Player, includeHealth bool) []byte {
	look := p.Appearance()
	v := p.Vitals()
	sleep := p.Sleep()

	flags := playerFlags(p, rules.OnFire(&v))
	pose := look.Pose
	if sleep.Lying {
		pose = protocol.PoseSleeping
	}

	var b protocol.Buffer
	b.PutVarInt(p.EntityID)
	b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
	b.PutU8(flags)
	customName{wire: look.Name, visible: look.NameVisible}.putMetadata(&b, customName{})
	if look.Silent {
		b.PutMetadata(protocol.MetadataIndexSilent, protocol.MetadataBoolean)
		b.PutBool(true)
	}
	if look.NoGravity {
		b.PutMetadata(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean)
		b.PutBool(true)
	}
	if v.AirSupply != rules.MaxAirSupply {
		b.PutMetadata(protocol.MetadataIndexAir, protocol.MetadataVarInt)
		b.PutVarInt(int32(v.AirSupply))
	}
	b.PutMetadata(protocol.MetadataIndexPose, protocol.MetadataPose)
	b.PutVarInt(pose)
	if v.TicksFrozen != 0 {
		b.PutMetadata(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt)
		b.PutVarInt(int32(v.TicksFrozen))
	}
	if v.ArrowCount != 0 {
		b.PutMetadata(protocol.MetadataIndexArrowCount, protocol.MetadataVarInt)
		b.PutVarInt(int32(v.ArrowCount))
	}
	if v.StingerCount != 0 {
		b.PutMetadata(protocol.MetadataIndexStingerCount, protocol.MetadataVarInt)
		b.PutVarInt(int32(v.StingerCount))
	}
	if sleep.Lying {
		b.PutMetadata(protocol.MetadataIndexSleepingPos, protocol.MetadataOptionalPosition)
		b.PutBool(true)
		b.PutPosition(sleep.X, sleep.Y, sleep.Z)
	}
	if state := handStateOf(look); state != 0 {
		b.PutMetadata(protocol.MetadataIndexHandState, protocol.MetadataByte)
		b.PutU8(state)
	}
	if v.Dead && includeHealth {
		b.PutMetadata(protocol.MetadataIndexLivingHealth, protocol.MetadataFloat)
		b.PutF32(0)
	}
	mainHand := int32(protocol.MainHandRight)
	if look.LeftHanded {
		mainHand = protocol.MainHandLeft
	}
	b.PutMetadata(protocol.MetadataIndexMainHand, protocol.MetadataHumanoidArm)
	b.PutVarInt(mainHand)
	b.PutMetadata(protocol.MetadataIndexSkinParts, protocol.MetadataByte)
	b.PutU8(look.SkinParts)
	body := bodyNow(p, bodyShown{})
	putBodyMetadata(&b, body, len(body.particles) > 0, body.ambient, body.absorption != 0)
	if v.Score != 0 {
		b.PutMetadata(protocol.MetadataIndexScore, protocol.MetadataVarInt)
		b.PutVarInt(v.Score)
	}
	putShoulderMetadata(&b, p.Shoulders(), false)
	b.EndMetadata()
	return b.Bytes()
}

func putShoulderMetadata(b *protocol.Buffer, sh player.Shoulders, all bool) {
	for _, side := range []struct {
		index uint8
		tag   nbt.CompoundTag
	}{{protocol.MetadataIndexShoulderLeft, sh.Left}, {protocol.MetadataIndexShoulderRight, sh.Right}} {
		variant, ok := shoulderParrotVariant(side.tag)
		if !ok && !all {
			continue
		}
		b.PutMetadata(side.index, protocol.MetadataOptionalVarInt)
		if ok {
			b.PutVarInt(variant + 1)
		} else {
			b.PutVarInt(0)
		}
	}
}

func shoulderMetadata(p *player.Player) []byte {
	var b protocol.Buffer
	b.PutVarInt(p.EntityID)
	putShoulderMetadata(&b, p.Shoulders(), true)
	b.EndMetadata()
	return b.Bytes()
}

func shoulderParrotVariant(shoulder nbt.CompoundTag) (int32, bool) {
	if !hasShoulder(shoulder) {
		return 0, false
	}
	tag := shoulder.Entries()
	if id, _ := nbt.Get[nbt.String](tag, "id"); string(id) != entity.TypeParrot.Name() {
		return 0, false
	}
	v, _ := nbt.IntValue(tag["Variant"])
	return max(0, min(v, 4)), true
}

func scoreMetadata(p *player.Player) []byte {
	var b protocol.Buffer
	b.PutVarInt(p.EntityID)
	b.PutMetadata(protocol.MetadataIndexScore, protocol.MetadataVarInt)
	b.PutVarInt(p.Vitals().Score)
	b.EndMetadata()
	return b.Bytes()
}

func burningMetadata(p *player.Player, flagsChanged, fire bool, airChanged bool, air int, frozenChanged bool, frozen int, arrowsChanged bool, arrows int, stingersChanged bool, stingers int) []byte {
	var b protocol.Buffer
	b.PutVarInt(p.EntityID)
	if flagsChanged {
		b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
		b.PutU8(playerFlags(p, fire))
	}
	if airChanged {
		b.PutMetadata(protocol.MetadataIndexAir, protocol.MetadataVarInt)
		b.PutVarInt(int32(air))
	}
	if frozenChanged {
		b.PutMetadata(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt)
		b.PutVarInt(int32(frozen))
	}
	if arrowsChanged {
		b.PutMetadata(protocol.MetadataIndexArrowCount, protocol.MetadataVarInt)
		b.PutVarInt(int32(arrows))
	}
	if stingersChanged {
		b.PutMetadata(protocol.MetadataIndexStingerCount, protocol.MetadataVarInt)
		b.PutVarInt(int32(stingers))
	}
	b.EndMetadata()
	return b.Bytes()
}

func onFireBit(fire bool) uint8 {
	if fire {
		return protocol.EntityFlagOnFire
	}
	return 0
}

func swingArm(p *player.Player, hand int32) []byte {
	return swingAnimationPayload(p.EntityID, hand)
}

func swingAttackArm(p *player.Player, held protocol.ItemStack) []byte {
	return swingAnimationWith(p.EntityID, protocol.HandMain, registry.StackAttackAnimation(held))
}

func swingAnimationPayload(entityID, hand int32) []byte {
	return swingAnimationWith(entityID, hand, registry.DefaultSwingAnimation)
}

func swingAnimationWith(entityID, hand int32, anim registry.SwingAnimation) []byte {
	var b protocol.Buffer
	b.PutVarInt(entityID)
	b.PutVarInt(hand)
	b.PutVarInt(anim.Type)
	b.PutVarInt(anim.Duration)
	return b.Bytes()
}

func entityAnimationPayload(entityID int32, animation uint8) []byte {
	var b protocol.Buffer
	b.PutVarInt(entityID)
	b.PutU8(animation)
	return b.Bytes()
}

func playerEquipment(p *player.Player) []byte {
	var stacks [8]protocol.ItemStack
	p.Inventory(func(inv *player.Inventory) {
		slots := [...]int{
			player.HotbarSlot + int(inv.Selected), // main hand
			player.OffHandSlot,                    // off hand
			player.ArmorSlot + 3,                  // feet
			player.ArmorSlot + 2,                  // legs
			player.ArmorSlot + 1,                  // chest
			player.ArmorSlot,                      // head
		}
		for i, s := range slots {
			stacks[i] = inv.Slots[s]
		}
		stacks[6], stacks[7] = inv.Body, inv.Saddle // EquipmentSlot.BODY, SADDLE
	})

	var shown []int
	for i, st := range stacks {
		if i < 6 || !st.Empty() {
			shown = append(shown, i)
		}
	}
	var b protocol.Buffer
	b.PutVarInt(p.EntityID)
	for n, i := range shown {
		entry := uint8(i)
		if n < len(shown)-1 {
			entry |= 0x80
		}
		b.PutU8(entry)
		b.PutSlot(stacks[i])
	}
	return b.Bytes()
}

func attributesPayload(entityID int32, attrs []player.AttributeInstance) []byte {
	var b protocol.Buffer
	b.PutVarInt(entityID)
	b.PutVarInt(int32(len(attrs)))
	for _, a := range attrs {
		b.PutVarInt(a.Attribute.ID)
		b.PutF64(a.Base)
		b.PutVarInt(int32(len(a.Modifiers)))
		for _, m := range a.Modifiers {
			b.PutString(m.ID)
			b.PutF64(m.Amount)
			b.PutVarInt(int32(m.Operation))
		}
	}
	return b.Bytes()
}

func playerAttributes(p *player.Player) []byte {
	var attrs []player.AttributeInstance
	p.Attributes(func(a *player.Attributes) { attrs = a.Syncable() })
	return attributesPayload(p.EntityID, attrs)
}

func (c *client) refreshAttributes(effects []effect.Instance) {
	creative := c.player.GameMode() == protocol.GameModeCreative
	look := c.player.Appearance()
	crouching := look.Pose == protocol.PoseSneaking
	v := c.player.Vitals()
	var underfootAir bool
	if v.TicksFrozen > 0 {
		pos := c.player.Position()
		dims := c.dims(c.player.Appearance().Pose)
		underfootAir = rules.FrostSlowAir(c.theWorld(), pos.X, pos.Y, pos.Z, dims.Width/2, pos.OnGround)
	}
	c.player.AttributesWithEquipment(func(a *player.Attributes, now player.Equipment) {
		rules.UpdateEquipmentAttributes(a, now)
		rules.UpdateStateAttributes(a, creative, look.Sprinting, crouching)
		rules.UpdateFreezeAttributes(a, v.TicksFrozen, underfootAir)
		rules.UpdateEffectAttributes(a, effects)
	})
}

func (c *client) introduceAttributes() error {
	c.refreshAttributes(c.player.Effects())
	var attrs []player.AttributeInstance
	c.player.Attributes(func(a *player.Attributes) { attrs = a.Introduce() })
	return c.writePacket(protocol.IDPlayUpdateAttributes, "update attributes", attributesPayload(c.player.EntityID, attrs))
}

func (c *client) tickAttributes() {
	c.refreshAttributes(c.player.Effects())
	c.tickPackLocated()
	var dirty []player.AttributeInstance
	c.player.Attributes(func(a *player.Attributes) { dirty = a.TakeDirty() })
	if len(dirty) > 0 {
		c.srv.broadcastWorld(c.theWorld(), protocol.IDPlayUpdateAttributes, attributesPayload(c.player.EntityID, dirty))
	}
}

func removeEntity(p *player.Player) []byte {
	var b protocol.Buffer
	b.PutVarInt(1)
	b.PutVarInt(p.EntityID)
	return b.Bytes()
}

func bodyVisibleTo(body, viewer *client) bool {
	return rules.SpectatorBodyVisible(
		viewer.player.GameMode() == protocol.GameModeSpectator,
		body.player.GameMode() == protocol.GameModeSpectator,
		body.camera.Load() == nil) && !body.bodyGone.Load() && !viewer.hides(body.player.EntityID)
}

func bodyVisibleToSnap(body, viewer *pairedPlayer) bool {
	return rules.SpectatorBodyVisible(viewer.spectator, body.spectator, body.onOwnCamera) && !body.gone && !viewer.c.hides(body.c.player.EntityID)
}

func (s *Server) tickDeadBodies() {
	s.mu.RLock()
	clients := s.clientsLocked()
	between := s.corpseExpirySeam
	s.mu.RUnlock()
	for _, c := range clients {
		if !c.joined() || !c.player.Vitals().Dead || c.holdsDropped.Load() {
			continue
		}
		if c.deadHealthPending.Load() {
			continue
		}
		c.trackMu.Lock()
		expired := false
		if !c.traveling.Load() {
			c.player.UpdateVitals(func(v *player.Vitals) {
				if v.Dead {
					v.DeathTime++
					expired = v.DeathTime >= corpseTicks
				}
			})
		}
		c.trackMu.Unlock()
		if !expired {
			continue
		}
		if between != nil {
			between()
		}
		c.expireCorpse()
	}
}

func (c *client) expireCorpse() {
	c.trackMu.Lock()
	if c.traveling.Load() || c.player.Vitals().DeathTime < corpseTicks {
		c.trackMu.Unlock()
		return
	}
	wasGone := c.bodyGone.Swap(true)
	w := c.theWorld()
	for _, viewer := range c.seenBy.list {
		viewer.sendIn(w, protocol.IDPlayEntityEvent,
			entityEventPayload(c.player.EntityID, protocol.EntityStatusDeathPoof))
		viewer.sendIn(w, protocol.IDPlayRemoveEntities, removeEntity(c.player))
	}
	c.seenBy.clear()
	c.srv.playerPairEpoch.Add(1)
	var trigger mobEffectTrigger
	if !wasGone {
		trigger = c.takeDeathEffects()
	}
	c.trackMu.Unlock()

	c.srv.fireMobEffectTrigger(trigger)
	c.trackMu.Lock()
	drop := !c.traveling.Load() && c.player.Vitals().DeathTime >= corpseTicks
	if drop {
		c.holdsDropped.Store(true)
	}
	c.trackMu.Unlock()
	if drop {
		c.sendChunksAsync()
	}
}

func (c *client) showPlayer(p *player.Player, w *world.World, withBody bool) {
	c.send(protocol.IDPlayPlayerInfoUpdate, playerInfo(playerInfoEntry{player: p}))
	if withBody {
		c.sendAllIn(w, playerPairing(p, spawnPlayer(p)))
	}
}

func playerPairing(p *player.Player, spawn []byte) []outbound {
	return bundle(pairing(
		outbound{id: protocol.IDPlaySpawnEntity, data: spawn},
		outbound{id: protocol.IDPlayEntityMetadata, data: playerMetadata(p, true)},
		outbound{id: protocol.IDPlayUpdateAttributes, data: playerAttributes(p)},
		outbound{id: protocol.IDPlayEntityEquipment, data: playerEquipment(p)},
	))
}

func (c *client) broadcastEquipment() {
	c.srv.broadcastWorldExcept(c.theWorld(), c, protocol.IDPlayEntityEquipment, playerEquipment(c.player))
}

func (c *client) updateAppearance(change func(*player.Appearance)) {
	// Posted outside lookMu: a vibration reaches the world's lock.
	switch item, edge := c.changeAppearance(change); edge {
	case useStarted: // vanilla: LivingEntity.startUsingItem
		c.useVibration(item, rules.GameEventItemInteractStart)
	case useEnded: // vanilla: LivingEntity.stopUsingItem
		c.useVibration(item, rules.GameEventItemInteractFinish)
	}
}

type useEdge uint8

const (
	useUnchanged useEdge = iota
	useStarted
	useEnded
)

func (c *client) changeAppearance(change func(*player.Appearance)) (item protocol.ItemStack, edge useEdge) {
	c.lookMu.Lock()
	defer c.lookMu.Unlock()
	was := c.player.Appearance()
	look := was
	change(&look)
	c.refreshPose(&look)
	if look == was {
		return protocol.ItemStack{}, useUnchanged
	}
	switch {
	case look.Eating && !was.Eating:
		c.player.Inventory(func(inv *player.Inventory) {
			c.useItem = inv.Slots[rules.SlotOfHand(inv, look.EatingHand)]
		})
		c.useSpent = false
		edge = useStarted
	case was.Eating && !look.Eating && !c.useSpent:
		edge = useEnded
	}
	c.player.SetAppearance(look)
	if (was.SkinParts^look.SkinParts)&skinPartHat != 0 {
		c.srv.broadcast(protocol.IDPlayPlayerInfoUpdate, playerInfoHat(c.player))
	}
	c.srv.broadcastWorld(c.theWorld(), protocol.IDPlayEntityMetadata, playerMetadata(c.player, true))
	if (was.Eating && !look.Eating) || (was.SpinAttack && !look.SpinAttack) {
		c.srv.broadcastWorld(c.theWorld(), protocol.IDPlayEntityMetadata,
			handStateMetadata(c.player, handStateOf(look)))
	}
	return c.useItem, edge
}

func (c *client) spendUse() {
	c.lookMu.Lock()
	c.useSpent = true
	c.lookMu.Unlock()
}

func (c *client) useVibration(item protocol.ItemStack, event rules.GameEvent) {
	if !registry.StackInteractVibrations(item) {
		return
	}
	pos := c.player.Position()
	c.gameEventAt(event, pos.X, pos.Y, pos.Z, 0)
}

func (c *client) refreshPose(look *player.Appearance) {
	sleep := c.player.Sleep()
	look.FallFlying = c.fallFlying.Load()
	desired := rules.DesiredPose(sleep.Lying, look.Swimming, look.FallFlying, look.SpinAttack,
		look.Sneaking, c.flying.Load())
	free := c.player.GameMode() == protocol.GameModeSpectator || c.isPassenger()
	if pose, ok := rules.PlayerPose(desired, free, c.poseFits); ok {
		look.Pose = pose
	}
}

func (c *client) dims(pose rules.Pose) rules.PlayerDimensions {
	d := rules.PlayerDimensionsOf(pose)
	if pose == protocol.PoseSleeping {
		return d
	}
	var scale float64
	c.player.Attributes(func(a *player.Attributes) {
		scale = a.Value(registry.AttributeScale)
	})
	return d.Scaled(float64(float32(scale)))
}

func (c *client) sized(p entity.Player) entity.Player {
	d := c.dims(c.player.Appearance().Pose)
	p.Width, p.Height, p.EyeHeight = d.Width, d.Height, d.EyeHeight
	return p
}

func (c *client) projectileTarget(pos player.Position, unhittable bool) entity.ArrowTarget {
	d := c.dims(c.player.Appearance().Pose)
	return entity.SizedPlayerTarget(c.player.EntityID, pos.X, pos.Y, pos.Z, d.Width, d.Height, d.EyeHeight, unhittable)
}

// Pose fitting checks blocks only. Vanilla also checks entity collisions.
func (c *client) poseFits(pose rules.Pose) bool {
	dims := c.dims(pose)
	pos := c.player.Position()
	const shave = 1e-7
	return !c.theWorld().BoxCollides(
		pos.X-dims.Width/2+shave, pos.Y+shave, pos.Z-dims.Width/2+shave,
		pos.X+dims.Width/2-shave, pos.Y+dims.Height-shave, pos.Z+dims.Width/2-shave)
}

func (c *client) inRangeOfGround() bool {
	if !c.poseFits(c.player.Appearance().Pose) {
		return false
	}
	w := rules.PlayerDimensionsOf(c.player.Appearance().Pose).Width
	pos := c.player.Position()
	const shave = 1e-7
	return c.theWorld().BoxCollides(
		pos.X-w/2+shave, pos.Y-1+shave, pos.Z-w/2+shave,
		pos.X+w/2-shave, pos.Y-shave, pos.Z+w/2-shave)
}

func handStateOf(look player.Appearance) uint8 {
	var state uint8
	if look.Eating {
		state = protocol.EntityFlagHandActive
		if look.EatingHand == protocol.HandOff {
			state |= protocol.EntityFlagActiveHandOff
		}
	}
	if look.SpinAttack {
		state |= protocol.EntityFlagSpinAttack
	}
	return state
}

func handStateMetadata(p *player.Player, state uint8) []byte {
	var b protocol.Buffer
	b.PutVarInt(p.EntityID)
	b.PutMetadata(protocol.MetadataIndexHandState, protocol.MetadataByte)
	b.PutU8(state)
	b.EndMetadata()
	return b.Bytes()
}

func sleepEndMetadata(p *player.Player) []byte {
	look := p.Appearance()
	pose := look.Pose
	var b protocol.Buffer
	b.PutVarInt(p.EntityID)
	b.PutMetadata(protocol.MetadataIndexPose, protocol.MetadataPose)
	b.PutVarInt(pose)
	b.PutMetadata(protocol.MetadataIndexSleepingPos, protocol.MetadataOptionalPosition)
	b.PutBool(false)
	b.EndMetadata()
	return b.Bytes()
}

func (c *client) swimmingNow(look player.Appearance) bool {
	if c.flying.Load() {
		return false
	}
	if !look.Sprinting {
		return false
	}
	if c.isPassenger() {
		return false
	}
	w := c.theWorld()
	dims := c.dims(look.Pose)
	pos := c.player.Position()
	inWater, eyesIn, _ := entity.BoxInWater(w, pos.X, pos.Y, pos.Z,
		dims.Width, dims.Height, pos.Y+dims.EyeHeight)
	if look.Swimming {
		return inWater
	}
	return eyesIn && rules.IsWater(w.BlockAt(
		int32(math.Floor(pos.X)), int32(math.Floor(pos.Y)), int32(math.Floor(pos.Z))))
}

func (c *client) updateSwimming() {
	c.updateAppearance(func(a *player.Appearance) {
		a.Swimming = c.swimmingNow(*a)
	})
}

func (c *client) hidePlayer(p *player.Player) {
	c.send(protocol.IDPlayRemoveEntities, removeEntity(p))
	c.send(protocol.IDPlayPlayerInfoRemove, playerInfoRemove(p))
}

// Keep packet-quantized coordinates and angles as the delta baseline to avoid cumulative drift.
type trackedPosition struct {
	x, y, z    int64
	yaw, pitch uint8
	onGround   bool
	known      bool // false until the player has been spawned for anyone
}

func track(pos player.Position) trackedPosition {
	return trackedPosition{
		x:        encodeStep(pos.X),
		y:        encodeStep(pos.Y),
		z:        encodeStep(pos.Z),
		yaw:      encodeAngle(pos.Yaw),
		pitch:    encodeAngle(pos.Pitch),
		onGround: pos.OnGround,
		known:    true,
	}
}

func clampBodyPitch(pitch float32) float32 {
	return min(max(pitch, -90), 90)
}

func snapLook(yaw, pitch float32) (float32, float32) {
	return command.WrapDegrees(yaw), clampBodyPitch(command.WrapDegrees(pitch))
}

func absSnapLook(yaw, pitch float32) (float32, float32) {
	return float32(math.Mod(float64(yaw), 360)), clampBodyPitch(float32(math.Mod(float64(pitch), 360)))
}

const positionStep = 4096

func encodeStep(coordinate float64) int64 {
	return int64(math.Round(coordinate * positionStep))
}

func encodeAngle(degrees float32) uint8 {
	return uint8(int32(math.Floor(math.Mod(float64(degrees), 360) * 256 / 360)))
}

const maxStep = math.MaxInt16

const (
	movedThresholdSq    = 128
	teleportResyncAfter = 400
	forcedPosPeriod     = 60
)

func inTrackingRange(px, pz, ex, ez float64, rangeChunks, pct int, radius int32) bool {
	limit := trackingRangeBlocks(rangeChunks, pct, radius)
	dx, dz := px-ex, pz-ez
	if dx*dx+dz*dz > float64(limit*limit) {
		return false
	}
	entityChunk := world.ChunkPos{X: world.ChunkOf(ex), Z: world.ChunkOf(ez)}
	playerChunk := world.ChunkPos{X: world.ChunkOf(px), Z: world.ChunkOf(pz)}
	return world.InViewOf(entityChunk, playerChunk, radius)
}

func trackingRangeBlocks(rangeChunks, pct int, radius int32) int {
	return min(int(radius)*16, pct*rangeChunks*16/100)
}

func pairing(packets ...outbound) []outbound {
	out := packets[:0]
	for _, p := range packets {
		if p.data != nil {
			out = append(out, p)
		}
	}
	return out
}

func spawnAndMetadata(spawn, metadata []byte) []outbound {
	return bundle(pairing(outbound{id: protocol.IDPlaySpawnEntity, data: spawn}, outbound{id: protocol.IDPlayEntityMetadata, data: metadata}))
}

func bundle(packets []outbound) []outbound {
	out := make([]outbound, 0, len(packets)+2)
	out = append(out, outbound{id: protocol.IDPlayBundleDelimiter})
	out = append(out, packets...)
	return append(out, outbound{id: protocol.IDPlayBundleDelimiter})
}

type showTo struct {
	c *client
	w *world.World
}

func (t showTo) send(packetID int32, data []byte) { t.c.sendIn(t.w, packetID, data) }

func (c *client) writeAll(packets []outbound) error {
	if err := c.conn.WritePacketsCached(len(packets), func(i int) (int32, []byte, *protocol.CachedPacket) {
		return packets[i].id, packets[i].data, packets[i].shared
	}); err != nil {
		return fmt.Errorf("write send-off: %w", err)
	}
	return nil
}

func (s *Server) forgetObserver(c *client) {
	for _, k := range observerTrackers() {
		k.forget(s, c)
	}
	s.forgetBodies(c)
}

func (s *Server) observerRemovals(c *client) []int32 {
	var ids []int32
	for _, k := range observerTrackers() {
		ids = k.held(s, c, ids)
	}
	s.mu.RLock()
	for _, other := range s.clients {
		if other == c {
			continue
		}
		other.trackMu.Lock()
		held := other.seenBy.has(c)
		other.trackMu.Unlock()
		if held {
			ids = append(ids, other.player.EntityID)
		}
	}
	s.mu.RUnlock()
	return ids
}

func (s *Server) forgetBodies(traveler *client) {
	defer s.playerPairEpoch.Add(1)
	s.mu.RLock()
	for _, other := range s.clients {
		other.trackMu.Lock()
		other.seenBy.delete(traveler)
		other.trackMu.Unlock()
	}
	s.mu.RUnlock()
	traveler.trackMu.Lock()
	traveler.seenBy.clear()
	traveler.trackMu.Unlock()
}

func (s *Server) recordBody(w *world.World, arrived *client) {
	defer s.playerPairEpoch.Add(1)
	s.mu.RLock()
	arrived.trackMu.Lock()
	for _, other := range s.clients {
		if other != arrived && other.theWorld() == w && bodyVisibleTo(arrived, other) {
			arrived.seenBy.add(other)
		}
	}
	arrived.trackMu.Unlock()
	s.mu.RUnlock()
}

type pairedPlayer struct {
	c      *client
	w      *world.World
	x, z   float64
	radius int32

	spectator   bool
	onOwnCamera bool
	gone        bool
	wonGame     bool
	joined      bool

	changedAt uint64
}

type pairingInputs struct {
	w                      *world.World
	x, z                   float64
	radius                 int32
	spectator, onOwnCamera bool
	gone, wonGame, joined  bool
	hidden                 *map[int32]struct{}
	pct                    int32
}

type pairingStamp struct {
	in        pairingInputs
	set       bool
	changedAt uint64
}

func (s *Server) tickPlayerTracking() {
	s.mu.RLock()
	tick := s.trackingTick()
	epoch := s.playerPairEpoch.Load()
	pct := s.entityBroadcastRange.Load()
	present := make([]pairedPlayer, 0, len(s.clients))
	for _, c := range s.clients {
		pos := c.player.Position()
		p := pairedPlayer{
			c: c, w: c.theWorld(), x: pos.X, z: pos.Z, radius: c.chunkRadius(),
			spectator:   c.player.GameMode() == protocol.GameModeSpectator,
			onOwnCamera: c.camera.Load() == nil,
			gone:        c.bodyGone.Load(),
			wonGame:     c.wonGame.Load(),
			joined:      c.joined(),
		}
		in := pairingInputs{p.w, p.x, p.z, p.radius, p.spectator, p.onOwnCamera,
			p.gone, p.wonGame, p.joined, c.hidden.Load(), pct}
		if !c.pairing.set || c.pairing.in != in {
			c.pairing.set, c.pairing.in, c.pairing.changedAt = true, in, tick
		}
		p.changedAt = c.pairing.changedAt
		present = append(present, p)
	}
	s.mu.RUnlock()

	incremental := s.prevPass.ok && s.prevPass.tick+1 == tick && s.prevPass.epoch == epoch
	s.prevPass.tick, s.prevPass.epoch, s.prevPass.ok = tick, epoch, true
	var changed []int
	if incremental {
		for i := range present {
			if present[i].changedAt == tick {
				changed = append(changed, i)
			}
		}
	}

	s.mu.RLock()
	trackSeam := s.playerTrackSeam
	s.mu.RUnlock()
	if trackSeam != nil {
		trackSeam()
	}

	type settle struct {
		viewer *client
		body   *client
		w      *world.World
		pair   bool
	}
	var settles []settle
	pairing := false
	if !incremental || len(changed) > 0 {
		for i := range present {
			present[i].c.trackIdx = i
		}
		told := make([]bool, len(present))
		rng := int(pct)
		for j := range present {
			body := &present[j]
			if body.wonGame {
				continue
			}
			// Transfer tracking state under the mover's lock.
			body.c.trackMu.Lock()
			if incremental && body.changedAt != tick {
				for _, i := range changed {
					viewer := &present[i]
					if !viewer.joined || i == j || viewer.w != body.w {
						continue
					}
					seen := inTrackingRange(viewer.x, viewer.z, body.x, body.z,
						registry.EntityTypePlayer.Size().TrackingRange, rng, viewer.radius) && bodyVisibleToSnap(body, viewer)
					held := body.c.seenBy.has(viewer.c)
					switch {
					case seen && !held:
						body.c.seenBy.add(viewer.c)
						settles = append(settles, settle{viewer: viewer.c, body: body.c, w: viewer.w, pair: true})
						pairing = true
					case !seen && held:
						body.c.seenBy.delete(viewer.c)
						settles = append(settles, settle{viewer: viewer.c, body: body.c, w: viewer.w})
					}
				}
				body.c.trackMu.Unlock()
				continue
			}
			clear(told)
			for _, holder := range body.c.seenBy.list {
				if i := holder.trackIdx; i < len(present) && present[i].c == holder {
					told[i] = true
				}
			}
			for i := range present {
				viewer := &present[i]
				if !viewer.joined || i == j || viewer.w != body.w {
					continue
				}
				seen := inTrackingRange(viewer.x, viewer.z, body.x, body.z,
					registry.EntityTypePlayer.Size().TrackingRange, rng, viewer.radius) && bodyVisibleToSnap(body, viewer)
				switch {
				case seen && !told[i]:
					body.c.seenBy.add(viewer.c)
					settles = append(settles, settle{viewer: viewer.c, body: body.c, w: viewer.w, pair: true})
					pairing = true
				case !seen && told[i]:
					body.c.seenBy.delete(viewer.c)
					settles = append(settles, settle{viewer: viewer.c, body: body.c, w: viewer.w})
				}
			}
			body.c.trackMu.Unlock()
		}
	}

	s.mu.RLock()
	sendSeam := s.playerSendSeam
	s.mu.RUnlock()
	if sendSeam != nil && pairing {
		sendSeam()
	}

	for _, st := range settles {
		if !st.pair {
			st.body.trackMu.Lock()
			if st.body.seenBy.has(st.viewer) {
				st.body.trackMu.Unlock()
				continue
			}
			st.viewer.sendAllIn(st.w, []outbound{{id: protocol.IDPlayRemoveEntities, data: removeEntity(st.body.player)}})
			st.body.trackMu.Unlock()
			continue
		}
		// Hold the tracking lock across the send so a move cannot overtake the spawn.
		st.body.trackMu.Lock()
		if st.body.theWorld() != st.w || st.viewer.theWorld() != st.w ||
			st.body.traveling.Load() || st.viewer.traveling.Load() {
			st.body.seenBy.delete(st.viewer)
			s.playerPairEpoch.Add(1)
			st.body.trackMu.Unlock()
			continue
		}
		if packets := st.body.movementPackets(moveTick{teleported: true}); len(packets) != 0 {
			for _, holder := range st.body.seenBy.list {
				for _, packet := range packets {
					holder.sendIn(st.w, packet.id, packet.data)
				}
			}
		}
		st.body.tracked = track(st.body.player.Position())
		st.body.seenBy.add(st.viewer)
		packets := playerPairing(st.body.player, spawnPlayerAt(st.body.player, st.body.tracked))
		st.viewer.sendAllIn(st.w, packets)
		st.body.trackMu.Unlock()
	}

	// Only the tick goroutine touches the schedule, so the off ticks take no lock.
	var movements sendList
	for _, body := range present {
		mt := body.c.movement.stepDue(registry.EntityTypePlayer.Size().UpdateInterval, false)
		if !mt.gate {
			continue
		}
		body.c.trackMu.Lock()
		if packets := body.c.movementPackets(mt); len(packets) != 0 {
			for _, viewer := range body.c.seenBy.list {
				movements.addAll(viewer, nil, packets)
			}
		}
		body.c.trackMu.Unlock()
	}
	movements.send()
}

func (c *client) move(pos player.Position, own bool) {
	c.moveStep(pos, own, false)
}

func (c *client) moveReported(pos player.Position) {
	pos, ok := c.pluginMove(pos)
	if !ok {
		return
	}
	c.moveStep(pos, true, true)
}

func (c *client) moveStep(pos player.Position, own, checked bool) {
	c.tp.mu.Lock()
	was, moved := c.moveHeldChecked(pos, own, checked)
	fall := c.tp.fall
	c.tp.fall = nil
	c.tp.mu.Unlock()
	if fall != nil {
		c.trackMovement(fall[0], fall[1])
	}
	if moved && own {
		c.trackMovement(was, pos)
	}
}

// The caller holds c.tp.mu.
func (c *client) moveHeld(pos player.Position, own bool) (was player.Position, moved bool) {
	return c.moveHeldChecked(pos, own, false)
}

func (c *client) moveHeldChecked(pos player.Position, own, checked bool) (was player.Position, moved bool) {
	if own && c.ignoreMove(pos) || c.player.Vitals().Dead || c.wonGame.Load() {
		return player.Position{}, false
	}
	if sl := c.player.Sleep(); sl.Lying {
		p := c.player.Position()
		dx, dy, dz := p.X-pos.X, p.Y-pos.Y, p.Z-pos.Z
		if dx*dx+dy*dy+dz*dz > 1 {
			c.send(protocol.IDPlaySyncPosition, c.awaitTeleport(command.Move{Pos: p}))
		}
		return player.Position{}, false
	}
	if checked && c.refuseStep(pos) {
		return player.Position{}, false
	}
	was = c.player.Position()
	if own {
		if at := c.bouncedAt.Swap(0); at != 0 && c.srv.ticksRun.Load() >= at {
			was.OnGround = false
		}
	}
	movement := player.Velocity{X: pos.X - was.X, Y: pos.Y - was.Y, Z: pos.Z - was.Z}
	if own {
		c.priorDY.Store(math.Float64bits(c.player.KnownMovement().Y))
	}
	c.player.SetKnownMovement(movement)
	if own && checked {
		c.noteMovement(movement.X, movement.Y, movement.Z)
	}

	c.noteFloating(was, pos)
	c.recordMovement(pos)
	return was, true
}

func (c *client) sendMovement(pos player.Position) {
	c.player.SetPosition(pos)
	c.bouncedAt.Store(0)
	if c.moveSeam != nil {
		c.moveSeam()
	}
	c.tellObserversTeleported()
}

func (c *client) tellObserversTeleported() {
	c.trackMu.Lock()
	c.tellObserversTeleportedLocked()
	c.trackMu.Unlock()
}

func (c *client) tellObserversTeleportedLocked() {
	w := c.dimension().w
	for _, p := range c.movementPackets(moveTick{teleported: true}) {
		for _, r := range c.seenBy.list {
			r.sendIn(w, p.id, p.data)
		}
	}
}

func (c *client) recordMovement(pos player.Position) {
	c.player.SetPosition(pos)
	if c.moveSeam != nil {
		c.moveSeam()
	}
	c.trackMu.Lock()
	now := track(pos)
	if c.tracked.known && !inOneStep(now.x-c.tracked.x, now.y-c.tracked.y, now.z-c.tracked.z) {
		c.tellObserversTeleportedLocked()
	}
	c.trackMu.Unlock()
}

// The caller holds trackMu.
func (c *client) movementPackets(mt moveTick) []outbound {
	was := c.tracked
	if !was.known {
		return nil
	}
	pos := c.player.Position()
	abs := bodyPose{x: pos.X, y: pos.Y, z: pos.Z, yaw: pos.Yaw, pitch: pos.Pitch}
	now, packet, ok := moveDiff(c.player.EntityID, was, track(pos), abs, mt, 0)
	if !ok {
		return nil
	}
	c.tracked = now
	packets := []outbound{packet}

	if now.yaw != was.yaw || now.pitch != was.pitch {
		var head protocol.Buffer
		head.PutVarInt(c.player.EntityID)
		head.PutU8(now.yaw)
		packets = append(packets, outbound{id: protocol.IDPlayHeadRotation, data: head.Bytes()})
	}
	return packets
}

const (
	teleportEntityLen    = 5 + 1 + 3*8 + 2*4 + 1
	entityPositionRotLen = 5 + 5 + 3*2 + 2
)

func inOneStep(dx, dy, dz int64) bool {
	return dx >= -maxStep && dx <= maxStep &&
		dy >= -maxStep && dy <= maxStep &&
		dz >= -maxStep && dz <= maxStep
}

func (c *client) sendPlayerInfo(others []*client) error {
	c.srv.chatOrderMu.Lock()
	everyone := make([]playerInfoEntry, 0, len(others)+1)
	everyone = append(everyone, playerInfoEntry{c.player, c.chatSession})
	for _, other := range others {
		everyone = append(everyone, playerInfoEntry{other.player, other.chatSession})
	}
	c.srv.chatOrderMu.Unlock()
	// Keep queued updates behind the join snapshot even if its write stalls.
	if err := c.writePacket(protocol.IDPlayPlayerInfoUpdate, "player info update", playerInfo(everyone...)); err != nil {
		return err
	}
	if c.srv.plugins != nil {
		for _, other := range others {
			if other.pluginListName.Load() != nil {
				c.send(protocol.IDPlayPlayerInfoUpdate, other.pluginListNamePacket())
			}
		}
	}

	c.srv.mu.RLock()
	joinSeam := c.srv.playerJoinSeam
	bodiesSeam := c.srv.playerJoinBodiesSeam
	c.srv.mu.RUnlock()
	if bodiesSeam != nil {
		bodiesSeam()
	}
	for _, other := range others {
		if other.dimension() != c.dimension() {
			continue
		}
		p := other.player
		// Record the viewer and capture the spawn baseline in the same trackMu hold.
		if !bodyVisibleTo(other, c) {
			continue
		}
		other.trackMu.Lock()
		held := other.seenBy.has(c)
		if !held {
			other.seenBy.add(c)
		}
		c.srv.playerPairEpoch.Add(1)
		spawn := spawnPlayerAt(p, other.tracked)
		other.trackMu.Unlock()
		if held {
			continue
		}
		if joinSeam != nil {
			joinSeam()
		}
		if err := c.writeAll(playerPairing(p, spawn)); err != nil {
			return err
		}
	}

	if err := c.writePacket(protocol.IDPlayEntityMetadata, "entity metadata", playerMetadata(c.player, false)); err != nil {
		return err
	}
	return c.introduceAttributes()
}
