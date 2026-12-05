package blocks

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"reflect"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func signActor(t *testing.T, name string) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), name)
	return srv, c
}

func signSide(t *testing.T, data nbt.Compound, side string) (messages [4]string, color string, glowing bool) {
	t.Helper()
	compound, ok := nbt.Get[nbt.Compound](data, side)
	if !ok {
		t.Fatalf("block entity NBT has no %s: %#v", side, data)
	}
	list, ok := nbt.Get[nbt.List](compound, "messages")
	if !ok || len(list.Items) != 4 {
		t.Fatalf("%s.messages = %#v, want four lines", side, compound["messages"])
	}
	for i, item := range list.Items {
		line, ok := item.(nbt.String)
		if !ok {
			t.Fatalf("%s message %d = %#v, want a plain string", side, i, item)
		}
		messages[i] = string(line)
	}
	if c, ok := nbt.Get[nbt.String](compound, "color"); ok {
		color = string(c)
	}
	if glow, ok := nbt.Get[nbt.Byte](compound, "has_glowing_text"); ok && glow != 0 {
		glowing = true
	}
	return messages, color, glowing
}

func signWaxed(t *testing.T, data nbt.Compound) bool {
	t.Helper()
	waxed, ok := nbt.Get[nbt.Byte](data, "is_waxed")
	if !ok {
		t.Fatalf("block entity NBT has no is_waxed: %#v", data)
	}
	return waxed != 0
}

func placeSignFront(c *servertest.Client, item string, x, z int32) {
	c.T.Helper()
	c.MoveTo(float64(x)+0.5, 64, float64(z)+1.5, 180, 0)
	servertest.GiveHeldItem(c, item)
	c.Settle()
	c.PlaceBlock(x, 63, z, protocol.FaceTop)
}

func TestPlacingASignOpensTheEditorAndUpdateSignWritesIt(t *testing.T) {
	t.Parallel()
	srv, c := signActor(t, "Writer")
	servertest.HoldTicks(t, srv)

	placeSignFront(c, "minecraft:oak_sign", 4, 7)
	x, y, z, front := c.AwaitOpenSignEditor()
	if x != 4 || y != 64 || z != 7 {
		t.Errorf("sign editor at (%d,%d,%d), want (4,64,7)", x, y, z)
	}
	if !front {
		t.Error("the placed sign's editor is for the back, want the front")
	}

	c.ReadTicks(srv, 1, func(int32, []byte) bool { return false })
	c.SendSignUpdate(4, 64, 7, true, [4]string{"Hello", "world", "§6Gold", ""})
	_, _, _, beType, data := c.AwaitBlockEntityData()
	if beType != protocol.BlockEntitySign {
		t.Errorf("sign block entity type = %d, want %d", beType, protocol.BlockEntitySign)
	}
	if _, has := data["id"]; has {
		t.Errorf("sign update tag carries an id: %#v", data)
	}
	messages, color, glowing := signSide(t, data, "front_text")
	if want := [4]string{"Hello", "world", "Gold", ""}; messages != want {
		t.Errorf("front text = %q, want the §-codes stripped to %q", messages, want)
	}
	if color != "black" {
		t.Errorf("front text colour = %q, want black", color)
	}
	if glowing {
		t.Error("fresh sign text glows, want it plain")
	}
	if back, _, _ := signSide(t, data, "back_text"); back != [4]string{} {
		t.Errorf("back text = %q, want it empty", back)
	}
	if signWaxed(t, data) {
		t.Error("fresh sign is waxed, want it editable")
	}
}

func TestTheSignsBackSideEditsFromTheBack(t *testing.T) {
	t.Parallel()
	_, c := signActor(t, "Writer")

	placeSignFront(c, "minecraft:oak_sign", 4, 7)
	if _, _, _, front := c.AwaitOpenSignEditor(); !front {
		t.Fatal("the placed sign's editor is for the back")
	}
	c.SendSignUpdate(4, 64, 7, true, [4]string{"One", "Two", "Three", "Four"})
	c.AwaitBlockEntityData()

	c.MoveTo(4.5, 64, 5.5, 0, 0)
	c.Settle()
	c.UseBlock(4, 64, 7)
	if _, _, _, front := c.AwaitOpenSignEditor(); front {
		t.Error("the back-side editor is for the front")
	}

	c.SendSignUpdate(4, 64, 7, false, [4]string{"Back", "of", "the", "sign"})
	_, _, _, _, data := c.AwaitBlockEntityData()
	if back, _, _ := signSide(t, data, "back_text"); back != [4]string{"Back", "of", "the", "sign"} {
		t.Errorf("back text = %q, want %q", back, [4]string{"Back", "of", "the", "sign"})
	}
	if frontMessages, _, _ := signSide(t, data, "front_text"); frontMessages != [4]string{"One", "Two", "Three", "Four"} {
		t.Errorf("front text = %q, want it left alone", frontMessages)
	}
}

