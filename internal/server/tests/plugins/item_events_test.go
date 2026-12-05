package plugins_test

import (
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

type cancelScene struct {
	listen           func(plugin.Server)
	start            func(srv *server.Server) (phase func())
	refused, allowed func(srv *server.Server)
}

type cancelRow struct {
	name  string
	build func(t *testing.T, cancel *bool, asked *int) cancelScene
}

// cancelThenAllow runs each row's phase with its event cancelled, then again with it allowed.
func cancelThenAllow(t *testing.T, rows []cancelRow) {
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			cancel, asked := true, 0
			sc := row.build(t, &cancel, &asked)
			srv, _ := tickScene(t, sc.listen)
			phase := sc.start(srv)
			phase()
			sc.refused(srv)
			cancel = false
			phase()
			sc.allowed(srv)
		})
	}
}

func TestPluginItemEntityEventsCancelThenAllow(t *testing.T) {
	t.Parallel()
	cancelThenAllow(t, []cancelRow{
		{"despawn", func(t *testing.T, cancel *bool, asked *int) cancelScene {
			return cancelScene{
				listen: func(s plugin.Server) {
					plugin.Listen(s, func(e *plugin.ItemDespawnEvent) {
						*asked++
						_ = e.Item.Age() // reads the entity: no lock may be held
						e.SetCancelled(*cancel)
					})
				},
				start: func(s *server.Server) func() {
					id := s.SpawnItemEntity(0.5, 66, 10.5, "minecraft:dirt", 3)
					return func() {
						s.SetItemAge(id, 5999)
						for range 4 {
							s.RunTick()
						}
					}
				},
				refused: func(srv *server.Server) {
					if *asked != 1 || srv.ItemCount() != 1 {
						t.Fatalf("cancelled despawn: asked %d, items %d", *asked, srv.ItemCount())
					}
				},
				allowed: func(srv *server.Server) {
					if *asked != 2 || srv.ItemCount() != 0 {
						t.Errorf("allowed despawn: asked %d, items %d", *asked, srv.ItemCount())
					}
				},
			}
		}},
		{"merge", func(t *testing.T, cancel *bool, asked *int) cancelScene {
			return cancelScene{
				listen: func(s plugin.Server) {
					plugin.Listen(s, func(e *plugin.ItemMergeEvent) {
						*asked++
						_ = e.Target.Age()
						e.SetCancelled(*cancel)
					})
				},
				start: func(s *server.Server) func() {
					s.SpawnItemEntity(0.5, 66, 10.5, "minecraft:dirt", 3)
					s.SpawnItemEntity(0.5, 66, 10.5, "minecraft:dirt", 5)
					return func() {
						// A settled item scans for neighbours every 40th tick.
						for range 90 {
							s.RunTick()
						}
					}
				},
				refused: func(srv *server.Server) {
					if *asked == 0 || srv.ItemCount() != 2 {
						t.Fatalf("cancelled merge: asked %d, items %d", *asked, srv.ItemCount())
					}
				},
				allowed: func(srv *server.Server) {
					if srv.ItemCount() != 1 {
						t.Errorf("allowed merge: items %d", srv.ItemCount())
					}
				},
			}
		}},
		{"drop", func(t *testing.T, cancel *bool, asked *int) cancelScene {
			return cancelScene{
				listen: func(s plugin.Server) {
					plugin.Listen(s, func(e *plugin.EntityDropItemEvent) {
						*asked++
						if e.Entity.Type() != registry.EntityTypeChicken {
							t.Errorf("dropper is %v", e.Entity.Type())
						}
						_ = e.Item.Age() // reads both entities: no lock may be held
						e.SetCancelled(*cancel)
					})
				},
				start: func(s *server.Server) func() {
					id := s.SpawnMob("minecraft:chicken", 2.5, 64, 1.5)
					return func() {
						s.SetEggTimer(id, 1)
						s.TickMobs(1)
					}
				},
				refused: func(srv *server.Server) {
					if *asked != 1 || srv.ItemCount() != 0 {
						t.Fatalf("cancelled drop: asked %d, items %d", *asked, srv.ItemCount())
					}
				},
				allowed: func(srv *server.Server) {
					if *asked != 2 || srv.ItemCount() != 1 {
						t.Errorf("allowed drop: asked %d, items %d", *asked, srv.ItemCount())
					}
				},
			}
		}},
	})
}

// vanilla: ItemEntity.mergeWithNeighbours
func TestItemMergeOrderAcrossWorldsAfterGroupShrinks(t *testing.T) {
	t.Parallel()
	var host plugin.Server
	srv, _ := tickScene(t, func(s plugin.Server) { host = s })
	other, err := host.CreateWorld(flatOptions(&flatGen{}))
	if err != nil {
		t.Fatal(err)
	}
	over := host.Overworld()
	defer srv.HoldChunkInDimension(other.Key().String(), 0, 10)()
	defer srv.HoldChunkInDimension(over.Key().String(), 0, 10)()
	drop := func(w plugin.World, x float64, count int) plugin.ItemEntity {
		t.Helper()
		it := w.DropItem(plugin.Vec3{X: x, Y: 70, Z: 10.5}, plugin.NewStack(registry.ItemDirt, count), false)
		if it == nil {
			t.Fatal("drop dirt failed")
		}
		it.SetNoGravity(true)
		return it
	}
	for range 32 {
		drop(over, 8.5, 1)
	}
	for range 40 {
		srv.RunTick()
	}
	if got := srv.ItemCount(); got != 1 {
		t.Fatalf("large group left %d stacks, want 1", got)
	}

	foreign := drop(other, 1.9, 33)
	scanner := drop(over, 1.9, 21)
	// The first neighbour is in the next grid cell. The second is in the
	// scanner's cell but was registered later. Only one can fit.
	first := drop(over, 2.2, 33)
	second := drop(over, 1.7, 33)
	for range 40 {
		srv.RunTick()
	}
	if scanner.IsValid() {
		t.Error("the scanning stack survived the merge")
	}
	if got := first.Stack().Count; got != 54 {
		t.Errorf("first neighbour has %d dirt, want 54", got)
	}
	if got := second.Stack().Count; got != 33 {
		t.Errorf("second neighbour has %d dirt, want 33", got)
	}
	if got := foreign.Stack().Count; got != 33 {
		t.Errorf("other world's stack has %d dirt, want 33", got)
	}
	if got := srv.ItemCount(); got != 4 {
		t.Errorf("both worlds hold %d stacks, want 4", got)
	}
}
