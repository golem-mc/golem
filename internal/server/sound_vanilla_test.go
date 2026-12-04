package server

import (
	"bytes"
	"encoding/hex"
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

type soundHolder struct {
	registryID int32  // the minecraft:sound_event ID a reference names, -1 when inline
	name       string // the inline definition's name, empty for a reference
	fixedRange bool   // the inline definition's fixed-range flag, meaningless for a reference
}

type soundEffectFields struct {
	sound    soundHolder
	category int32
	x, y, z  int32
	volume   float32
	pitch    float32
}

func decodeSoundEffect(t *testing.T, data []byte) soundEffectFields {
	t.Helper()
	r := protocol.NewReader(data)
	var out soundEffectFields
	switch id := r.ReadVarInt(); id {
	case 0:
		out.sound = soundHolder{registryID: -1, name: r.ReadString(32767), fixedRange: r.ReadBool()}
	default:
		out.sound = soundHolder{registryID: id - 1}
	}
	out.category = r.ReadVarInt()
	out.x, out.y, out.z = r.ReadI32(), r.ReadI32(), r.ReadI32()
	out.volume, out.pitch = r.ReadF32(), r.ReadF32()
	if r.Remaining() != 8 {
		t.Fatalf("sound packet has %d bytes left after the fields the seed should fill", r.Remaining())
	}
	r.ReadI64() // the seed, random on both sides
	if r.Err() != nil {
		t.Fatalf("decode sound packet: %v", r.Err())
	}
	return out
}

func compareSoundEffect(t *testing.T, what string, got, want soundEffectFields) {
	t.Helper()
	if got.sound != want.sound {
		t.Errorf("%s sound = %+v, want the vanilla server's %+v", what, got.sound, want.sound)
	}
	if got.category != want.category {
		t.Errorf("%s category = %d, want %d", what, got.category, want.category)
	}
	if got.x != want.x || got.y != want.y || got.z != want.z {
		t.Errorf("%s position = (%d %d %d), want (%d %d %d)",
			what, got.x, got.y, got.z, want.x, want.y, want.z)
	}
	if math.Float32bits(got.volume) != math.Float32bits(want.volume) {
		t.Errorf("%s volume = %v, want %v", what, got.volume, want.volume)
	}
	if math.Float32bits(got.pitch) != math.Float32bits(want.pitch) {
		t.Errorf("%s pitch = %v, want %v", what, got.pitch, want.pitch)
	}
}

func TestSoundEffectMatchesVanillaCreeperPrimed(t *testing.T) {
	t.Parallel()
	vanilla := "e20305000000f4fffffe200000007c3f8000003f0000003b30337b196c7266"
	raw, err := hex.DecodeString(vanilla)
	if err != nil {
		t.Fatal(err)
	}
	want := decodeSoundEffect(t, raw)

	name := "minecraft:entity.creeper.primed"
	if id, ok := registry.SoundEventID(name); !ok || id != 481 {
		t.Fatalf("the sound registry has %s at %d (ok=%v), want the vanilla 481", name, id, ok)
	}
	got := decodeSoundEffect(t, soundEffectAt(name, protocol.SoundCategoryHostile, 30.5, -60.0, 15.5, 1.0, 0.5))
	compareSoundEffect(t, "creeper primed", got, want)
}

func TestSoundEffectRegistryReference(t *testing.T) {
	t.Parallel()
	fields := decodeSoundEffect(t, soundEffectAt("minecraft:entity.creeper.primed", protocol.SoundCategoryHostile, 30.5, -60, 15.5, 1.0, 0.5))
	if fields.sound.registryID != 481 || fields.sound.name != "" {
		t.Errorf("sound = %+v, want the registry reference of minecraft:entity.creeper.primed (481)", fields.sound)
	}
}

func TestSoundEffectInlineFallback(t *testing.T) {
	t.Parallel()
	fields := decodeSoundEffect(t, soundEffectAt("minecraft:no.such.sound", protocol.SoundCategoryBlock, 0, 0, 0, 1.0, 1.0))
	if fields.sound.registryID != -1 || fields.sound.name != "minecraft:no.such.sound" || fields.sound.fixedRange {
		t.Errorf("sound = %+v, want the inline definition of the unknown name", fields.sound)
	}
}

func TestRegisteredSoundEffectIDsMatchNames(t *testing.T) {
	for id, name := range registry.SoundEvents {
		named := soundEffectAt(name, protocol.SoundCategoryBlock, -1.25, 64.5, 2.25, 0.3, 1.5)
		sound := registry.Sound(id + 1)
		byID := soundEffectIDAt(sound, protocol.SoundCategoryBlock, -1.25, 64.5, 2.25, 0.3, 1.5)
		if sound.Name() != name || !bytes.Equal(named[:len(named)-8], byID[:len(byID)-8]) {
			t.Fatalf("sound %s (%d): ID and named wire layouts differ", name, sound)
		}
	}
	if registry.SoundNone.Name() != "" || registry.Sound(-1).Name() != "" || registry.Sound(len(registry.SoundEvents)+1).Name() != "" {
		t.Fatal("invalid sound holder has a name")
	}
}

func TestRegisteredEntitySoundIDsMatchNames(t *testing.T) {
	t.Parallel()
	for i, name := range registry.SoundEvents {
		named := entitySoundEffect(name, protocol.SoundCategoryNeutral, 127, 0.8, 1.2)
		typed := entitySoundEffectID(registry.Sound(i+1), protocol.SoundCategoryNeutral, 127, 0.8, 1.2)
		if !bytes.Equal(named[:len(named)-8], typed[:len(typed)-8]) {
			t.Fatalf("%s: ID/name entity packets differ", name)
		}
	}
}

func putSoundEvent(b *protocol.Buffer, name string) {
	if id, ok := registry.SoundEventID(name); ok {
		b.PutVarInt(id + 1)
		return
	}
	b.PutVarInt(0) // inline sound event, not a registry ID
	b.PutString(name)
	b.PutBool(false) // no fixed range
}

func soundEffectAt(name string, category int32, x, y, z float64, volume, pitch float32) []byte {
	var b protocol.Buffer
	putSoundEvent(&b, name)
	return soundEffectTail(&b, category, x, y, z, volume, pitch)
}

func entitySoundEffect(name string, category, entityID int32, volume, pitch float32) []byte {
	var b protocol.Buffer
	putSoundEvent(&b, name)
	return entitySoundEffectTail(&b, category, entityID, volume, pitch)
}