func TestAWaxedSignRefusesAnUpdate(t *testing.T) {
	t.Parallel()
	srv, c := signActor(t, "Waxer")
	servertest.HoldTicks(t, srv)

	placeSignFront(c, "minecraft:oak_sign", 4, 7)
	c.AwaitOpenSignEditor()
	c.ReadTicks(srv, 1, func(int32, []byte) bool { return false })

	servertest.GiveHeldItem(c, "minecraft:honeycomb")
	c.PlaceBlock(4, 64, 7, protocol.FaceTop)
	x, y, z, beType, data := c.AwaitBlockEntityData()
	if x != 4 || y != 64 || z != 7 || beType != protocol.BlockEntitySign {
		t.Fatalf("wax block entity at (%d,%d,%d), type %d, want (4,64,7), type %d", x, y, z, beType, protocol.BlockEntitySign)
	}
	if !signWaxed(t, data) {
		t.Fatal("the waxed sign's block entity is not waxed")
	}
	if _, has := data["id"]; has {
		t.Errorf("the sign's update tag carries an id: %#v", data)
	}
	if _, _, _, d := c.AwaitWorldEvent(protocol.WorldEventWaxOn); d != 0 {
		t.Errorf("wax event data = %d, want 0", d)
	}
	if name := c.AwaitSoundName(); name != "minecraft:item.honeycomb.wax_on" {
		t.Errorf("wax sound = %q, want item.honeycomb.wax_on", name)
	}

	c.ReadTicks(srv, 1, func(int32, []byte) bool { return false })

	c.SendSignUpdate(4, 64, 7, true, [4]string{"Nope", "Nope", "Nope", "Nope"})
	c.ExpectNoneWithinTicks(srv, 3, servertest.PacketIs(protocol.IDPlayBlockEntityData))

	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{})
	c.Settle()
	c.UseBlock(4, 64, 7)
	if name := c.AwaitSoundName(); name != "minecraft:block.sign.waxed_interact_fail" {
		t.Errorf("waxed sign click sound = %q, want the wobble", name)
	}
	c.ExpectNoneWithinTicks(srv, 3, servertest.PacketIs(protocol.IDPlayOpenSignEditor))
}

func TestApplyingGlowDyeAndWaxToASign(t *testing.T) {
	t.Parallel()
	srv, c := signActor(t, "Painter")
	servertest.HoldTicks(t, srv)

	placeSignFront(c, "minecraft:oak_sign", 4, 7)
	c.AwaitOpenSignEditor()
	c.ReadTicks(srv, 1, func(int32, []byte) bool { return false })
	c.SendSignUpdate(4, 64, 7, true, [4]string{"Some", "text", "on", "it"})
	c.AwaitBlockEntityData()

	servertest.GiveHeldItem(c, "minecraft:red_dye")
	c.PlaceBlock(4, 64, 7, protocol.FaceTop)
	_, _, _, _, data := c.AwaitBlockEntityData()
	if messages, color, _ := signSide(t, data, "front_text"); messages != [4]string{"Some", "text", "on", "it"} {
		t.Errorf("dye rewrote the text: %q", messages)
	} else if color != "red" {
		t.Errorf("dyed front text colour = %q, want red", color)
	}
	if name := c.AwaitSoundName(); name != "minecraft:item.dye.use" {
		t.Errorf("dye sound = %q, want the dye use", name)
	}

	servertest.GiveHeldItem(c, "minecraft:glow_ink_sac")
	c.PlaceBlock(4, 64, 7, protocol.FaceTop)
	_, _, _, _, data = c.AwaitBlockEntityData()
	if _, _, glowing := signSide(t, data, "front_text"); !glowing {
		t.Error("glow ink did not make the front glow")
	}
	if name := c.AwaitSoundName(); name != "minecraft:item.glow_ink_sac.use" {
		t.Errorf("glow ink sound = %q, want the glow ink use", name)
	}

	servertest.GiveHeldItem(c, "minecraft:ink_sac")
	c.PlaceBlock(4, 64, 7, protocol.FaceTop)
	_, _, _, _, data = c.AwaitBlockEntityData()
	if _, _, glowing := signSide(t, data, "front_text"); glowing {
		t.Error("ink sac did not take the glow off")
	}
	if name := c.AwaitSoundName(); name != "minecraft:item.ink_sac.use" {
		t.Errorf("ink sac sound = %q, want the ink sac use", name)
	}

	servertest.GiveHeldItem(c, "minecraft:honeycomb")
	c.PlaceBlock(4, 64, 7, protocol.FaceTop)
	_, _, _, _, data = c.AwaitBlockEntityData()
	if !signWaxed(t, data) {
		t.Error("honeycomb did not wax the sign")
	}
	c.AwaitWorldEvent(protocol.WorldEventWaxOn)
}

