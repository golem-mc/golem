package network

import (
	"bytes"
	"fmt"
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/registry"
)

func wantDecodeFailed(packet string) []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{
		Translate: "disconnect.genericReason",
		With:      []protocol.Text{{Text: "Internal Exception: io.netty.handler.codec.DecoderException: Failed to decode packet 'serverbound/minecraft:" + packet + "'"}},
	})
	return b.Bytes()
}

func wantExtraBytes(state, packet, class string, extra int) []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{
		Translate: "disconnect.genericReason",
		With: []protocol.Text{{Text: fmt.Sprintf(
			"Internal Exception: io.netty.handler.codec.DecoderException: java.io.IOException: Packet %s/serverbound/minecraft:%s (%s) was larger than I expected, found %d bytes extra whilst reading packet serverbound/minecraft:%s",
			state, packet, class, extra, packet)}},
	})
	return b.Bytes()
}

func wantDisconnect(key string) []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{Translate: key})
	return b.Bytes()
}

func wantLoginDisconnect(key string) []byte {
	var b protocol.Buffer
	b.PutString(protocol.JSONText(protocol.Text{Translate: key}))
	return b.Bytes()
}

func expectDecodeDisconnect(t *testing.T, srv *server.Server, c *servertest.Client, packet string) {
	t.Helper()
	if reason := c.ExpectPlay(protocol.IDPlayDisconnect); !bytes.Equal(reason, wantDecodeFailed(packet)) {
		t.Errorf("disconnect reason % X, want % X", reason, wantDecodeFailed(packet))
	}
	servertest.WaitFor(t, srv, 100, func() bool { return srv.PlayerCount() == 0 })
}

func TestAWireValueTheDecoderRefusesDisconnectsItsSender(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		packet string
		send   func(*servertest.Client)
	}{
		{
			"a use item on that ends mid-field",
			"use_item_on",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayUseItemOn, func(b *protocol.Buffer) { b.PutVarInt(protocol.HandMain) })
			},
		},
		{
			"a player action whose status is below the enum",
			"player_action",
			func(c *servertest.Client) { c.SendPlayerAction(-1) },
		},
		{
			"a player action whose status is past the enum",
			"player_action",
			func(c *servertest.Client) { c.SendPlayerAction(9) },
		},
		{
			"an empty use item",
			"use_item",
			func(c *servertest.Client) { c.Send(protocol.IDPlayUseItem, func(b *protocol.Buffer) {}) },
		},
		{
			"a player action that ends mid-field",
			"player_action",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayPlayerAction, func(b *protocol.Buffer) { b.PutVarInt(0) })
			},
		},
		{
			"a click container claiming a negative number of changed slots",
			"container_click",
			func(c *servertest.Client) { c.ClickClaims(-1) },
		},
		{
			"a click container claiming more changed slots than the codec's 128",
			"container_click",
			func(c *servertest.Client) { c.ClickClaims(129) },
		},
		{
			"a hashed slot adding more components than the codec's 256",
			"container_click",
			func(c *servertest.Client) { c.ClickHashedComponents(257, 0) },
		},
		{
			"a hashed slot removing more components than the codec's 256",
			"container_click",
			func(c *servertest.Client) { c.ClickHashedComponents(0, 257) },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, connect := servertest.Start(t, servertest.BlockTestConfig())

			sender := connect().Join("Sender")

			tc.send(sender)
			expectDecodeDisconnect(t, srv, sender, tc.packet)

			keeper := connect().Join("Keeper")
			keeper.Chat("still here")
			keeper.ExpectChat("Keeper", "still here")
		})
	}
}

func nestedCreativeSlot(b *protocol.Buffer, slot int16, item, levels int32) {
	b.PutI16(slot)
	b.PutVarInt(1) // the count
	b.PutVarInt(item)
	b.PutVarInt(1) // one component added
	b.PutVarInt(0) // none removed
	b.PutVarInt(protocol.DataComponentContainer)
	var value protocol.Buffer
	for range levels {
		value.PutVarInt(1) // one entry
		value.PutBool(true)
		value.PutVarInt(item) // the entry's item
		value.PutVarInt(1)    // the entry's count
		value.PutVarInt(1)    // one component added
		value.PutVarInt(0)    // none removed
		value.PutVarInt(protocol.DataComponentContainer)
	}
	value.PutVarInt(0) // the innermost entry adds nothing
	value.PutVarInt(0) // and removes nothing
	b.PutVarInt(int32(value.Len()))
	b.PutRaw(value.Bytes())
}

