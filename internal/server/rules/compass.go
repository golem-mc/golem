package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

type LodestoneWorld interface {
	LodestoneCached(x, y, z int32) (present, known bool)
}

const worldBorderLimit = 30000000

func LodestoneCompassLost(w LodestoneWorld, stack *protocol.ItemStack, dim string, bottom, top int32) bool {
	if registry.Item(stack.ItemID) != registry.ItemCompass {
		return false
	}
	tracker, ok := stack.LodestoneTrackerOf()
	return ok && LodestoneLost(w, tracker, dim, bottom, top)
}

func ClearedLodestone(stack protocol.ItemStack) protocol.ItemStack {
	tracker, _ := stack.LodestoneTrackerOf()
	tracker.Target = nil
	stack.SetLodestoneTracker(tracker)
	return stack
}

func ClearLostLodestone(w LodestoneWorld, stack protocol.ItemStack, dim string, bottom, top int32) (protocol.ItemStack, bool) {
	if !LodestoneCompassLost(w, &stack, dim, bottom, top) {
		return stack, false
	}
	return ClearedLodestone(stack), true
}

func LodestoneLost(w LodestoneWorld, tracker protocol.LodestoneTracker, dim string, bottom, top int32) bool {
	if !tracker.Tracked || tracker.Target == nil || tracker.Target.Dimension != dim {
		return false
	}
	target := tracker.Target
	if target.X < -worldBorderLimit || target.X >= worldBorderLimit ||
		target.Z < -worldBorderLimit || target.Z >= worldBorderLimit {
		return true
	}
	if target.Y >= bottom && target.Y < top {
		present, known := w.LodestoneCached(target.X, target.Y, target.Z)
		return known && !present
	}
	return true
}

func LodestoneLocksInPlace(creative bool, count int32) bool {
	return !creative && count == 1
}