func TestAnotherPlayerSeesTheSignTextAndTheEditStaysWithItsHolder(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")
	watcher.ExpectPlayerAdded("Actor")
	servertest.HoldTicks(t, srv)

	placeSignFront(actor, "minecraft:oak_sign", 4, 7)
	actor.AwaitOpenSignEditor()
	actor.ReadTicks(srv, 1, func(int32, []byte) bool { return false })

	watcher.SendSignUpdate(4, 64, 7, true, [4]string{"Hacked", "", "", ""})
	watcher.Settle()

	actor.SendSignUpdate(4, 64, 7, true, [4]string{"Mine", "not", "yours", ""})
	_, _, _, _, data := actor.AwaitBlockEntityData()
	if messages, _, _ := signSide(t, data, "front_text"); messages != [4]string{"Mine", "not", "yours", ""} {
		t.Fatalf("front text = %q, want the writer's", messages)
	}
	_, _, _, _, seen := watcher.AwaitBlockEntityData()
	if messages, _, _ := signSide(t, seen, "front_text"); messages != [4]string{"Mine", "not", "yours", ""} {
		t.Errorf("the watcher saw %q, want the writer's %q", messages, [4]string{"Mine", "not", "yours", ""})
	}

	watcher.MoveTo(4.5, 64, 8.5, 180, 0)
	watcher.Settle()
	watcher.UseBlock(4, 64, 7)
	if x, y, z, front := watcher.AwaitOpenSignEditor(); front {
		if x != 4 || y != 64 || z != 7 {
			t.Errorf("watcher's editor at (%d,%d,%d), want (4,64,7)", x, y, z)
		}
	}
	watcher.SendSignUpdate(4, 64, 7, true, [4]string{"Theirs", "now", "", ""})
	_, _, _, _, data = watcher.AwaitBlockEntityData()
	if messages, _, _ := signSide(t, data, "front_text"); messages != [4]string{"Theirs", "now", "", ""} {
		t.Errorf("front text = %q, want the watcher's", messages)
	}
}

func TestSignTextSurvivesARestart(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	srv, c := servertest.Join(t, cfg, "Writer")

	placeSignFront(c, "minecraft:oak_sign", 4, 7)
	c.AwaitOpenSignEditor()
	c.SendSignUpdate(4, 64, 7, true, [4]string{"Alpha", "Bravo", "Charlie", "Delta"})
	c.AwaitBlockEntityData()

	c.Disconnect()
	srv.Shutdown()
	restarted := *cfg
	_, reader := servertest.Join(t, &restarted, "Reader")

	servertest.GiveHeldItem(reader, "minecraft:red_dye")
	reader.MoveTo(4.5, 64, 8.5, 180, 0)
	reader.Settle()
	reader.PlaceBlock(4, 64, 7, protocol.FaceTop)
	_, _, _, beType, data := reader.AwaitBlockEntityData()
	if beType != protocol.BlockEntitySign {
		t.Fatalf("reloaded sign block entity type = %d, want %d", beType, protocol.BlockEntitySign)
	}
	if messages, color, glowing := signSide(t, data, "front_text"); messages != [4]string{"Alpha", "Bravo", "Charlie", "Delta"} {
		t.Errorf("reloaded front text = %q, want what was written", messages)
	} else if color != "red" {
		t.Errorf("reloaded front text colour = %q, want the dye's red", color)
	} else if glowing {
		t.Error("reloaded front text glows, want it plain")
	}
	if signWaxed(t, data) {
		t.Error("reloaded sign is waxed, want it unwaxed")
	}
}

