package blocks

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func blockStateValue(t *testing.T, props ...[2]string) []byte {
	t.Helper()
	var value protocol.Buffer
	value.PutVarInt(int32(len(props)))
	for _, kv := range props {
		value.PutString(kv[0])
		value.PutString(kv[1])
	}
	return value.Bytes()
}

func itemWithBlockState(t *testing.T, name string, props ...[2]string) protocol.ItemStack {
	t.Helper()
	id, ok := registry.ItemID(name)
	if !ok {
		t.Fatalf("the registry has no %s", name)
	}
	return protocol.ItemStack{ItemID: id, Count: 1,
		Raw: []protocol.RawComponent{
			{Type: protocol.DataComponentBlockState, Data: blockStateValue(t, props...)},
		}}
}

func lightWithBlockState(t *testing.T, props ...[2]string) protocol.ItemStack {
	t.Helper()
	return itemWithBlockState(t, "minecraft:light", props...)
}

func lightState(t *testing.T, level string) uint16 {
	t.Helper()
	state, ok := registry.FindState("minecraft:light", map[string]string{"level": level})
	if !ok {
		t.Fatalf("the registry has no light at level %s", level)
	}
	return state
}

func TestPlacingAppliesTheBlockStateComponent(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Placer")

	c.SetCreativeSlot(player.HotbarSlot, lightWithBlockState(t, [2]string{"level", "5"}))
	c.Settle()
	c.PlaceBlock(5, 63, 0, protocol.FaceTop)
	if got := c.ExpectBlockChange(); got.X != 5 || got.Y != 64 || got.Z != 0 ||
		got.State != lightState(t, "5") {
		t.Errorf("the placement's block update = %+v, want the light at level five", got)
	}
	if got := srv.BlockAt(5, 64, 0); got != lightState(t, "5") {
		t.Errorf("block after place = %d, want the level five light", got)
	}

	c.SetCreativeSlot(player.HotbarSlot,
		lightWithBlockState(t, [2]string{"level", "5"}, [2]string{"snowy", "true"}))
	c.Settle()
	c.PlaceBlock(4, 63, 0, protocol.FaceTop)
	c.ExpectBlockAck()
	if got := srv.BlockAt(4, 64, 0); got != lightState(t, "5") {
		t.Errorf("block after place = %d, want the level five light, the snow passed by", got)
	}

	c.SetCreativeSlot(player.HotbarSlot, lightWithBlockState(t, [2]string{"level", "16"}))
	c.Settle()
	c.PlaceBlock(3, 63, 0, protocol.FaceTop)
	c.Settle()
	if got := srv.BlockAt(3, 64, 0); got != lightState(t, "15") {
		t.Errorf("block after place = %d, want the level sixteen passed by as fifteen", got)
	}
	c.Disconnect()
}

func TestGivingABlockStatePlacesTheStateItNames(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	srv, connect := servertest.Start(t, cfg, servertest.WriteOpsFile(t,
		servertest.OpRecord{UUID: protocol.OfflineUUID("Testificate").String(), Name: "Testificate", Level: 2}))
	c := connect()
	c.Login("Testificate")
	c.Configure()
	c.Inventory()
	c.EnterWorld("Testificate")

	c.ChatCommand(`give @s light[block_state={level:"5"}]`)
	updates, chats := servertest.AwaitSlotUpdates(t, c, 1)
	given := lightWithBlockState(t, [2]string{"level", "5"})
	if updates[0].Slot != player.HotbarSlot || !updates[0].Stack.Equal(given) {
		t.Errorf("give slot update = %+v, want the light carrying level five", updates[0])
	}

	one := int64(1)
	servertest.ExpectFeedbackSoon(t, c, chats, "commands.give.success.single",
		protocol.Text{Number: &one},
		protocol.Text{
			Translate: "chat.square_brackets",
			Color:     "light_purple",
			With:      []protocol.Text{{Extra: []protocol.Text{{Translate: "block.minecraft.light"}}}},
			HoverItem: &protocol.HoverItem{ID: "minecraft:light", Count: 1,
				Components: nbt.Compound{"minecraft:block_state": nbt.Compound{
					"level": nbt.String("5"),
				}}},
		},
		servertest.PlayerDisplayComponent("Testificate"))

	c.PlaceBlock(5, 63, 0, protocol.FaceTop)
	c.Settle()
	if got, want := srv.BlockAt(5, 64, 0), lightState(t, "5"); got != want {
		t.Errorf("block after place = %d, want the level five light %d", got, want)
	}
	c.Disconnect()
}

func TestPickBlockCarriesTheBlockStateComponent(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Picker")

	if !srv.SetBlock(3, 64, 0, lightState(t, "5")) {
		t.Fatal("could not set the light")
	}
	nest, ok := registry.FindState("minecraft:bee_nest", map[string]string{
		"facing": "north", "honey_level": "3",
	})
	if !ok {
		t.Fatal("the registry has no bee nest")
	}
	if !srv.SetBlock(3, 64, 2, nest) {
		t.Fatal("could not set the bee nest")
	}

	light := servertest.PickedStack(t, c, 3, 64, 0, false)
	if props, ok := light.BlockStatePropertiesOf(); !ok || props["level"] != "5" {
		t.Errorf("the picked light's block_state = %v, %v; want level five", props, ok)
	}

	withoutData := servertest.PickedStack(t, c, 3, 64, 2, false)
	if _, ok := withoutData.BlockStatePropertiesOf(); ok {
		t.Errorf("the picked bee nest carried a block_state with no data asked for")
	}
	withData := servertest.PickedStack(t, c, 3, 64, 2, true)
	if props, ok := withData.BlockStatePropertiesOf(); !ok || props["honey_level"] != "3" {
		t.Errorf("the picked bee nest's block_state = %v, %v; want honey three", props, ok)
	}
	c.Disconnect()

	plain, ok := registry.ItemID("minecraft:bee_nest")
	if !ok {
		t.Fatal("the registry has no bee nest")
	}
	srvSurvival, survival := servertest.Join(t, servertest.SurvivalTestConfig(), "Picker")
	if !srvSurvival.SetBlock(3, 64, 2, nest) {
		t.Fatal("could not set the bee nest")
	}
	srvSurvival.GiveSlot("Picker", player.MainSlot, protocol.ItemStack{ItemID: plain, Count: 1})
	if got := servertest.PickedStack(t, survival, 3, 64, 2, true); !got.Equal(protocol.ItemStack{ItemID: plain, Count: 1}) {
		t.Errorf("the survival pick of the bee nest = %+v, want the plain bee nest swapped into the hand", got)
	}
	survival.Disconnect()
}
