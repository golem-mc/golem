package server

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
)

func TestItemFireDelta(t *testing.T) {
	const previousFrozen = 5
	for _, tc := range []struct {
		name    string
		wasFire bool
		frozen  int
	}{
		{name: "extinguish", wasFire: true, frozen: previousFrozen},
		{name: "frozen count", frozen: 9},
		{name: "both", wasFire: true, frozen: 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			it := itemEntity{
				item:       &entity.Item{ID: 123, TicksFrozen: tc.frozen, NoGravity: true},
				look:       entityLook{glowing: true, silent: true},
				sentFire:   tc.wasFire,
				sentFrozen: previousFrozen,
			}
			now := itemMetaOf(&it)
			was := now
			was.fire, was.frozen = tc.wasFire, previousFrozen
			want := itemMetadataTable(it.item.ID, itemMetaTick, now, was)
			if got := itemFireDelta(&it); want == nil || !bytes.Equal(got, want) {
				t.Fatalf("item metadata = %x, want non-empty delta %x", got, want)
			}
			if got := itemFireDelta(&it); got != nil {
				t.Fatalf("unchanged item metadata = %x, want nil", got)
			}
		})
	}
}
