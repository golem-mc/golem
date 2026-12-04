package server

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/nbt"
)

func TestMobOfTagKeepsOnlyUnmodelledKeys(t *testing.T) {
	s := &Server{}
	modelled := entity.MobSavedKeys[0]
	compound := nbt.Compound{
		"id":             nbt.String("minecraft:zombie"),
		mobEntityTags[1]: nbt.Int(1),
		modelled:         nbt.Int(2),
		"zz_unknown":     nbt.Int(3),
	}
	ent := mobOfTag(s, nil, compound)
	if ent == nil {
		t.Fatal("mob did not load")
	}
	keys := make([]string, 0, len(ent.saved))
	for k := range ent.saved {
		keys = append(keys, k)
	}
	if !slices.Equal(keys, []string{"zz_unknown"}) {
		t.Fatalf("saved keys = %v, want [zz_unknown]", keys)
	}
}
