package items

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestASpawnEggWithANonMobEntityDataSpawnsThatEntity(t *testing.T) {
	t.Parallel()
	srv, c := servertest.EggPlayer(t, "survival", "Stander", "minecraft:pig_spawn_egg", 2)
	typ, _ := registry.EntityTypeID("minecraft:armor_stand")
	tag, err := nbt.EncodeNetwork(nbt.Compound{"id": nbt.String("minecraft:armor_stand")})
	if err != nil {
		t.Fatal(err)
	}
	var b protocol.Buffer
	b.PutVarInt(typ)
	b.PutRaw(tag)
	stack := servertest.ItemStack(t, "minecraft:pig_spawn_egg", 2)
	stack.Raw = []protocol.RawComponent{{Type: protocol.DataComponentEntityData, Data: b.Bytes()}}
	srv.GiveSlot("Stander", player.HotbarSlot, stack)

	c.PlaceBlock(2, 63, 3, protocol.FaceTop)
	stand := c.AwaitSpawn(protocol.EntityTypeArmorStand)
	if stand.X != 2.5 || stand.Y != 64 || stand.Z != 3.5 {
		t.Errorf("armor stand at (%v, %v, %v), want (2.5, 64, 3.5)", stand.X, stand.Y, stand.Z)
	}
	if stand.Yaw == 0 {
		t.Error("armor stand yaw is 0, want a random facing")
	}
	servertest.UntilTicks(t, srv, 40, "egg spent", func() bool {
		return srv.InventorySlot("Stander", player.HotbarSlot).Count == 1
	})
}
