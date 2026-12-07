package world

import "github.com/golem-mc/golem/registry"

func (p *Physics) pullLever(x, y, z int32, state uint16, byUser bool, changes *[]BlockChange, effects *[]Effect) {
	on := !registry.StatePowered(state)
	next, _ := registry.WithBool(state, registry.PropPowered, on)
	p.setClientShaped(x, y, z, next, changes)
	pitch := float32(0.5)
	if on {
		pitch = 0.6
	}
	*effects = append(*effects, Effect{
		SoundID: registry.SoundBlockLeverClick, X: x, Y: y, Z: z, Volume: 0.3, Pitch: pitch,
		GameEvent: activateGameEvent(on), GameEventByUser: byUser,
	})
	p.levitateNeighbours(x, y, z, state, changes)
}

func (p *Physics) levitateNeighbours(x, y, z int32, state uint16, changes *[]BlockChange) {
	p.redstoneNeighborChanged(x, y, z, p.w.BlockAt(x, y, z), changes, false, false)
	for _, d := range updateNeighborOrder {
		nx, ny, nz := x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2]
		p.redstoneNeighborChanged(nx, ny, nz, p.w.BlockAt(nx, ny, nz), changes, false, true)
	}
	ax, ay, az := x+dirDelta[attachedFace(state)][0], y+dirDelta[attachedFace(state)][1], z+dirDelta[attachedFace(state)][2]
	p.redstoneNeighborChanged(ax, ay, az, p.w.BlockAt(ax, ay, az), changes, false, false)
	for _, d := range updateNeighborOrder {
		nx, ny, nz := ax+dirDelta[d][0], ay+dirDelta[d][1], az+dirDelta[d][2]
		p.redstoneNeighborChanged(nx, ny, nz, p.w.BlockAt(nx, ny, nz), changes, false, true)
	}
}
