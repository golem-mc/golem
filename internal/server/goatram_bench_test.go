package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// BenchmarkGoatRamLanding measures damage, knockback and post-attack effects
// when an armed goat rams another mob.
func BenchmarkGoatRamLanding(b *testing.B) {
	cfg := config.Default()
	cfg.LevelName, cfg.LevelType = b.TempDir(), TestFlatLevelType
	s, err := newServer(cfg, 1)
	if err != nil {
		b.Fatal(err)
	}
	dim := s.allDims()[0]
	pos := world.ChunkPos{}
	dim.w.Acquire(pos)
	b.Cleanup(func() {
		dim.w.Release(pos)
		s.Shutdown()
	})
	dim.w.FlushLighting()

	goat := s.standMobArriving(dim, entity.TypeGoat, 1.5, 64, 1.5, 1, nil, false, "", false, nil)
	pig := s.standMobArriving(dim, entity.TypePig, 2.5, 64, 1.5, 2, nil, false, "", false, nil).mob
	sharpness, _ := registry.EnchantmentID("minecraft:sharpness")
	sword := protocol.ItemStack{ItemID: int32(registry.ItemWoodenSword), Count: 1}
	sword.SetEnchantments(false, map[int32]int32{sharpness: 5})
	goat.mob.SetEquipment(protocol.EquipMainHand, sword)
	goat.mob.SetAttributes(goat.mob.BuildAttributes(nbt.List{}))
	strike := mobStrike{
		w: dim.w, mob: goat.mob, uuid: goat.uuid, victimID: pig.ID,
		x: goat.mob.X, y: goat.mob.Y, z: goat.mob.Z,
		ram: true, ramYaw: -90, ramPush: 0.6,
		damage: goat.mob.Attributes().Value(registry.AttributeAttackDamage),
	}

	b.ReportAllocs()
	for b.Loop() {
		pig.Health, pig.InvulnTicks = pig.MaxHealth, 0
		pig.VX, pig.VY, pig.VZ, pig.Impulse = 0, 0, 0, false
		s.landingMobBlow(strike)
	}
	if pig.Health <= 0 || pig.Health >= pig.MaxHealth {
		b.Fatalf("expected a nonlethal ram, pig health is %g", pig.Health)
	}
}
