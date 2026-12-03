package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// BenchmarkMannequinHurt measures a landed hit through packet enqueue for one tracker.
func BenchmarkMannequinHurt(b *testing.B) {
	for _, hit := range []struct {
		name   string
		damage float64
		held   protocol.ItemStack
	}{
		{name: "armored", damage: 4},
		{name: "lethal_with_totem", damage: 100, held: protocol.ItemStack{ItemID: int32(registry.ItemTotemOfUndying), Count: 1}},
	} {
		b.Run(hit.name, func(b *testing.B) {
			s, w := newBlockBenchServer(b, 0)
			watcher := &client{srv: s, player: &player.Player{UUID: uuid.New()}}
			watcher.dim.Store(s.dimensionOfWorld(w))
			watcher.out = &mailbox{c: watcher}
			s.assignPlayerSlot(watcher)
			s.clients[watcher.player.UUID] = watcher
			s.deferWakes.Store(true)
			m := entity.NewMannequin(1, 0.5, 0, 0.5)
			ent := &mannequinEntity{w: w, mannequin: m}
			ent.tracked.set(watcher, nil)
			for i, item := range [...]registry.Item{registry.ItemDiamondBoots, registry.ItemDiamondLeggings, registry.ItemDiamondChestplate, registry.ItemDiamondHelmet} {
				m.Worn[i] = protocol.ItemStack{ItemID: int32(item), Count: 1}
			}
			m.SyncEquipmentModifiers()
			b.ReportAllocs()
			for b.Loop() {
				m.Health, m.InvulnerableTime, m.Pose = entity.MannequinHealth, 0, protocol.PoseStanding
				m.LivingEffects = entity.LivingEffects{}
				m.MainHand = hit.held
				if !s.hurtMannequin(ent, hit.damage, registry.DamageTypeLava, 0, 0, nil, false) || len(watcher.out.queue) == 0 {
					b.Fatal("hurt did not land and enqueue packets")
				}
				clear(watcher.out.queue)
				watcher.out.queue = watcher.out.queue[:0]
				watcher.out.queued = 0
			}
		})
	}
}
