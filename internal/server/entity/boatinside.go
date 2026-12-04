package entity

import (
	"slices"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

var lilyPadState, _ = registry.FindState("minecraft:lily_pad", nil)

func (b *Boat) PortalState(w World) (state uint16) {
	box := b.boatBox()
	box.insideCells(func(x, y, z int32) {
		cell := w.BlockAt(x, y, z)
		end := cell == rules.EndPortalState && box.Crosses(AABB{
			float64(x), float64(y) + 6.0/16, float64(z),
			float64(x + 1), float64(y) + 12.0/16, float64(z + 1),
		})
		if rules.IsPortalState(cell) || end {
			state = cell
		}
	})
	return state
}

type LilyPadCell struct{ X, Y, Z int32 }

func (b *Boat) InsideBlocks(w World, fx, fy, fz, moveX, moveZ float64, pads []LilyPadCell, flakes []int32) ([]LilyPadCell, []int32) {
	pads, flakes = pads[:0], flakes[:0]
	sideways := moveX != 0 || moveZ != 0
	first := bodyMove{fx, fy, fz, b.X, b.Y, b.Z, b.X - fx, b.Z - fz, true}
	second := bodyMove{fx: b.X, fy: b.Y, fz: b.Z, tx: b.X, ty: b.Y, tz: b.Z}
	if b.stepMoved {
		first = b.stepMove
		second = bodyMove{fx: fx, fy: fy, fz: fz, tx: b.X, ty: b.Y, tz: b.Z}
	}
	rel := AABB{-BoatHalfWidth, 0, -BoatHalfWidth, BoatHalfWidth, BoatHeight, BoatHalfWidth}
	for _, m := range [2]bodyMove{first, second} {
		burns, fizzles := vehicleBurnPass(w, m, rel, &b.FireTicks, &b.TicksFrozen, &b.Dead, b.Hurt, func(x, y, z int32, state uint16, _ int, _ AABB, _, _, _ float64) bool {
			if state == lilyPadState && !slices.Contains(pads, LilyPadCell{x, y, z}) {
				pads = append(pads, LilyPadCell{x, y, z})
			}
			if honeySlideCell(state, x, y, z, b.X, b.Y, b.Z, 2*BoatHalfWidth, b.OnGround, &b.VX, &b.VY, &b.VZ, &b.fallDistance) {
				b.Slides++
			}
			if insideNonLiving(state, sideways, &b.stuck) {
				flakes = append(flakes, y)
			}
			return true
		}, &b.DousedCauldrons, &b.MeltedSnow)
		b.LavaHurts += burns
		b.Extinguishes += fizzles
	}
	return pads, flakes
}