func TestDeeplyNestedCreativeSlotDisconnectsOnlyTheSender(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.SurvivalTestConfig())

	watcher := connect().Join("Watcher")

	bomber := connect().Join("Bomber")
	bomberEntity := watcher.ExpectPlayerAdded("Bomber")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Bomber")

	bomber.Send(protocol.IDPlayCreativeSlot, func(b *protocol.Buffer) {
		nestedCreativeSlot(b, 36, 1, 1_100_000)
	})

	var want protocol.Buffer
	want.PutText(protocol.Text{
		Translate: "disconnect.genericReason",
		With:      []protocol.Text{{Text: "Internal Exception: io.netty.handler.codec.DecoderException: Failed to decode packet 'serverbound/minecraft:set_creative_mode_slot'"}},
	})
	if got := bomber.ExpectPlay(protocol.IDPlayDisconnect); !bytes.Equal(got, want.Bytes()) {
		t.Errorf("disconnect reason % X, want % X", got, want.Bytes())
	}
	servertest.WaitFor(t, srv, 100, func() bool { return srv.PlayerCount() == 1 })

	watcher.ExpectPlayerRemoved(bomberEntity, "Bomber")
	watcher.ExpectAnnouncement("multiplayer.player.left", "Bomber")
	watcher.Chat("still here")
	watcher.ExpectChat("Watcher", "still here")
}

