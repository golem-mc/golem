package entity

import (
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const BoatCargoSlots = 27

const VehicleTooFarSq = 100

var chestBoats = [registry.EntityTypeCount]bool{
	registry.EntityTypeAcaciaChestBoat: true, registry.EntityTypeBambooChestRaft: true,
	registry.EntityTypeBirchChestBoat: true, registry.EntityTypeCherryChestBoat: true,
	registry.EntityTypeDarkOakChestBoat: true, registry.EntityTypeJungleChestBoat: true,
	registry.EntityTypeMangroveChestBoat: true, registry.EntityTypeOakChestBoat: true,
	registry.EntityTypePaleOakChestBoat: true, registry.EntityTypePoplarChestBoat: true,
	registry.EntityTypeSpruceChestBoat: true,
}

var rafts = [registry.EntityTypeCount]bool{
	registry.EntityTypeBambooRaft: true, registry.EntityTypeBambooChestRaft: true,
}

func IsChestBoat(kind registry.EntityType) bool {
	return uint32(kind) < uint32(len(chestBoats)) && chestBoats[kind]
}

func IsRaft(kind registry.EntityType) bool {
	return uint32(kind) < uint32(len(rafts)) && rafts[kind]
}

func BoatCapacity(kind registry.EntityType) int {
	if IsChestBoat(kind) {
		return 1
	}
	return 2
}

func BoatSeat(kind registry.EntityType, count, index int, animal bool, x, y, z float64, yaw float32) (float64, float64, float64) {
	dx, dy, dz := rules.BoatSeatOffset(IsRaft(kind), IsChestBoat(kind), count, index, animal, yaw)
	return x + dx, y + dy, z + dz
}

func BoatPlayerSeat(kind registry.EntityType, count, index int, x, y, z float64, yaw float32) (float64, float64, float64) {
	x, y, z = BoatSeat(kind, count, index, false, x, y, z, yaw)
	return x, y - playerVehicleY, z
}

func BoatMobSeat(kind registry.EntityType, count, index int, m *Mob, x, y, z float64, yaw float32) (float64, float64, float64) {
	x, y, z = BoatSeat(kind, count, index, IsAnimal(m.Type), x, y, z, yaw)
	ax, ay, az := riderVehiclePoint(m, 2*BoatHalfWidth)
	return x - ax, y - ay, z - az
}

func HeldBoat(stack protocol.ItemStack) (name string, boat bool) {
	if stack.Empty() || !registry.Item(stack.ItemID).InTag(registry.ItemTagIDBoats) {
		return "", false
	}
	name, ok := registry.ItemName(stack.ItemID)
	if !ok {
		return "", false
	}
	return name, true
}

func BoatBoxAt(x, y, z float64) (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return x - BoatHalfWidth, y, z - BoatHalfWidth, x + BoatHalfWidth, y + BoatHeight, z + BoatHalfWidth
}

func BoatSpotCrosses(x, y, z, bMinX, bMinY, bMinZ, bMaxX, bMaxY, bMaxZ float64) bool {
	const touch = 1.0e-7
	minX, minY, minZ, maxX, maxY, maxZ := BoatBoxAt(x, y, z)
	return minX-touch < bMaxX && maxX+touch > bMinX &&
		minY-touch < bMaxY && maxY+touch > bMinY &&
		minZ-touch < bMaxZ && maxZ+touch > bMinZ
}

func (b *Boat) MovedTooFar(fromX, fromY, fromZ, x, y, z float64) bool {
	return MovedTooFar(fromX, fromY, fromZ, x, y, z, b.VX*b.VX+b.VY*b.VY+b.VZ*b.VZ)
}

func MovedTooFar(fromX, fromY, fromZ, x, y, z, expectedSq float64) bool {
	dx, dy, dz := x-fromX, y-fromY, z-fromZ
	return dx*dx+dy*dy+dz*dz-expectedSq > VehicleTooFarSq
}

func BoatPushTouches(mobX, mobY, mobZ, mobWidth, mobHeight, boatX, boatY, boatZ float64) bool {
	const inflate = 0.2
	const shrink = 0.01
	half := mobWidth / 2
	return mobX+half > boatX-BoatHalfWidth-inflate &&
		mobX-half < boatX+BoatHalfWidth+inflate &&
		mobZ+half > boatZ-BoatHalfWidth-inflate &&
		mobZ-half < boatZ+BoatHalfWidth+inflate &&
		mobY < boatY+BoatHeight-shrink &&
		mobY+mobHeight > boatY+shrink
}

func BoatBoardable(m *Mob) bool {
	if m.Dead || m.BoardingCooldown > 0 || !m.CanRide() {
		return false
	}
	if _, ok := m.typeIDOK(); !ok || m.inTag(registry.EntityTypeTagIDCannotBePushedOntoBoats) {
		return false
	}
	return m.BbWidth() < 2*BoatHalfWidth
}

type Bodies struct {
	World
	Boxes         []AABB
	Grid          *BoxGrid
	Skip          []int32
	Drop          []bool
	RideRoots     map[int32]uuid.UUID
	MoverRideRoot uuid.UUID
}

func (b Bodies) BodyBoxes(box AABB) []AABB {
	var out []AABB
	if b.Grid != nil {
		b.Grid.Query(box, func(i int32) {
			if body := b.Boxes[i]; box.Crosses(body) && !b.dropped(i) {
				out = append(out, body)
			}
		})
		return out
	}
	for i, body := range b.Boxes {
		if box.Crosses(body) && !b.dropped(int32(i)) {
			out = append(out, body)
		}
	}
	return out
}

func (b Bodies) dropped(i int32) bool {
	return b.MoverRideRoot != uuid.Nil && b.RideRoots[i] == b.MoverRideRoot ||
		b.Drop != nil && b.Drop[i] || slices.Contains(b.Skip, i)
}

func (b Bodies) ClampToBorder(x, z float64) (float64, float64) {
	if c, ok := b.World.(borderClamper); ok {
		return c.ClampToBorder(x, z)
	}
	return x, z
}

func (b Bodies) InBorderPoint(x, z float64) bool {
	if c, ok := b.World.(projectileBorder); ok {
		return c.InBorderPoint(x, z)
	}
	return true
}

func WithBodies(w World, boxes []AABB) World {
	if len(boxes) == 0 {
		return w
	}
	return Bodies{World: w, Boxes: boxes}
}

func (m *Mob) BlocksBoatSpot(w World) bool {
	if m.Dead || m.Climbing {
		return false
	}
	fx, fz := int32(math.Floor(m.X)), int32(math.Floor(m.Z))
	fy := int32(math.Floor(m.Y))
	return Family(m.Type) == TypeSpider ||
		!rules.IsClimbable(w.BlockAt(fx, fy, fz), func() uint16 { return w.BlockAt(fx, fy-1, fz) })
}

func (b Bodies) CollisionCellsIn(x0, y0, z0, x1, y1, z1 int32, buf []world.CollisionCell) []world.CollisionCell {
	return collisionCellsIn(b.World, x0, y0, z0, x1, y1, z1, buf)
}

func (b Bodies) SmallBlocksIn(x0, y0, z0, x1, y1, z1 int32) (world.SmallBlockBuffer, bool) {
	return smallBlocksIn(b.World, x0, y0, z0, x1, y1, z1)
}
