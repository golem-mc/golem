package entity

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/google/uuid"
)

const (
	ItemPopSpeed   = 0.2
	ItemPopScatter = 0.1
	itemPopJitter  = 0.25

	lecternDropNudge = 0.25

	hangingDropNudge = 0.15
)

func PopVelocity(r *rand.Rand) (vx, vy, vz float64) {
	return (r.Float64() - 0.5) * ItemPopScatter * 2, ItemPopSpeed, (r.Float64() - 0.5) * ItemPopScatter * 2
}

func LecternBookDropSpot(facing string, x, y, z int32) (px, py, pz float64) {
	px, py, pz = float64(x)+0.5, float64(y+1), float64(z)+0.5
	switch facing {
	case "north":
		pz -= lecternDropNudge
	case "south":
		pz += lecternDropNudge
	case "west":
		px -= lecternDropNudge
	case "east":
		px += lecternDropNudge
	}
	return px, py, pz
}

func BlockDropSpot(r *rand.Rand, x, y, z int32) (px, py, pz float64) {
	jitter := func() float64 { return (r.Float64()*2 - 1) * itemPopJitter }
	return float64(x) + 0.5 + jitter(), float64(y) + 0.5 - ItemHalfSize + jitter(), float64(z) + 0.5 + jitter()
}

func HangingDropSpot(dir int32, centreX, centreY, centreZ float64) (x, y, z float64) {
	step := protocol.FaceOffset[dir]
	return centreX + float64(step[0])*hangingDropNudge,
		centreY,
		centreZ + float64(step[2])*hangingDropNudge
}

func PoppedItem(r *rand.Rand, x, y, z int32) (px, py, pz, vx, vy, vz float64) {
	px = float64(x) + 0.5 + (float64(r.Float32())-0.5)*0.7
	py = float64(y) + 1.01
	pz = float64(z) + 0.5 + (float64(r.Float32())-0.5)*0.7
	vx = r.Float64()*0.2 - 0.1
	vy = 0.2
	vz = r.Float64()*0.2 - 0.1
	return px, py, pz, vx, vy, vz
}

func FaceDrop(r *rand.Rand, x, y, z, face int32) (px, py, pz, vx, vy, vz float64) {
	step := protocol.FaceOffset[face]
	axis := func(step int32) float64 {
		if step == 0 {
			return (r.Float64()*2 - 1) * itemPopJitter
		}
		return float64(step) * (0.5 + ItemHalfSize)
	}
	velocity := func(step int32, lift bool) float64 {
		if step == 0 {
			if lift {
				return r.Float64() * ItemPopScatter
			}
			return (r.Float64()*2 - 1) * ItemPopScatter
		}
		v := float64(step) * ItemPopScatter
		if lift {
			v += ItemPopScatter
		}
		return v
	}
	px = float64(x) + 0.5 + axis(step[0])
	py = float64(y) + 0.5 - ItemHalfSize + axis(step[1])
	pz = float64(z) + 0.5 + axis(step[2])
	vx = velocity(step[0], false)
	vy = velocity(step[1], true)
	vz = velocity(step[2], false)
	return px, py, pz, vx, vy, vz
}

type SpillPiece struct {
	Stack      protocol.ItemStack
	X, Y, Z    float64
	VX, VY, VZ float64
}

func Spill(dice *rules.JavaRandom, x, y, z int32, stacks []protocol.ItemStack) []SpillPiece {
	const (
		itemSize    = 0.25
		centerRange = 1 - itemSize
		halfSize    = itemSize / 2
		scatter     = 0.11485000171139836
		upMean      = 0.2
	)
	var pieces []SpillPiece
	for _, stack := range stacks {
		if stack.Empty() {
			continue
		}
		xo := float64(x) + dice.NextDouble()*centerRange + halfSize
		yo := float64(y) + dice.NextDouble()*centerRange
		zo := float64(z) + dice.NextDouble()*centerRange + halfSize
		for !stack.Empty() {
			take := int(dice.NextIntBound(21)) + 10
			piece := stack
			if piece.Count > int32(take) {
				piece.Count = int32(take)
			}
			stack.Count -= piece.Count
			if stack.Count <= 0 {
				stack = protocol.ItemStack{}
			}
			pieces = append(pieces, SpillPiece{
				Stack: piece, X: xo, Y: yo, Z: zo,
				VX: dice.Triangle(0, scatter), VY: dice.Triangle(upMean, scatter), VZ: dice.Triangle(0, scatter),
			})
		}
	}
	return pieces
}

func (it *Item) AllowsPickup(id uuid.UUID) bool {
	return it.Target == nil || *it.Target == id
}

func OrbPopVector(r *rand.Rand) (vx, vy, vz float64) {
	return (r.Float64() - 0.5) * 0.4, r.Float64() * 0.4, (r.Float64() - 0.5) * 0.4
}

func DirectedOrbPop(r *rand.Rand, dx, dy, dz float64) (vx, vy, vz, ox, oy, oz float64) {
	vx, vy, vz = OrbPopVector(r)
	length := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if length == 0 {
		return vx, vy, vz, 0, 0, 0
	}
	if dx*vx+dy*vy+dz*vz < 0 {
		vx, vy, vz = -vx, -vy, -vz
	}
	k := orbHeight * 0.5 / length
	return vx, vy, vz, dx * k, dy * k, dz * k
}

func (o *Orb) TakesAward(x, y, z float64, value int, shift int32) bool {
	if o.Dead || o.Value != value || (o.ID-shift)%40 != 0 {
		return false
	}
	return o.WithinAwardMergeOf(x, y, z)
}