func TestAPlayPacketThatFailsToDecodeDisconnectsItsSender(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		packet string
		send   func(*servertest.Client)
	}{
		{
			"a chat whose string overflows its limit",
			"chat",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayChatMessage, func(b *protocol.Buffer) { b.PutVarInt(3*256 + 1) })
			},
		},
		{
			"a chat command whose string overflows its limit",
			"chat_command",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayChatCommand, func(b *protocol.Buffer) { b.PutVarInt(3*32767 + 1) })
			},
		},
		{
			"a signed chat command whose string overflows its limit",
			"chat_command_signed",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlaySignedChatCommand, func(b *protocol.Buffer) { b.PutVarInt(3*32767 + 1) })
			},
		},
		{
			"a command suggestion whose string overflows its limit",
			"command_suggestion",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayCommandSuggestion, func(b *protocol.Buffer) {
					b.PutVarInt(0) // the request's ID
					b.PutVarInt(3*32500 + 1)
				})
			},
		},
		{
			"client information whose locale overflows its limit",
			"client_information",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayClientInformation, func(b *protocol.Buffer) { b.PutVarInt(3*16 + 1) })
			},
		},
		{
			"client information that ends after the skin parts",
			"client_information",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayClientInformation, func(b *protocol.Buffer) {
					b.PutString("en")
					b.PutI8(10)
					b.PutVarInt(0)  // chat mode
					b.PutBool(true) // chat colors
					b.PutU8(0xff)   // skin parts
				})
			},
		},
		{
			"a plugin message whose channel overflows its limit",
			"custom_payload",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayPluginMessageIn, func(b *protocol.Buffer) { b.PutVarInt(3*32767 + 1) })
			},
		},
		{
			"a click container cut off before its claims",
			"container_click",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayClickContainer, func(b *protocol.Buffer) { b.PutVarInt(0) })
			},
		},
		{
			"a rename whose string overflows its limit",
			"rename_item",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayRenameItemIn, func(b *protocol.Buffer) { b.PutVarInt(3*32767 + 1) })
			},
		},
		{
			"a close container cut off",
			"container_close",
			func(c *servertest.Client) { c.Send(protocol.IDPlayCloseContainerIn, nil) },
		},
		{
			"a container button click cut off",
			"container_button_click",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayContainerButtonClickIn, func(b *protocol.Buffer) { b.PutVarInt(0) })
			},
		},
		{
			"an attack cut off",
			"attack",
			func(c *servertest.Client) { c.Send(protocol.IDPlayAttackIn, nil) },
		},
		{
			"an interact cut off",
			"interact",
			func(c *servertest.Client) { c.Send(protocol.IDPlayInteractIn, nil) },
		},
		{
			"a client command cut off",
			"client_command",
			func(c *servertest.Client) { c.Send(protocol.IDPlayClientCommandIn, nil) },
		},
		{
			"a client command whose action is past the enum",
			"client_command",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayClientCommandIn, func(b *protocol.Buffer) { b.PutVarInt(5) })
			},
		},
		{
			"a debug subscription request cut off",
			"debug_subscription_request",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayDebugSubscriptionRequest, func(b *protocol.Buffer) { b.PutVarInt(1) })
			},
		},
		{
			"a debug subscription naming an unknown registry id",
			"debug_subscription_request",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayDebugSubscriptionRequest, func(b *protocol.Buffer) {
					b.PutVarInt(1)  // one subscription
					b.PutVarInt(99) // not an entry of the registry
				})
			},
		},
		{
			"a debug subscription request past the codec's 32",
			"debug_subscription_request",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayDebugSubscriptionRequest, func(b *protocol.Buffer) { b.PutVarInt(33) })
			},
		},
		{
			"a teleport acceptance cut off",
			"accept_teleportation",
			func(c *servertest.Client) { c.Send(protocol.IDPlayConfirmTeleport, nil) },
		},
		{
			"a position cut off",
			"move_player_pos",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayPosition, func(b *protocol.Buffer) { b.PutF64(0) })
			},
		},
		{
			"a position and rotation cut off",
			"move_player_pos_rot",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayPositionAndRotation, func(b *protocol.Buffer) { b.PutF64(0) })
			},
		},
		{
			"a rotation cut off",
			"move_player_rot",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayRotation, func(b *protocol.Buffer) { b.PutF32(0) })
			},
		},
		{
			"movement flags cut off",
			"move_player_status_only",
			func(c *servertest.Client) { c.Send(protocol.IDPlayMovementFlags, nil) },
		},
		{
			"a pick item from block cut off",
			"pick_item_from_block",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayPickItemFromBlock, func(b *protocol.Buffer) { b.PutPosition(0, 63, 1) })
			},
		},
		{
			"a held item change cut off",
			"set_carried_item",
			func(c *servertest.Client) { c.Send(protocol.IDPlayHeldItemIn, nil) },
		},
		{
			"player input cut off",
			"player_input",
			func(c *servertest.Client) { c.Send(protocol.IDPlayPlayerInput, nil) },
		},
		{
			"player abilities cut off",
			"player_abilities",
			func(c *servertest.Client) { c.Send(protocol.IDPlayPlayerAbilitiesIn, nil) },
		},
		{
			"a player command cut off",
			"player_command",
			func(c *servertest.Client) { c.Send(protocol.IDPlayPlayerCommand, nil) },
		},
		{
			"a player command with no data field",
			"player_command",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayPlayerCommand, func(b *protocol.Buffer) {
					b.PutVarInt(0) // entity ID
					b.PutVarInt(protocol.PlayerCommandStartSprinting)
				})
			},
		},
		{
			"a player command whose action is past the enum",
			"player_command",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayPlayerCommand, func(b *protocol.Buffer) {
					b.PutVarInt(0) // entity ID
					b.PutVarInt(9) // one past vanilla's last action (6)
					b.PutVarInt(0) // the data field
				})
			},
		},
		{
			"a keep alive cut off",
			"keep_alive",
			func(c *servertest.Client) { c.Send(protocol.IDPlayKeepAliveIn, nil) },
		},
		{
			"a custom click action with an invalid identifier",
			"custom_click_action",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayCustomClickAction, func(b *protocol.Buffer) {
					b.PutString("INVALID!")
					b.PutBytes([]byte{0})
				})
			},
		},
		{
			"a custom click action with corrupt NBT",
			"custom_click_action",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayCustomClickAction, func(b *protocol.Buffer) {
					b.PutString("minecraft:test")
					b.PutBytes([]byte{99})
				})
			},
		},
		{
			"a custom click action whose payload overflows its limit",
			"custom_click_action",
			func(c *servertest.Client) {
				c.Send(protocol.IDPlayCustomClickAction, func(b *protocol.Buffer) {
					b.PutString("minecraft:test")
					b.PutVarInt(65537)
				})
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, sender := servertest.Join(t, servertest.BlockTestConfig(), "Sender")

			tc.send(sender)
			expectDecodeDisconnect(t, srv, sender, tc.packet)
		})
	}
}

