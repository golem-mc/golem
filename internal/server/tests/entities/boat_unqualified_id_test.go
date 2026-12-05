package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

func TestASavedBoatWithAnUnqualifiedIDLoadsLive(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Boater")
	uuid := nbt.IntArray{1, 2, 3, 4}
	for _, id := range []string{"oak_boat", "minecraft:oak_boat"} {
		saved, ok := srv.LoadedBoatTag(nbt.Compound{
			"id":   nbt.String(id),
			"UUID": uuid,
			"Pos":  nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{nbt.Double(3.5), nbt.Double(64), nbt.Double(5.5)}},
		})
		if !ok {
			t.Fatalf("a saved %q did not load", id)
		}
		if got, _ := nbt.Get[nbt.String](saved, "id"); got != "minecraft:oak_boat" {
			t.Errorf("%q loaded as %q", id, got)
		}
		if got, _ := nbt.Get[nbt.IntArray](saved, "UUID"); len(got) != 4 || got[0] != 1 || got[3] != 4 {
			t.Errorf("%q kept UUID %v", id, got)
		}
	}
}