func TestTheApplicatorsSpendOneItemOutsideCreative(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Spender")

	sign, ok := registry.ItemID("minecraft:oak_sign")
	if !ok {
		t.Fatal("the item registry has no minecraft:oak_sign")
	}
	dye, ok := registry.ItemID("minecraft:red_dye")
	if !ok {
		t.Fatal("the item registry has no minecraft:red_dye")
	}
	srv.GiveSlot("Spender", player.HotbarSlot, protocol.ItemStack{ItemID: sign, Count: 1})
	srv.GiveSlot("Spender", player.HotbarSlot+1, protocol.ItemStack{ItemID: dye, Count: 2})

	c.MoveTo(4.5, 64, 8.5, 180, 0)
	c.Settle()
	c.PlaceBlock(4, 63, 7, protocol.FaceTop)
	if _, _, _, front := c.AwaitOpenSignEditor(); !front {
		t.Fatal("survival placement opened the back editor")
	}
	servertest.WaitForTicks(t, srv, 60, func() bool {
		return srv.InventorySlot("Spender", player.HotbarSlot).Empty()
	})
	if held := srv.InventorySlot("Spender", player.HotbarSlot); !held.Empty() {
		t.Errorf("sign stack after the placement = %d, want it spent", held.Count)
	}

	c.SendSignUpdate(4, 64, 7, true, [4]string{"Worth", "a", "dye", ""})
	c.AwaitBlockEntityData()

	c.Send(protocol.IDPlayHeldItemIn, func(b *protocol.Buffer) { b.PutI16(1) })
	c.Settle()
	c.PlaceBlock(4, 64, 7, protocol.FaceTop)
	c.AwaitBlockEntityData()
	if name := c.AwaitSoundName(); name != "minecraft:item.dye.use" {
		t.Errorf("dye sound = %q, want the dye use", name)
	}
	servertest.WaitForTicks(t, srv, 60, func() bool {
		return srv.InventorySlot("Spender", player.HotbarSlot+1).Count == 1
	})
	if got := srv.InventorySlot("Spender", player.HotbarSlot+1); got.Count != 1 {
		t.Errorf("dye stack after colouring = %d, want one of the two spent", got.Count)
	}
}

func TestAHangingSignOpensItsEditorToo(t *testing.T) {
	t.Parallel()
	srv, c := signActor(t, "Hanger")
	servertest.HoldTicks(t, srv)

	srv.SetBlock(5, 66, 7, servertest.MustState(t, "minecraft:stone", nil))
	c.MoveTo(5.5, 64, 7.5, 0, -89)
	servertest.GiveHeldItem(c, "minecraft:oak_hanging_sign")
	c.Settle()
	c.PlaceBlock(5, 66, 7, protocol.FaceBottom)

	if x, y, z, front := c.AwaitOpenSignEditor(); front {
		if x != 5 || y != 65 || z != 7 {
			t.Fatalf("sign editor at (%d,%d,%d), want (5,65,7)", x, y, z)
		}
	}
	c.ReadTicks(srv, 1, func(int32, []byte) bool { return false })
	c.SendSignUpdate(5, 65, 7, true, [4]string{"Up", "here", "", ""})
	_, _, _, beType, data := c.AwaitBlockEntityData()
	if beType != protocol.BlockEntityHangingSign {
		t.Fatalf("hanging sign block entity type = %d, want %d", beType, protocol.BlockEntityHangingSign)
	}
	if _, has := data["id"]; has {
		t.Errorf("hanging sign update tag carries an id: %#v", data)
	}
	if messages, _, _ := signSide(t, data, "front_text"); messages != [4]string{"Up", "here", "", ""} {
		t.Errorf("hanging sign front text = %q, want what was written", messages)
	}

	servertest.GiveHeldItem(c, "minecraft:honeycomb")
	c.PlaceBlock(5, 65, 7, protocol.FaceTop)
	_, _, _, _, data = c.AwaitBlockEntityData()
	if !signWaxed(t, data) {
		t.Error("honeycomb did not wax the hanging sign")
	}
	c.AwaitWorldEvent(protocol.WorldEventWaxOn)
	if name := c.AwaitSoundName(); name != "minecraft:item.honeycomb.wax_on" {
		t.Errorf("wax sound = %q, want item.honeycomb.wax_on", name)
	}
	c.UseBlock(5, 65, 7)
	if name := c.AwaitSoundName(); name != "minecraft:block.hanging_sign.waxed_interact_fail" {
		t.Errorf("waxed hanging sign click sound = %q, want its own wobble", name)
	}
}