func TestAConfigurationPacketThatFailsToDecodeDisconnectsItsSender(t *testing.T) {
	t.Parallel()
	_, connect := servertest.Start(t, servertest.BlockTestConfig())

	sender := connect()
	sender.Login("Sender")

	brand := protocol.NewReader(sender.Expect(protocol.IDConfigPluginMessage))
	if got := brand.ReadString(32767); got != "minecraft:brand" {
		t.Errorf("first plugin message channel = %q, want minecraft:brand", got)
	}
	sender.Expect(protocol.IDKnownPacks)

	sender.Send(protocol.IDClientInformation, func(b *protocol.Buffer) {
		b.PutString("en")
		b.PutI8(10)
		b.PutVarInt(0)  // chat mode
		b.PutBool(true) // chat colors
		b.PutU8(0xff)   // skin parts
	})
	if reason := sender.Expect(protocol.IDConfigDisconnect); !bytes.Equal(reason, wantDecodeFailed("client_information")) {
		t.Errorf("disconnect reason % X, want % X", reason, wantDecodeFailed("client_information"))
	}

	keeper := connect().Join("Keeper")
	keeper.Chat("still here")
	keeper.ExpectChat("Keeper", "still here")
}

func TestAnUnwantedConfigurationReplyDisconnectsItsSender(t *testing.T) {
	tests := []struct {
		name   string
		id     int32
		build  func(b *protocol.Buffer)
		reason []byte
		want   string
	}{
		{"known packs past the codec limit", protocol.IDKnownPacksIn, func(b *protocol.Buffer) {
			b.PutVarInt(65)
			for range 65 {
				b.PutString("minecraft")
				b.PutString("core")
				b.PutString(registry.Version)
			}
		}, wantDecodeFailed("select_known_packs"), "no configuration disconnect for a known-packs count past the codec's 64"},
		{"cookie response", protocol.IDConfigCookieResponse, func(b *protocol.Buffer) {
			b.PutString("minecraft:test")
			b.PutBool(false)
		}, wantDisconnect("multiplayer.disconnect.unexpected_query_response"), "no configuration disconnect for an unsolicited cookie response"},
		{"custom click action with an invalid identifier", protocol.IDConfigCustomClickAction, func(b *protocol.Buffer) {
			b.PutString("INVALID!")
			b.PutBytes([]byte{0})
		}, wantDecodeFailed("custom_click_action"), "no configuration disconnect for a custom click action with an invalid identifier"},
		{"custom click action with corrupt NBT", protocol.IDConfigCustomClickAction, func(b *protocol.Buffer) {
			b.PutString("minecraft:test")
			b.PutBytes([]byte{99})
		}, wantDecodeFailed("custom_click_action"), "no configuration disconnect for a custom click action with corrupt NBT"},
		{"custom click action with trailing bytes", protocol.IDConfigCustomClickAction, func(b *protocol.Buffer) {
			b.PutString("minecraft:test")
			b.PutBytes([]byte{0})
			b.PutU8(1)
		}, wantExtraBytes("configuration", "custom_click_action", "ServerboundCustomClickActionPacket", 1), "no configuration disconnect for a custom click action with trailing bytes"},
	}
	_, connect := servertest.Start(t, servertest.BlockTestConfig())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sender := connect()
			sender.Login("Sender")

			sender.Expect(protocol.IDConfigPluginMessage)
			sender.Expect(protocol.IDKnownPacks)

			sender.Send(tt.id, tt.build)
			reason, ok := servertest.ReadUntil(t, sender, servertest.ExpectTimeout, protocol.IDConfigDisconnect)
			if !ok {
				t.Fatal(tt.want)
			}
			if !bytes.Equal(reason, tt.reason) {
				t.Errorf("disconnect reason % X, want % X", reason, tt.reason)
			}
		})
	}
}

func TestANaNMoveKicksWithInvalidPlayerMovement(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Mover")

	c.MoveTo(math.NaN(), 64, 0.5, 0, 0)
	want := wantDisconnect("multiplayer.disconnect.invalid_player_movement")
	if reason := c.ExpectPlay(protocol.IDPlayDisconnect); !bytes.Equal(reason, want) {
		t.Errorf("disconnect reason % X, want % X", reason, want)
	}
	servertest.WaitFor(t, srv, 100, func() bool { return srv.PlayerCount() == 0 })
}

