package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type fluidKind struct {
	block      registry.Block
	source     uint16
	item       registry.Item
	fillSound  registry.Sound
	emptySound registry.Sound

	neutral bool
}

func (f fluidKind) emptyCategory() int32 {
	if f.neutral {
		return protocol.SoundCategoryNeutral
	}
	return protocol.SoundCategoryBlock
}

var fluids = []fluidKind{
	{
		block:      registry.BlockWater,
		source:     registry.BlockWater.DefaultState(),
		item:       registry.ItemWaterBucket,
		fillSound:  registry.SoundItemBucketFill,
		emptySound: registry.SoundItemBucketEmpty,
	},
	{
		block:      registry.BlockLava,
		source:     registry.BlockLava.DefaultState(),
		item:       registry.ItemLavaBucket,
		fillSound:  registry.SoundItemBucketFillLava,
		emptySound: registry.SoundItemBucketEmptyLava,
	},
}

func mobBucketPour(item registry.Item) fluidKind {
	pour := fluids[0]
	pour.emptySound = registry.SoundItemBucketEmptyFish
	if item == registry.ItemAxolotlBucket {
		pour.emptySound = registry.SoundItemBucketEmptyAxolotl
	}
	if item == registry.ItemTadpoleBucket {
		pour.emptySound = registry.SoundItemBucketEmptyTadpole
	}
	pour.neutral = true
	return pour
}

func fluidOf(b registry.Block) (fluidKind, bool) {
	for _, fluid := range fluids {
		if fluid.block == b {
			return fluid, true
		}
	}
	return fluidKind{}, false
}

func (c *client) handleUseBucket(hand int32) bool {
	held := c.heldItem(hand)
	if held.Empty() {
		return false
	}
	heldItem := registry.Item(held.ItemID)
	var pour fluidKind
	for _, fluid := range fluids {
		if fluid.item == heldItem {
			pour = fluid
			break
		}
	}
	if registry.Item(held.ItemID) == registry.ItemSulfurCubeBucket {
		return c.emptySulfurCubeBucket(hand, held)
	}
	if _, mob := entity.BucketMobKind(registry.Item(held.ItemID)); mob {
		pour = mobBucketPour(heldItem)
	}
	w := c.theWorld()
	pos := c.player.Position()
	fx, fy, fz := pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z
	dirX, dirY, dirZ := entity.LookVector(pos.Yaw, pos.Pitch)
	reach := c.blockRange()
	if pour.source != 0 {
		return c.pourBucket(w, pour, fx, fy, fz, dirX*reach, dirY*reach, dirZ*reach, hand, held)
	}
	if registry.Item(held.ItemID) != registry.ItemBucket {
		return false
	}
	hit, ok := w.ClipBlocks(fx, fy, fz, dirX*reach, dirY*reach, dirZ*reach, rules.BucketScoopable)
	if !ok {
		return false
	}
	if !rules.MayUseItemAt(c.player.GameMode(), held, adventureTarget(w, hit.X, hit.Y, hit.Z, hit.State)) || !c.mayInteractAt(hit.X, hit.Z) {
		return false
	}
	target, fluidBlock, ok := rules.BucketScoopTarget(hit.State)
	if !ok {
		return false
	}
	pickup := pickupFor(fluidBlock)
	filled := protocol.ItemStack{ItemID: int32(pickup.item), Count: 1}
	filled, ok = c.pluginBucket(hand, true, hit.X, hit.Y, hit.Z, hit.Face, held, filled)
	if !ok {
		return false
	}
	c.srv.pickUpBlock(w, hit.X, hit.Y, hit.Z, target, pickup)
	c.gameEventAtCell(rules.GameEventFluidPickup, hit.X, hit.Y, hit.Z)
	c.srv.broadcastSoundIDExcept(w, c,
		pickup.sound, protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z, 1.0, 1.0)
	c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
	c.filledResult(hand, filled, true)
	c.filledBucketAdvancements(filled)
	return true
}

