package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestSummonedBreezeShootsAWindChargeAtASurvivalPlayer(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Target")
	servertest.HoldTicks(t, srv)
	srv.RunLine("fill 4 63 -4 12 63 4 water")
	srv.RunLine("summon minecraft:breeze 8.5 63 0.5")
	breeze := c.AwaitSpawn(protocol.EntityTypeBreeze)
	for _, want := range []int32{protocol.PoseInhaling, protocol.PoseLongJumping} {
		pose, ok := c.MetaEntryWithinTicks(srv, 20, breeze.EntityID, protocol.MetadataIndexPose)
		if !ok || pose.VarintVal != want {
			t.Fatalf("breeze in one block of water: pose = %d (present %t), want %d", pose.VarintVal, ok, want)
		}
	}
	if !servertest.ASpawnOfWithinTicks(c, srv, 200, protocol.EntityTypeBreezeWindCharge) {
		t.Fatal("summoned breeze did not shoot within 200 ticks")
	}
}

func TestTargetlessBreezeSwimsOnlyWhenSubmergedAboveEyes(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Watcher")
	servertest.HoldTicks(t, srv)

	srv.RunLine("fill 4 62 -4 12 62 4 stone")
	srv.RunLine("fill 4 63 -4 12 65 4 stone")
	srv.RunLine("fill 5 64 -3 11 65 3 air")
	srv.RunLine("fill 5 63 -3 11 63 3 water")
	srv.RunLine("summon minecraft:breeze 8.5 63 0.5")
	shallow := c.AwaitSpawn(protocol.EntityTypeBreeze)

	srv.RunLine("fill -12 62 -4 -4 62 4 stone")
	srv.RunLine("fill -12 63 -4 -4 65 4 stone")
	srv.RunLine("fill -11 65 -3 -5 65 3 air")
	srv.RunLine("fill -11 63 -3 -5 64 3 water")
	srv.RunLine("summon minecraft:breeze -8.5 63 0.5")
	deep := c.AwaitSpawn(protocol.EntityTypeBreeze)

	maxDeepY := 63.0
	for tick := 1; tick <= 40; tick++ {
		servertest.RunTicks(t, srv, 1)
		_, sy, _, ok := srv.MobPos(shallow.EntityID)
		if !ok || sy != 63 {
			t.Fatalf("tick %d: shallow breeze Y = %v (present %t), want 63", tick, sy, ok)
		}
		_, dy, _, ok := srv.MobPos(deep.EntityID)
		if !ok {
			t.Fatalf("tick %d: deep breeze missing", tick)
		}
		if dy > maxDeepY {
			maxDeepY = dy
		}
	}
	_, deepY, _, _ := srv.MobPos(deep.EntityID)
	if deepY <= 63.1 || maxDeepY <= 64.0 {
		t.Fatalf("submerged breeze after 40 ticks: Y = %.2f (max %.2f), want Y > 63.1 and max > 64.0", deepY, maxDeepY)
	}
}

func TestTargetlessBreezeSlidesInShallowWater(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Watcher")
	servertest.HoldTicks(t, srv)

	srv.RunLine("fill 4 62 -4 12 62 4 stone")
	srv.RunLine("fill 4 63 -4 12 65 4 stone")
	srv.RunLine("fill 5 64 -3 11 65 3 air")
	srv.RunLine("fill 5 63 -3 11 63 3 water")
	srv.RunLine("summon minecraft:breeze 8.5 63 0.5")
	breeze := c.AwaitSpawn(protocol.EntityTypeBreeze)

	var slidPose, slidSound, moved bool
	c.ReadTicks(srv, 40, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayEntityMetadata:
			r := protocol.NewReader(data)
			if r.ReadVarInt() != breeze.EntityID {
				return false
			}
			entries, ok := servertest.ReadMetadata(r)
			if !ok {
				t.Fatalf("metadata for entity %d carries an unknown field", breeze.EntityID)
			}
			for _, e := range entries {
				if e.Index == protocol.MetadataIndexPose && e.VarintVal == protocol.PoseSliding {
					slidPose = true
				}
			}
		case protocol.IDPlaySoundEffect:
			if servertest.SoundIs(data, "minecraft:entity.breeze.slide") {
				slidSound = true
			}
		}
		if x, y, z, ok := srv.MobPos(breeze.EntityID); ok {
			if y != 63 {
				t.Errorf("shallow breeze left the pool floor: Y = %v, want 63", y)
				return true
			}
			if x != 8.5 || z != 0.5 {
				moved = true
			}
		}
		return slidPose && slidSound && moved
	})
	if !slidPose || !slidSound || !moved {
		x, y, z, _ := srv.MobPos(breeze.EntityID)
		t.Fatalf("shallow breeze after 40 ticks: pose=%t sound=%t moved=%t pos=(%.2f, %.2f, %.2f)",
			slidPose, slidSound, moved, x, y, z)
	}
}