func TestAnInfiniteCoordinateIsClampedNotDropped(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Mover")

	c.MoveTo(math.Inf(1), 64, 0.5, 0, 0)
	servertest.WaitFor(t, srv, 100, func() bool {
		return srv.PlayerPosition("Mover").X == 30_000_000
	})
	if got := srv.PlayerCount(); got != 1 {
		t.Fatalf("player count = %d, want the infinite move not to cost its sender the connection", got)
	}
	c.Chat("still here")
	c.ExpectChat("Mover", "still here")
}

func TestAnUnknownConfigurationPacketIDDisconnectsItsSender(t *testing.T) {
	t.Parallel()
	_, connect := servertest.Start(t, servertest.BlockTestConfig())

	sender := connect()
	sender.Login("Sender")

	sender.Expect(protocol.IDConfigPluginMessage)
	sender.Expect(protocol.IDKnownPacks)

	sender.Send(protocol.IDConfigAcceptCodeOfConduct+1, nil)
	var want protocol.Buffer
	want.PutText(protocol.Text{
		Translate: "disconnect.genericReason",
		With: []protocol.Text{{Text: fmt.Sprintf(
			"Internal Exception: io.netty.handler.codec.DecoderException: Received unknown packet id %d",
			protocol.IDConfigAcceptCodeOfConduct+1)}},
	})
	reason, ok := servertest.ReadUntil(t, sender, servertest.ExpectTimeout, protocol.IDConfigDisconnect)
	if !ok {
		t.Fatal("no configuration disconnect for an id past the serverbound range")
	}
	if !bytes.Equal(reason, want.Bytes()) {
		t.Errorf("disconnect reason % X, want % X", reason, want.Bytes())
	}
}

func TestAnUnknownPlayPacketIDDisconnectsItsSender(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Sender")

	c.Send(protocol.IDPlayCustomClickAction+1, nil)
	var b protocol.Buffer
	b.PutText(protocol.Text{
		Translate: "disconnect.genericReason",
		With:      []protocol.Text{{Text: "Internal Exception: io.netty.handler.codec.DecoderException: Received unknown packet id 69"}},
	})
	if reason := c.ExpectPlay(protocol.IDPlayDisconnect); !bytes.Equal(reason, b.Bytes()) {
		t.Errorf("disconnect reason % X, want % X", reason, b.Bytes())
	}
	servertest.WaitFor(t, srv, 100, func() bool { return srv.PlayerCount() == 0 })
}

func TestALegitimateCustomClickActionIsNotKicked(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Sender")

	c.Send(protocol.IDPlayCustomClickAction, func(b *protocol.Buffer) {
		b.PutString("minecraft:test")
		b.PutVarInt(1) // one payload byte
		b.PutU8(0)     // an empty NBT tag, which the docs allow
	})
	if got := srv.PlayerCount(); got != 1 {
		t.Fatalf("player count = %d, want the top-of-range id not to cost its sender the connection", got)
	}
	c.Chat("still here")
	c.ExpectChat("Sender", "still here")
}

func TestAnOversizedCustomPayloadDisconnectsItsSender(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Sender")

	c.Send(protocol.IDPlayPluginMessageIn, func(b *protocol.Buffer) {
		b.PutString("foo:bar")
		b.PutRaw(bytes.Repeat([]byte{0}, 32768))
	})
	expectDecodeDisconnect(t, srv, c, "custom_payload")
}

func TestALoginCookieResponseWhereStartIsDueDisconnectsItsSender(t *testing.T) {
	t.Parallel()
	_, c := servertest.Dial(t, servertest.BlockTestConfig())

	c.Handshake(protocol.NextStateLogin)
	c.Send(protocol.IDLoginCookieResponse, func(b *protocol.Buffer) {
		b.PutString("minecraft:test")
		b.PutBool(false) // no payload
	})
	want := wantLoginDisconnect("multiplayer.disconnect.unexpected_query_response")
	if reason := c.Expect(protocol.IDLoginDisconnect); !bytes.Equal(reason, want) {
		t.Errorf("login disconnect reason % X, want % X", reason, want)
	}
}
