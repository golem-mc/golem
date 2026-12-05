package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

type DispenseBehaviour int8

const (
	DispenseDrop DispenseBehaviour = iota
	DispenseArrow
	DispenseThrown
	DispenseFluidBucket
	DispenseEmptyBucket
	DispenseTNT
	DispenseBoneMeal
	DispenseShears
	DispenseBrush
	DispenseFlintAndSteel
	DispenseGlowstone
	DispenseGlassBottle
	DispenseSpawnEgg
	DispenseBoat
	DispenseShulkerBox
	DispenseFireCharge
	DispenseEquipment
	DispenseOptionalEquipment
	DispenseHoneycomb
	DispenseSulfurBlock
	DispenseMinecart
	DispenseFirework
	DispenseWindCharge
	DispenseArmorStand
	DispenseChest
	DispenseWaterBottle
)

func DispenseBehaviourOf(stack protocol.ItemStack) DispenseBehaviour {
	switch registry.Item(stack.ItemID) {
	case registry.ItemArmorStand:
		return DispenseArmorStand
	case registry.ItemChest:
		return DispenseChest
	case registry.ItemPotion:
		return DispenseWaterBottle
	case registry.ItemArrow, registry.ItemTippedArrow, registry.ItemSpectralArrow:
		return DispenseArrow
	case registry.ItemEgg, registry.ItemBrownEgg, registry.ItemBlueEgg, registry.ItemSnowball,
		registry.ItemSplashPotion, registry.ItemLingeringPotion, registry.ItemExperienceBottle:
		return DispenseThrown
	case registry.ItemWaterBucket, registry.ItemLavaBucket, registry.ItemPowderSnowBucket,
		registry.ItemCodBucket, registry.ItemSalmonBucket, registry.ItemAxolotlBucket,
		registry.ItemTadpoleBucket, registry.ItemSulfurCubeBucket,
		registry.ItemPufferfishBucket, registry.ItemTropicalFishBucket:
		return DispenseFluidBucket
	case registry.ItemBucket:
		return DispenseEmptyBucket
	case registry.ItemTnt:
		return DispenseTNT
	case registry.ItemBoneMeal:
		return DispenseBoneMeal
	case registry.ItemBrush:
		return DispenseBrush
	case registry.ItemShears:
		return DispenseShears
	case registry.ItemFlintAndSteel:
		return DispenseFlintAndSteel
	case registry.ItemGlowstone:
		return DispenseGlowstone
	case registry.ItemGlassBottle:
		return DispenseGlassBottle
	case registry.ItemMinecart, registry.ItemChestMinecart, registry.ItemFurnaceMinecart,
		registry.ItemTntMinecart, registry.ItemHopperMinecart, registry.ItemCommandBlockMinecart:
		return DispenseMinecart
	case registry.ItemFireworkRocket:
		return DispenseFirework
	case registry.ItemWindCharge:
		return DispenseWindCharge
	case registry.ItemFireCharge:
		return DispenseFireCharge
	case registry.ItemHoneycomb:
		return DispenseHoneycomb
	case registry.ItemCarvedPumpkin, registry.ItemWitherSkeletonSkull:
		return DispenseOptionalEquipment
	}
	if _, egg := registry.SpawnEggEntity(registry.Item(stack.ItemID)); egg {
		return DispenseSpawnEgg
	}
	if registry.Item(stack.ItemID).InTag(registry.ItemTagIDBoats) {
		return DispenseBoat
	}
	if registry.Item(stack.ItemID).IsShulkerBox() {
		return DispenseShulkerBox
	}
	if _, worn := registry.StackEquippable(stack); worn {
		return DispenseEquipment
	}
	if registry.Item(stack.ItemID).InTag(registry.ItemTagIDSulfurCubeSwallowable) {
		return DispenseSulfurBlock
	}
	return DispenseDrop
}

const (
	DispenseProjectilePower      = 1.1
	DispenseProjectileInaccuracy = 6.0

	DispensePotionPower      = DispenseProjectilePower * 1.25
	DispensePotionInaccuracy = DispenseProjectileInaccuracy * 0.5

	DispenseTNTFuse = 80

	dispenseProjectileDistance = 0.7
	dispenseProjectileLift     = 0.1

	dispenseDropSpread = 0.0172275 * 6
)

