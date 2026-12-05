package server

import (
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type targetBlockHit struct {
	w     *world.World
	block entity.BlockHit
	arrow bool

	ownerID int32
}

func isTargetBlock(state uint16) bool {
	return registry.BlockOf(state) == registry.BlockTarget
}

func (s *Server) hitTargetBlocks(hits []targetBlockHit) {
	for _, hit := range hits {
		power := rules.TargetHitPower(hit.block.Face, hit.block.HitX, hit.block.HitY, hit.block.HitZ)
		changes, effects, primes := s.physicsFor(hit.w).TargetProjectiled(hit.block.X, hit.block.Y, hit.block.Z, power, rules.TargetHoldTicks(hit.arrow))
		for _, e := range effects {
			s.tellEffect(hit.w, e)
		}
		for _, t := range primes {
			s.primeTNT(hit.w, t)
		}
		s.tellBlockChanges(hit.w, changes)
		if owner := s.entityClient(hit.ownerID); owner != nil {
			owner.awardStat(player.Custom(registry.CustomStatTargetHit), 1)
			owner.targetHitAdvancements(int32(power), [3]float64{hit.block.HitX, hit.block.HitY, hit.block.HitZ})
		}
	}
}