func (c *client) pourBucket(w *world.World, pour fluidKind, fx, fy, fz, dx, dy, dz float64, hand int32, held protocol.ItemStack) bool {
	hit, ok := w.ClipBlocks(fx, fy, fz, dx, dy, dz, nil)
	if !ok {
		return false
	}
	if !rules.MayUseItemAt(c.player.GameMode(), held, adventureTarget(w, hit.X, hit.Y, hit.Z, hit.State)) || !c.mayInteractAt(hit.X, hit.Z) {
		return false
	}
	offset := protocol.FaceOffset[hit.Face]
	nx, ny, nz := hit.X+offset[0], hit.Y+offset[1], hit.Z+offset[2]
	useX, useY, useZ := nx, ny, nz
	state := pour.source
	creative := c.player.GameMode() == protocol.GameModeCreative
	waterlogs := false
	if pour.block == registry.BlockWater && blocklogic.IsLiquidBlockContainer(registry.BlockOf(hit.State)) {
		useX, useY, useZ = hit.X, hit.Y, hit.Z
		if logged, ok := rules.CanPlaceLiquid(pour.block, hit.State, c.player.Appearance().Sneaking, creative); ok {
			nx, ny, nz = useX, useY, useZ
			state, waterlogs = logged, true
		}
	}
	old := w.BlockAt(nx, ny, nz)
	if !waterlogs {
		if logged, ok := rules.CanPlaceLiquid(pour.block, old, false, creative); ok {
			state, waterlogs = logged, true
		}
	}
	if !waterlogs && old != state && !rules.CanBeReplacedByFluid(old) {
		return false
	}
	result := protocol.ItemStack{ItemID: int32(registry.ItemBucket), Count: 1}
	if creative {
		result = held
	}
	result, ok = c.pluginBucket(hand, false, nx, ny, nz, hit.Face, held, result)
	if !ok {
		return false
	}
	evaporates := pour.block == registry.BlockWater && w.WaterEvaporates(nx, ny, nz)
	if evaporates {
		c.srv.evaporateWater(w, nx, ny, nz, c)
	} else {
		changed := old != state
		if changed {
			if !waterlogs {
				c.srv.dropWashedOutBlock(w, nx, ny, nz, old)
			} else {
				c.srv.waterlogEffects(w, old, nx, ny, nz)
			}
			prev, wrote := w.SwapBlock(nx, ny, nz, state)
			if wrote {
				old = prev
				c.srv.markChanged(w, nx, ny, nz)
				c.srv.relightAsync(w, nx, nz)
			} else if w.BlockAt(nx, ny, nz) != state {
				return false
			} else {
				changed = false
			}
		}
		c.srv.broadcastSoundIDExcept(w, c, pour.emptySound, pour.emptyCategory(),
			float64(nx)+0.5, float64(ny)+0.5, float64(nz)+0.5, 1.0, 1.0)
		if changed {
			c.srv.blockChanged(w, nx, ny, nz, old)
		}
	}
	if c.srv.releaseBucketMob(c.dimension(), held, useX, useY, useZ) {
		c.gameEventAtCell(rules.GameEventEntityPlace, useX, useY, useZ)
	} else if !evaporates {
		c.gameEventAtCell(rules.GameEventFluidPlace, nx, ny, nz)
	}
	c.placedBlockAdvancements(w, useX, useY, useZ, held)
	c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
	c.filledResult(hand, result, true)
	return true
}

func (s *Server) evaporateWater(w *world.World, x, y, z int32, except *client) {
	s.broadcastSoundIDExcept(w, except,
		registry.SoundBlockFireExtinguish, protocol.SoundCategoryBlock,
		float64(x)+0.5, float64(y)+0.5, float64(z)+0.5,
		0.5, 2.6+(s.soundRng.Float32()-s.soundRng.Float32())*0.8)
	px, py, pz := float64(x), float64(y), float64(z)
	s.sendParticlePayload(w, motionParticlesPayload(protocol.ParticleLargeSmoke, px, py, pz,
		1, 1, 1, 0, 0, 0, 8, particleRandomAlternative), px, py, pz)
}

