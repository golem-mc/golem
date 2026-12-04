package server

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestMobMetadataWireGolden(t *testing.T) {
	hash := sha256.New()
	speed, _ := registry.MobEffectID("minecraft:speed")
	for typ := entity.MobType(0); typ < registry.EntityTypeCount; typ++ {
		if !entity.KnownMobKind(typ) {
			continue
		}
		ent := benchMob(typ)
		hash.Write(mobMetadataPayload(ent))
		was := mobMetadataStateOf(ent.mob)
		ent.mob.LoadFrom(nbt.Compound{
			"NoAI": nbt.Byte(1), "HasNectar": nbt.Byte(1), "HasStung": nbt.Byte(1),
			"MainGene": nbt.String("lazy"), "HiddenGene": nbt.String("weak"),
			"Peek": nbt.Byte(100), "AttachFace": nbt.Byte(2), "Invul": nbt.Int(100),
		}, nil, nil)
		hash.Write(mobMetadataPayload(ent))
		hash.Write(mobMetadataDeltaPayload(ent, was))
		for _, duration := range []int32{100, 400} {
			was = mobMetadataStateOf(ent.mob)
			ent.mob.AddEffect(effect.Instance{ID: speed, Duration: duration, Visible: true})
			hash.Write(mobMetadataPayload(ent))
			hash.Write(mobMetadataDeltaPayload(ent, was))
		}
		hash.Write(trackedEffectExtensionDeltas(ent, speed))
	}
	if got, want := fmt.Sprintf("%x", hash.Sum(nil)), "9d623ccbc500dec6f2783bb69e5effd2faccc5d0040a1d3dbaf958ef1d5185d0"; got != want {
		t.Fatalf("metadata wire hash = %s, want %s", got, want)
	}
}

func trackedEffectExtensionDeltas(ent *mobEntity, speed int32) []byte {
	var out []byte
	ent.mob.AddEffect(effect.Instance{ID: speed, Duration: 100, Visible: true})
	old := ent.metadataState()
	ent.mob.AddEffect(effect.Instance{ID: speed, Duration: 600, Visible: true})
	deltas := mobMetadataDeltas{ent: ent, now: ent.metadataState()}
	for _, p := range deltas.from(old) {
		out = append(out, byte(p.id))
		out = append(out, p.data...)
	}
	return out
}
