package world

import "github.com/golem-mc/golem/registry"

func (w *World) ShulkerLidClosedAt(x, y, z int32) bool {
	_, active := w.shulkerLidsOpen.Load([3]int32{x, y, z})
	return !active
}

func IsShulkerBoxShape(state uint16) bool {
	collisionTablesOnce.Do(initCollisionTables)
	return collisionShulker[state]
}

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
