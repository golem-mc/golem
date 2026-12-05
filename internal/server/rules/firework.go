package rules

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

const (
	FireworkBurstRadius  = 5.0
	fireworkBurstBase    = 5.0
	fireworkBurstPerStar = 2.0
)

func FireworkBurstDamage(explosions int) float64 {
	if explosions <= 0 {
		return 0
	}
	return fireworkBurstBase + float64(explosions)*fireworkBurstPerStar
}

func FireworkBurstInBurstRange(dist float64) bool {
	return dist <= FireworkBurstRadius
}

func FireworkBurstFalloffDamage(amount, dist float64) float64 {
	return amount * math.Sqrt((FireworkBurstRadius-dist)/FireworkBurstRadius)
}

func FireworkBurstVisible(w BlockReader, fromX, fromY, fromZ,
	minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	x := (minX + maxX) / 2
	z := (minZ + maxZ) / 2
	for step := 0.0; step < 2; step++ {
		if !sightBlocked(w, fromX, fromY, fromZ, x, minY+(maxY-minY)*0.5*step, z) {
			return true
		}
	}
	return false
}

func GliderUsable(stack protocol.ItemStack, slot string) bool {
	if stack.Empty() || !registry.StackGlider(stack) {
		return false
	}
	if eq, ok := registry.StackEquippable(stack); !ok || eq.Slot != slot {
		return false
	}
	maxDamage := registry.StackMaxDamage(stack)
	return maxDamage == 0 || stack.Unbreakable || stack.Damage+1 < maxDamage
}
