package server

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func BenchmarkSweepDeparting(b *testing.B) {
	for _, count := range []int{20, 2000} {
		b.Run(fmt.Sprintf("%d_per_kind", count), func(b *testing.B) {
			s, w := newCommandBenchServer(b, 0)
			stack := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
			for range count {
				s.spawnItem(w, stack, 4, world.GroundLevel, 4, 0, 0, 0, 0)
				tntTracker.register(s, s.newTNTEntity(w, 4, world.GroundLevel, 4, 80, 0, uuid.Nil, false))
			}
			if len(s.items) != count || len(s.tnts) != count {
				b.Fatal("missing benchmark entities")
			}
			b.ReportAllocs()
			for b.Loop() {
				if len(s.sweepDepartingEntities()) != 0 {
					b.Fatal("held entity departed")
				}
			}
		})
	}
}

func BenchmarkSavedEntityScans(b *testing.B) {
	for _, operation := range []string{"uuids", "tags", "unload"} {
		b.Run(operation, func(b *testing.B) {
			s, _ := newCommandBenchServer(b, 100)
			for range 100 {
				s.RunRconLine(fmt.Sprintf("summon snowball 4 %d 4 {NoGravity:1b}", world.GroundLevel))
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				switch operation {
				case "uuids":
					if len(s.liveEntityUUIDs()) != 200 {
						b.Fatal("lost entity identity")
					}
				case "tags":
					if len(s.liveEntityTags()) != 1 {
						b.Fatal("lost entity world")
					}
				case "unload":
					if len(s.sweepDepartingEntities()) != 0 {
						b.Fatal("held entity departed")
					}
				}
			}
		})
	}
}
