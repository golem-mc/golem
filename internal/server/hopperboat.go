package server

import (
	"github.com/golem-mc/golem/internal/server/world"
)

// Lock order: block container, chest boat, hopper cart.
type boatTarget struct {
	s  *Server
	it *boatEntity
}

func (t boatTarget) use(_ *world.World, move containerMove) bool {
	t.s.boatsMu.Lock()
	defer t.s.boatsMu.Unlock()
	if t.it.boat.Dead {
		return false
	}
	t.s.unpackBoatLoot(t.it, lootOpener{})
	return cachedVehicleMove(move, boatCargo{it: t.it}, t.it.cargoVersion)
}

func (t boatTarget) entity() *world.BlockEntity     { return nil }
func (t boatTarget) sync(s *Server, _ *world.World) { s.syncBoatViewers(t.it) }
func (t boatTarget) settle(*Server, *world.World)   {}
