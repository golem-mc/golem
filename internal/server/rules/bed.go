package rules

import (
	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type BedWorld interface {
	BlockAt(x, y, z int32) uint16
	BoxCollides(minX, minY, minZ, maxX, maxY, maxZ float64) bool
	InBorderBox(minX, minZ, maxX, maxZ float64) bool
}

func BedStandUpSpot(w BedWorld, x, y, z int32, forward [2]int32, yaw float32) (px, py, pz float64, ok bool) {
	right := [2]int32{-forward[1], forward[0]}
	side := right
	if facingAngle(right, yaw) {
		side = [2]int32{-right[0], -right[1]}
	}
	surround := bedSurroundStandUpOffsets(forward, side)
	bunk := isBedAt(w, x, y-1, z)
	for _, checkDangerous := range [2]bool{true, false} {
		if px, py, pz, ok := bedStandUpAt(w, x, y, z, surround, checkDangerous); ok {
			return px, py, pz, true
		}
		if bunk {
			if px, py, pz, ok := bedStandUpAt(w, x, y-1, z, surround, checkDangerous); ok {
				return px, py, pz, true
			}
		}
		if px, py, pz, ok := bedStandUpAt(w, x, y, z, bedAboveStandUpOffsets(forward), checkDangerous); ok {
			return px, py, pz, true
		}
	}
	return 0, 0, 0, false
}

func bedStandUpAt(w BedWorld, x, y, z int32, offsets [][2]int32, checkDangerous bool) (float64, float64, float64, bool) {
	for _, o := range offsets {
		if px, py, pz, ok := safeStandUp(w, x+o[0], y, z+o[1], checkDangerous); ok {
			return px, py, pz, true
		}
	}
	return 0, 0, 0, false
}

func isBedAt(w BedWorld, x, y, z int32) bool {
	return registry.BlockOf(w.BlockAt(x, y, z)).InGroup(registry.GroupBed)
}

func bedSurroundStandUpOffsets(forward, side [2]int32) [][2]int32 {
	fx, fz := forward[0], forward[1]
	sx, sz := side[0], side[1]
	return [][2]int32{
		{sx, sz},
		{sx - fx, sz - fz},
		{sx - 2*fx, sz - 2*fz},
		{-2 * fx, -2 * fz},
		{-sx - 2*fx, -sz - 2*fz},
		{-sx - fx, -sz - fz},
		{-sx, -sz},
		{-sx + fx, -sz + fz},
		{fx, fz},
		{sx + fx, sz + fz},
	}
}

func bedAboveStandUpOffsets(forward [2]int32) [][2]int32 {
	return [][2]int32{{0, 0}, {-forward[0], -forward[1]}}
}

func safeStandUp(w BedWorld, x, y, z int32, checkDangerous bool) (float64, float64, float64, bool) {
	if checkDangerous && playerBlockDangerous(w.BlockAt(x, y, z)) {
		return 0, 0, 0, false
	}
	floor := bedFloorHeight(w, x, y, z)
	if math.IsInf(floor, 0) || floor >= 1 {
		return 0, 0, 0, false
	}
	if checkDangerous && floor <= 0 && playerBlockDangerous(w.BlockAt(x, y-1, z)) {
		return 0, 0, 0, false
	}
	dims := PlayerDimensionsOf(protocol.PoseStanding)
	px, py, pz := float64(x)+0.5, float64(y)+floor, float64(z)+0.5
	half := dims.Width / 2
	if w.BoxCollides(px-half, py, pz-half, px+half, py+dims.Height, pz+half) {
		return 0, 0, 0, false
	}
	if registry.BlockOf(w.BlockAt(x, y, z)).InTag(registry.TagIDInvalidSpawnInside) ||
		registry.BlockOf(w.BlockAt(x, y+1, z)).InTag(registry.TagIDInvalidSpawnInside) {
		return 0, 0, 0, false
	}
	if !w.InBorderBox(px-half, pz-half, px+half, pz+half) {
		return 0, 0, 0, false
	}
	return px, py, pz, true
}

func playerBlockDangerous(state uint16) bool {
	switch registry.BlockOf(state) {
	case registry.BlockWitherRose, registry.BlockSweetBerryBush, registry.BlockCactus, registry.BlockPowderSnow:
		return true
	default:
		return registry.IsBurningBlock(state)
	}
}

func bedFloorHeight(w BedWorld, x, y, z int32) float64 {
	if h := bedFloorTop(w.BlockAt(x, y, z)); h > 0 {
		return h
	}
	if h := bedFloorTop(w.BlockAt(x, y-1, z)); h >= 1 {
		return h - 1
	}
	return math.Inf(-1)
}

func bedFloorTop(state uint16) float64 {
	b := registry.BlockOf(state)
	if b.InTag(climbableBlocks) || trapdoorBlocks[b] && registry.StateBool(state, registry.PropOpen) {
		return 0
	}
	return world.CollisionTop(state)
}

func facingAngle(dir [2]int32, yaw float32) bool {
	rad := yaw * (float32(math.Pi) / 180)
	lookX := -levelgen.MthSin(float64(rad))
	lookZ := levelgen.MthCos(float64(rad))
	return float32(dir[0])*lookX+float32(dir[1])*lookZ > 0
}

func LookAtYaw(fromX, fromY, fromZ float64, to world.SpawnPos) float32 {
	dx := float64(to.X) + 0.5 - fromX
	dy := float64(to.Y) - fromY
	dz := float64(to.Z) + 0.5 - fromZ
	length := math.Sqrt(dx*dx + dy*dy + dz*dz)

	if length < float64(float32(1e-5)) {
		dx, dz = 0, 0
	} else {
		dx, dz = dx/length, dz/length
	}

	yaw := float64(world.MthAtan2(dz, dx)*world.MthRadToDeg) - 90
	w := math.Mod(yaw, 360)
	switch {
	case w >= 180:
		w -= 360
	case w < -180:
		w += 360
	}
	return float32(w)
}

type BedCond uint8

const (
	BedAlways BedCond = iota
	BedWhenDark
	BedNever
)

func (c BedCond) Holds(dark bool) bool {
	return c == BedAlways || c == BedWhenDark && dark
}

type BedRule struct {
	CanSleep, CanSetSpawn        BedCond
	DestroyOnUse, DestroyOnLeave bool
	ErrorMessage                 string
}

var (
	bedCanSleepWhenDark = BedRule{CanSleep: BedWhenDark, CanSetSpawn: BedAlways, ErrorMessage: "block.minecraft.bed.no_sleep"}
	bedDestroyOnUse     = BedRule{CanSleep: BedNever, CanSetSpawn: BedNever, DestroyOnUse: true}
	bedDestroyOnLeave   = BedRule{CanSleep: BedWhenDark, CanSetSpawn: BedNever, DestroyOnLeave: true, ErrorMessage: "block.minecraft.bed.no_sleep"}
)

func BedRuleOf(dimensionType string, b registry.Block) BedRule {
	switch {
	case dimensionType == world.NetherType, dimensionType == world.EndType:
		return bedDestroyOnUse
	case b == registry.BlockStrawBed:
		return bedDestroyOnLeave
	}
	return bedCanSleepWhenDark
}

func SleptInBedStat(b registry.Block) registry.CustomStat {
	if b == registry.BlockStrawBed {
		return registry.CustomStatSleepInStrawBed
	}
	return registry.CustomStatSleepInBed
}

func BedSleepHeight(w BlockReader, x, y, z int32) (float64, bool) {
	state := w.BlockAt(x, y, z)
	b := registry.BlockOf(state)
	if !b.InGroup(registry.GroupBed) {
		return 0, false
	}
	if b != registry.BlockStrawBed {
		return 9.0 / 16, true
	}
	if registry.StateValue(state, registry.PropPart) == "head" {
		d, known := horizontalSteps[registry.StateValue(state, registry.PropFacing)]
		if !known {
			return 0, false
		}
		foot := w.BlockAt(x-d[0], y, z-d[1])
		if registry.BlockOf(foot) != b || registry.StateValue(foot, registry.PropPart) != "foot" {
			return 0, false
		}
	}
	return 4.0 / 16, true
}

func BedFreeAt(w BlockReader, x, y, z int32) bool {
	return !IsSuffocating(w.BlockAt(x, y, z))
}

func BedHeadOf(w BlockReader, x, y, z int32, state uint16) (hx, hz int32, head uint16, ok bool) {
	d, known := horizontalSteps[registry.StateValue(state, registry.PropFacing)]
	if !known {
		return 0, 0, 0, false
	}
	part := registry.StateValue(state, registry.PropPart)
	if part == "head" {
		d = [2]int32{-d[0], -d[1]}
	}
	other := w.BlockAt(x+d[0], y, z+d[1])
	if registry.BlockOf(other) != registry.BlockOf(state) || registry.StateValue(other, registry.PropPart) == part {
		return 0, 0, 0, false
	}
	if part == "head" {
		return x, z, state, true
	}
	return x + d[0], z + d[1], other, true
}

func BedInRange(px, py, pz float64, x, y, z, footX, footZ int32) bool {
	inRange := func(bx, bz int32) bool {
		return math.Abs(px-(float64(bx)+0.5)) <= 3 &&
			math.Abs(py-float64(y)) <= 2 &&
			math.Abs(pz-(float64(bz)+0.5)) <= 3
	}
	return inRange(x, z) || inRange(footX, footZ)
}
