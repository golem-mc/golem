package rules

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/registry"
)

type Digger struct {
	Held protocol.ItemStack

	MiningEfficiency, BlockBreakSpeed, SubmergedMiningSpeed float64
	EyesInWater                                             bool
	OnGround                                                bool

	Haste, MiningFatigue int
}

func DigEffects(effects []effect.Instance) (haste, miningFatigue int) {
	for _, in := range effects {
		switch in.ID {
		case effectHaste, effectConduitPower:
			haste = max(haste, int(in.Amplifier)+1)
		case effectMiningFatigue:
			miningFatigue = int(in.Amplifier) + 1
		}
	}
	return haste, miningFatigue
}

const DestroyStageRange = 32

func DestroyStage(progress float32) int32 { return int32(progress * 10) }

func DestroyProgress(b registry.Block, d Digger) float32 {
	hardness, ok := registry.Hardness(b)
	if !ok || hardness == -1 {
		return 0
	}
	divisor := float32(100)
	if HasCorrectToolForDrops(d.Held, b) {
		divisor = 30
	}
	return destroySpeed(b, d) / hardness / divisor
}

func HasCorrectToolForDrops(stack protocol.ItemStack, b registry.Block) bool {
	return !registry.RequiresCorrectTool(b) || StackCorrectForDrops(stack, b)
}

func destroySpeed(b registry.Block, d Digger) float32 {
	speed := float32(1)
	if !d.Held.Empty() {
		speed = StackMiningSpeed(d.Held, b)
	}
	if speed > 1 {
		speed += float32(d.MiningEfficiency)
	}
	if d.Haste > 0 {
		speed *= 1 + float32(d.Haste)*0.2
	}
	if d.MiningFatigue > 0 {
		speed *= float32(math.Pow(0.3, float64(d.MiningFatigue)))
	}
	speed *= float32(d.BlockBreakSpeed)
	if d.EyesInWater {
		speed *= float32(d.SubmergedMiningSpeed)
	}
	if !d.OnGround {
		speed /= 5
	}
	return speed
}
