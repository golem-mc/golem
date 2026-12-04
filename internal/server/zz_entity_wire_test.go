package server

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestEntityWireGolden(t *testing.T) {
	hash := sha256.New()
	for typ := entity.MobType(0); typ < registry.EntityTypeCount; typ++ {
		if _, ok := entity.MobName(typ); !ok {
			continue
		}
		ent := benchMob(typ)
		hash.Write(mobMetadataPayload(ent))
		was := *ent.metadataState()
		ent.mob.LoadFrom(nbt.Compound{
			"NoAI": nbt.Byte(1), "HasNectar": nbt.Byte(1), "HasStung": nbt.Byte(1),
			"MainGene": nbt.String("lazy"), "HiddenGene": nbt.String("weak"),
			"Peek": nbt.Byte(100), "AttachFace": nbt.Byte(2), "Invul": nbt.Int(100),
		}, nil, nil)
		hash.Write(mobMetadataPayload(ent))
		hash.Write(mobMetadataDeltaFrom(ent, ent.metadataState(), &was))
	}
	if got, want := fmt.Sprintf("%x", hash.Sum(nil)), "71a944f258960da19c64a5a11352cfa96d9ebde9a4ad681cad8fcac99aad114b"; got != want {
		t.Fatalf("metadata wire hash = %s, want %s", got, want)
	}
}
