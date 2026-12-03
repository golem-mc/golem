package world

import "github.com/golem-mc/golem/registry"

// ShulkerLidClosedAt reports whether the lid is fully closed.
func (w *World) ShulkerLidClosedAt(x, y, z int32) bool {
	_, active := w.shulkerLidsOpen.Load([3]int32{x, y, z})
	return !active
}

// IsShulkerBoxShape reports whether the state is a shulker box, whose
// collision is the lid's, not the state's.
func IsShulkerBoxShape(state uint16) bool {
	collisionTablesOnce.Do(initCollisionTables)
	return collisionShulker[state]
}

// ShulkerBoxBoxes is the box's cell-local collision: the cube grown toward
// its facing by half the lid's progress, the cube while the lid is CLOSED.
// vanilla: ShulkerBoxBlockEntity.getBoundingBox
func (w *World) ShulkerBoxBoxes(state uint16, x, y, z int32) []CollisionBox {
	box := CollisionBox{MaxX: 1, MaxY: 1, MaxZ: 1}
	v, open := w.shulkerLidsOpen.Load([3]int32{x, y, z})
	if !open {
		return []CollisionBox{box}
	}
	grow := 0.5 * float64(float32(v.(int))/shulkerLidTicks)
	switch registry.StateValue(state, registry.PropFacing) {
	case "down":
		box.MinY -= grow
	case "north":
		box.MinZ -= grow
	case "south":
		box.MaxZ += grow
	case "west":
		box.MinX -= grow
	case "east":
		box.MaxX += grow
	default:
		box.MaxY += grow
	}
	return []CollisionBox{box}
}