func DispenseBoatSpot(x, y, z int32, face int32, width float64, inWater bool) (px, py, pz float64, yaw float32) {
	offset := protocol.FaceOffset[face]
	out := 0.5625 + width/2
	lift := 0.0
	if inWater {
		lift = 1.0
	}
	px = float64(x) + 0.5 + float64(offset[0])*out
	py = float64(y) + 0.5 + float64(float32(offset[1])*1.125) + lift
	pz = float64(z) + 0.5 + float64(offset[2])*out
	switch face {
	case protocol.FaceWest:
		yaw = 90
	case protocol.FaceNorth:
		yaw = 180
	case protocol.FaceEast:
		yaw = 270
	}
	return px, py, pz, yaw
}

func DispenseMinecartSpot(x, y, z int32, face int32, front, below uint16, frontAir bool) (px, py, pz float64, ok bool) {
	railTag := registry.TagIDRails
	rail := front
	lift := 0.1
	if !registry.BlockOf(front).InTag(railTag) {
		if !frontAir || !registry.BlockOf(below).InTag(railTag) {
			return 0, 0, 0, false
		}
		rail, lift = below, -0.9
	}
	switch registry.StateValue(rail, registry.PropShape) {
	case "ascending_east", "ascending_west", "ascending_north", "ascending_south":
		if lift > 0 || face != protocol.FaceBottom {
			lift += 0.5
		}
	}
	offset := protocol.FaceOffset[face]
	return float64(x) + 0.5 + float64(offset[0])*1.125,
		float64(y) + float64(offset[1]) + lift,
		float64(z) + 0.5 + float64(offset[2])*1.125, true
}

func DispenseFireworkStart(x, y, z int32, face int32) (px, py, pz float64) {
	const out = 0.5000099999997474
	offset := protocol.FaceOffset[face]
	return float64(x) + 0.5 + float64(offset[0])*out,
		float64(y) + 0.5 + float64(offset[1])*out,
		float64(z) + 0.5 + float64(offset[2])*out
}

func DispenseShulkerFacing(face int32, belowEmpty bool) (int32, string) {
	if !belowEmpty {
		face = protocol.FaceTop
	}
	return face, [...]string{"down", "up", "north", "south", "west", "east"}[face]
}

func DispenseSlot(b Block, dice *rules.JavaRandom) int {
	slot := -1
	j := int32(1)
	stacks := b.Stacks()
	for i := range stacks {
		if stacks[i].Empty() {
			continue
		}
		if dice.NextIntBound(j) == 0 {
			slot = i
		}
		j++
	}
	return slot
}

func DispenseDropMotion(dice *rules.JavaRandom, x, y, z int32, face int32) (px, py, pz, vx, vy, vz float64) {
	offset := protocol.FaceOffset[face]
	dx, dy, dz := float64(offset[0]), float64(offset[1]), float64(offset[2])
	drop := 0.15625
	if face == protocol.FaceBottom || face == protocol.FaceTop {
		drop = 0.125
	}
	r := dice.NextDouble()*0.1 + 0.2
	px = float64(x) + 0.5 + dx*0.7
	py = float64(y) + 0.5 + dy*0.7 - drop
	pz = float64(z) + 0.5 + dz*0.7
	vx = dice.Triangle(dx*r, dispenseDropSpread)
	vy = dice.Triangle(0.2, dispenseDropSpread)
	vz = dice.Triangle(dz*r, dispenseDropSpread)
	return px, py, pz, vx, vy, vz
}

func DispenseProjectileStart(x, y, z int32, face int32) (px, py, pz float64) {
	offset := protocol.FaceOffset[face]
	return float64(x) + 0.5 + float64(offset[0])*dispenseProjectileDistance,
		float64(y) + 0.5 + float64(offset[1])*dispenseProjectileDistance + dispenseProjectileLift,
		float64(z) + 0.5 + float64(offset[2])*dispenseProjectileDistance
}

func DispenseFireChargeStart(x, y, z int32, face int32) (px, py, pz float64) {
	offset := protocol.FaceOffset[face]
	return float64(x) + 0.5 + float64(offset[0]),
		float64(y) + 0.5 + float64(offset[1]),
		float64(z) + 0.5 + float64(offset[2])
}

func DispenseGiveBack(b Block, slot int, stack protocol.ItemStack) protocol.ItemStack {
	tryMoveInItem(b, &stack, slot, isPlainContainer(b.Kind()))
	if stack.Empty() {
		return stack
	}
	left, _ := AddItem(b, stack, 0, false)
	return left
}

func DispenseArmorStandYaw(face int32) float32 {
	return [...]float32{270, 270, 180, 0, 90, 270}[face]
}
