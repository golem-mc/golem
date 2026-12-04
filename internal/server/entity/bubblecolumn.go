package entity

import (
	"github.com/golem-mc/golem/internal/server/rules"
)

func bubbleColumns(w World, box AABB, yield func(drag, surface bool, x, y, z int32)) {
	box.insideCells(func(x, y, z int32) {
		drag, ok := rules.BubbleColumnDrag(w.BlockAt(x, y, z))
		if !ok {
			return
		}
		yield(drag, bubbleSurfaceAt(w, x, y, z), x, y, z)
	})
}

func BubbleSurfaceCells(w World, x, y, z, width, height float64, yield func(x, y, z int32)) {
	hw := width / 2
	bubbleColumns(w, AABB{x - hw, y, z - hw, x + hw, y + height, z + hw}, func(_, surface bool, cx, cy, cz int32) {
		if surface {
			yield(cx, cy, cz)
		}
	})
}

type honeyContact struct {
	width    float64
	onGround bool
	vx, vz   *float64
	slid     bool
}

func bubbleSurfaceAt(w World, x, y, z int32) bool {
	above := w.BlockAt(x, y+1, z)
	return blockExtent(above) == 0 && fluidCellOf(above).kind == fluidNone
}

const movedFarSqr = 0.9999900000002526 * 0.9999900000002526

func preciseContact(x, y, z int32, from AABB, dx, dy, dz float64) bool {
	to := from.moved(dx, dy, dz)
	to.deflate(insideShave)
	return dx*dx+dy*dy+dz*dz > movedFarSqr ||
		to.minX < float64(x+1) && to.maxX > float64(x) &&
			to.minY < float64(y+1) && to.maxY > float64(y) &&
			to.minZ < float64(z+1) && to.maxZ > float64(z)
}

func projectileBubblePush(w World, x, y, z int32, state uint16, from AABB, dx, dy, dz, vy float64, clamped bool, spots *[]bubbleSpot) (newVY float64, ok bool) {
	drag, ok := rules.BubbleColumnDrag(state)
	if !ok {
		return vy, false
	}
	precise := preciseContact(x, y, z, from, dx, dy, dz)
	if !precise {
		return vy, true
	}
	return projectileBubbleSpeed(w, x, y, z, drag, vy, clamped, spots), true
}

func projectileBubbleSpeed(w World, x, y, z int32, drag bool, vy float64, clamped bool, spots *[]bubbleSpot) float64 {
	surface := bubbleSurfaceAt(w, x, y, z)
	if surface {
		*spots = append(*spots, bubbleSpot{x, y, z})
	}
	return bubbleColumnSpeed(vy, drag, surface, clamped)
}

func bubbleColumnSpeed(vy float64, drag, surface, clamped bool) float64 {
	switch {
	case clamped && surface:
		return rules.BubbleColumnAboveSpeed(vy, drag)
	case clamped:
		return rules.BubbleColumnInsideSpeed(vy, drag)
	case drag:
		return vy - 0.03
	case surface:
		return vy + 0.1
	}
	return vy + 0.06
}

type bubbleSpot struct{ x, y, z int32 }

func (m *Mob) bubbleColumnContact(w World, scan *contactScan, fx, fy, fz float64, events []MobEvent) []MobEvent {
	hw := m.BbWidth() / 2
	rel := AABB{-hw, 0, -hw, hw, m.BbHeight(), hw}
	move := bodyMove{fx: fx, fy: fy, fz: fz, tx: m.X, ty: m.Y, tz: m.Z, ax: m.X - fx, az: m.Z - fz, axisSplit: true}
	livingBubbleColumnContact(w, scan, rel, move, &m.VY, &m.FallDistance, func(x, y, z int32) {
		events = append(events, MobEvent{Mob: m, Kind: MobBubbleSurface, X: float64(x), Y: float64(y), Z: float64(z)})
	})
	return events
}

func livingBubbleColumnContact(w World, scan *contactScan, rel AABB, move bodyMove, vy, fallDistance *float64, splash func(x, y, z int32)) {
	livingInsideContacts(w, scan, rel, move, nil, vy, fallDistance, splash)
}

func livingInsideContacts(w World, scan *contactScan, rel AABB, move bodyMove, honey *honeyContact, vy, fallDistance *float64, splash func(x, y, z int32)) {
	reach := rel.moved(move.tx, move.ty, move.tz).Union(rel.moved(move.fx, move.fy, move.fz))
	want := contactBubbleColumn
	if honey != nil {
		want |= contactHoney
	}
	if !scan.touches(w, reach, want) {
		return
	}
	walkInside(w, []bodyMove{move}, rel, func(x, y, z int32, state uint16, _ int, from AABB, dx, dy, dz float64) bool {
		if honey != nil && honeySlideCell(state, x, y, z, move.tx, move.ty, move.tz, honey.width, honey.onGround, honey.vx, vy, honey.vz, fallDistance) {
			honey.slid = true
		}
		drag, ok := rules.BubbleColumnDrag(state)
		if !ok || !preciseContact(x, y, z, from, dx, dy, dz) {
			return true
		}
		surface := bubbleSurfaceAt(w, x, y, z)
		*vy = bubbleColumnSpeed(*vy, drag, surface, true)
		if surface {
			splash(x, y, z)
		} else {
			*fallDistance = 0
		}
		return true
	})
}

const (
	boatBubbleTicks = 60
	boatBubbleLift  = 0.6
	boatBubbleSink  = 0.7
)

type BoatThrow uint8

const (
	BoatThrowNone BoatThrow = iota
	BoatThrowLaunch
	BoatThrowSink
)

func (b *Boat) bubbleColumn(w World, ridden bool) {
	for range 2 {
		vy := b.VY
		bubbleColumns(w, b.boatBox(), func(drag, surface bool, _, _, _ int32) {
			if surface {
				b.aboveBubble = true
				b.bubbleDrag = drag
				if b.BubbleTime == 0 {
					b.BubbleTime = boatBubbleTicks
				}
				return
			}
			vy = rules.BubbleColumnInsideSpeed(vy, drag)
		})
		if !ridden {
			b.VY = vy
		}
	}
	if !b.aboveBubble {
		b.BubbleTime = 0
	}
	if b.BubbleTime > 0 {
		b.BubbleTime--
		if boatBubbleTicks-b.BubbleTime-1 > 0 && b.BubbleTime == 0 {
			if b.bubbleDrag {
				b.Thrown = BoatThrowSink
				b.EjectPassengers = true
				if ridden {
					b.VX, b.VY, b.VZ = 0, -boatBubbleSink, 0
				} else {
					b.VY -= boatBubbleSink
				}
			} else {
				b.Thrown = BoatThrowLaunch
				if !ridden {
					b.VY = boatBubbleLift
				}
			}
		}
		b.aboveBubble = false
	}
}