func (s *Server) pourFluidAt(w *world.World, x, y, z int32, fluid fluidKind, event bool) bool {
	old := w.BlockAt(x, y, z)
	same := old == fluid.source
	logged, ownCell := rules.CanPlaceLiquid(fluid.block, old, false, false)
	if !same && !ownCell && !rules.CanBeReplacedByFluid(old) {
		return false
	}
	if fluid.block == registry.BlockWater && w.WaterEvaporates(x, y, z) {
		s.evaporateWater(w, x, y, z, nil)
		return true
	}
	state := fluid.source
	if same {
		state = old
	} else if ownCell {
		state = logged
	} else {
		s.dropWashedOutBlock(w, x, y, z, old)
	}
	if state != old {
		if !w.SetBlock(x, y, z, state) {
			return false
		}
		s.markChanged(w, x, y, z)
		s.relightAsync(w, x, z)
		if ownCell {
			s.waterlogEffects(w, old, x, y, z)
		}
	}
	s.broadcastSoundID(w,
		fluid.emptySound, fluid.emptyCategory(),
		float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)
	if event {
		s.cellEvent(w, rules.GameEventFluidPlace, x, y, z)
	}

	if !same {
		s.blockChanged(w, x, y, z, old)
	}
	return true
}

func (s *Server) waterlogEffects(w *world.World, old uint16, x, y, z int32) {
	_, sound, _ := blocklogic.PlaceWater(old)
	if sound == registry.SoundNone {
		return
	}
	s.broadcastSoundID(w, sound, protocol.SoundCategoryBlock,
		float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1, 1)
	if registry.StateLit(old) {
		s.gameEvent(w, rules.GameEventBlockChange, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, rules.GameEventContext{})
	}
}

func (s *Server) dropWashedOutBlock(w *world.World, x, y, z int32, state uint16) {
	if state == airBlockState {
		return
	}
	s.rollBlockLoot(w, x, y, z, state, &rules.LootContext{
		BlockState: state,
		HasBlock:   true,
		BlockAt: func(dx, dy, dz int32) uint16 {
			return w.BlockAt(x+dx, y+dy, z+dz)
		},
		Level: s.lootLevelAtBlock(w, x, y, z),
	})
}

type bucketPickup struct {
	block registry.Block
	item  registry.Item
	sound registry.Sound
}

func pickupFor(b registry.Block) bucketPickup {
	if b == registry.BlockPowderSnow {
		return bucketPickup{b, registry.ItemPowderSnowBucket, registry.SoundItemBucketFillPowderSnow}
	}
	fluid, _ := fluidOf(b)
	return bucketPickup{b, fluid.item, fluid.fillSound}
}

func (s *Server) pickUpBlock(w *world.World, x, y, z int32, after uint16, pickup bucketPickup) bool {
	old := w.BlockAt(x, y, z)
	if !w.SetBlock(x, y, z, after) {
		return false
	}
	s.markChanged(w, x, y, z)
	s.relightAsync(w, x, z)
	if pickup.block == registry.BlockPowderSnow {
		s.broadcastLevelEvent(w, protocol.WorldEventBlockBreak, x, y, z, int32(old))
	}
	s.blockChanged(w, x, y, z, old)
	return true
}

func (c *client) replaceHeldWith(hand int32, stack protocol.ItemStack) {
	c.putInHand(hand, stack, false)
}

func (c *client) putInHand(hand int32, stack protocol.ItemStack, onlyIfEmpty bool) bool {
	var payload []byte
	c.player.Inventory(func(inv *player.Inventory) {
		slot := rules.SlotOfHand(inv, hand)
		if onlyIfEmpty && !inv.Slots[slot].Empty() {
			return
		}
		payload, _ = c.setSlotUnder(inv, slot, stack)
	})
	if payload == nil {
		return false
	}
	if err := c.writePacket(protocol.IDPlayContainerSlot, "set container slot", payload); err != nil {
		c.log.Debug("sending the held item failed", "error", err)
	}
	c.broadcastEquipment()
	return true
}