func TestASneakingPlayerHangsACeilingSignOnItsMiddleChain(t *testing.T) {
	t.Parallel()
	srv, c := signActor(t, "Sneaker")
	servertest.HoldTicks(t, srv)

	stone := servertest.MustState(t, "minecraft:stone", nil)
	for _, tc := range []struct {
		sneaking bool
		x        int32
		attached string
	}{
		{sneaking: true, x: 5, attached: "true"},
		{sneaking: false, x: 8, attached: "false"},
	} {
		srv.SetBlock(tc.x, 66, 7, stone)
		c.MoveTo(float64(tc.x)+0.5, 64, 7.5, 45, -89)
		c.SendSneak(tc.sneaking)
		servertest.GiveHeldItem(c, "minecraft:oak_hanging_sign")
		c.Settle()
		c.PlaceBlock(tc.x, 66, 7, protocol.FaceBottom)
		c.AwaitOpenSignEditor()

		name, props := servertest.StateProps(srv.BlockAt(tc.x, 65, 7))
		if name != "minecraft:oak_hanging_sign" || props["attached"] != tc.attached {
			t.Fatalf("sneaking=%v: sign = %s %v, want oak_hanging_sign attached=%s", tc.sneaking, name, props, tc.attached)
		}
		if tc.sneaking && props["rotation"] != "10" {
			t.Errorf("sneaking: rotation = %s, want 10", props["rotation"])
		}
	}
}

func TestPlacingAPickedSignKeepsItsText(t *testing.T) {
	t.Parallel()
	_, c := signActor(t, "Writer")

	placeSignFront(c, "minecraft:oak_sign", 4, 7)
	if _, _, _, front := c.AwaitOpenSignEditor(); !front {
		t.Fatal("the placed sign's editor is for the back")
	}
	c.SendSignUpdate(4, 64, 7, true, [4]string{"Hello", "world", "", ""})
	c.AwaitBlockEntityData()

	picked := servertest.PickedStack(t, c, 4, 64, 7, true)
	if _, tag, ok := picked.BlockEntityDataOf(); ok {
		t.Errorf("the picked sign carried block_entity_data %v, want its text in components only", tag)
	}
	front, ok := picked.SignTextOf(true)
	if !ok {
		t.Fatalf("the picked sign carried no sign_text_front: %+v", picked)
	}
	if want := (protocol.SignText{Messages: [4]nbt.Tag{nbt.String("Hello"), nbt.String("world"), nbt.String(""), nbt.String("")},
		Dye: 15}); !reflect.DeepEqual(front, want) {
		t.Errorf("the picked sign's sign_text_front = %+v, want %+v", front, want)
	}
	if back, ok := picked.SignTextOf(false); ok {
		t.Errorf("the picked sign carried sign_text_back %+v, want none", back)
	}
	if picked.Waxed() {
		t.Error("the picked unwaxed sign carried minecraft:waxed")
	}

	c.PlaceBlock(6, 63, 7, protocol.FaceTop)
	_, placed := collectPlacedSign(c, 6, 64, 7)
	if placed == nil {
		t.Fatal("the placed sign's text never reached the client")
	}
	if messages, _, _ := signSide(t, placed, "front_text"); messages != [4]string{"Hello", "world", "", ""} {
		t.Errorf("the placed sign's front text = %q, want the picked sign's", messages)
	}
}

func collectPlacedSign(c *servertest.Client, x, y, z int32) (opened bool, placed nbt.Compound) {
	c.T.Helper()
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayOpenSignEditor:
			opened = true
		case protocol.IDPlayBlockEntityData:
			r := protocol.NewReader(data)
			if px, py, pz := r.ReadPosition(); px == x && py == y && pz == z {
				r.ReadVarInt()
				if tag, _, err := nbt.DecodeNetwork(r.Rest()); err == nil {
					placed, _ = tag.(nbt.Compound)
				}
			}
		}
	})
	return opened, placed
}
