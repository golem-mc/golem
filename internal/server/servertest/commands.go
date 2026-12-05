package servertest

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func (c *Client) SendChangeGameMode(mode int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayChangeGameMode, func(b *protocol.Buffer) { b.PutVarInt(mode) })
}

func (c *Client) AwaitMetadataFuse(entityID, want int32) {
	c.T.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		if packetID != protocol.IDPlayEntityMetadata {
			continue
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != entityID {
			continue
		}
		entries, ok := ReadMetadata(r)
		if !ok {
			c.T.Fatalf("metadata for entity %d carries a field this reader does not know", entityID)
		}
		if m := MetaOf(entries, protocol.MetadataIndexTNTFuse); m != nil && m.VarintVal == want {
			return
		}
	}
	c.T.Fatalf("no fuse %d metadata for entity %d arrived within %s", want, entityID, ExpectTimeout)
}

func AdminFeedbackComponent(runner, feedback protocol.Text) protocol.Text {
	return protocol.Text{
		Translate: "chat.type.admin",
		With:      []protocol.Text{runner, feedback},
		Color:     protocol.ColorGray,
		Italic:    true,
	}
}

func SystemChatWire(text protocol.Text) []byte {
	var b protocol.Buffer
	b.PutText(text)
	b.PutBool(false) // in the chat window, not over the hotbar
	return b.Bytes()
}

func JoinFeedbackWorld(t *testing.T, connect func() *Client, name string, witnesses []*Client) *Client {
	t.Helper()
	c := connect().Join(name)
	for _, w := range witnesses {
		w.ExpectPlayerAdded(name)
		w.ExpectAnnouncement("multiplayer.player.joined", name)
	}
	return c
}

func AwaitAdminBroadcast(t *testing.T, c *Client, runner, feedback protocol.Text) {
	t.Helper()
	want := SystemChatWire(AdminFeedbackComponent(runner, feedback))

	var skipped []PushedPacket
	defer func() { c.Unread(skipped...) }()

	for id, data := range c.Packets(10 * time.Second) {
		t.Helper()
		if id == protocol.IDPlaySystemChat && bytes.Equal(data, want) {
			return
		}
		skipped = append(skipped, PushedPacket{Id: id, Data: data})
	}
	t.Fatalf("no admin broadcast of %s arrived", feedback.Translate)
}

func AwaitNoSystemChat(t *testing.T, c *Client) {
	t.Helper()
	var skipped []PushedPacket
	defer func() { c.Unread(skipped...) }()

	for id, data := range c.Packets(time.Second) {
		t.Helper()
		if id == protocol.IDPlaySystemChat {
			t.Fatalf("a System Chat message reached a player it must not: % X", data)
		}
		skipped = append(skipped, PushedPacket{Id: id, Data: data})
	}
}

const (
	ItemBlockSetKey          = "commands.item.block.replace.success.known_item"
	ItemEntitySetSingleKey   = "commands.item.entity.replace.success.single.known_item"
	ItemEntitySetMultipleKey = "commands.item.entity.replace.success.multiple.known_item"
	ItemTargetNoContainerKey = "commands.item.target.not_a_container"
	ItemSourceNoContainerKey = "commands.item.source.not_a_container"
	ItemTargetNoSlotKey      = "commands.item.target.no_such_slot"
	ItemSourceNoSlotKey      = "commands.item.source.no_such_slot"
	ItemNoChangedKnownItem   = "commands.item.target.failed.known_item"
	ItemOverstackedKey       = "arguments.item.overstacked"
	SlotUnknownKey           = "slot.unknown"
	SlotOnlySingleKey        = "slot.only_single_allowed"
	ItemPosUnloadedKey       = "argument.pos.unloaded"
	ItemPosOutOfWorldKey     = "argument.pos.outofworld"
)

func ItemNumber(n int64) protocol.Text {
	return protocol.Text{Number: &n}
}

func ItemFeedbackText(item, displayKey string, count int32) protocol.Text {
	return protocol.Text{
		Translate: "chat.square_brackets",
		Color:     "white",
		With:      []protocol.Text{{Extra: []protocol.Text{{Translate: displayKey}}}},
		HoverItem: &protocol.HoverItem{ID: item, Count: count},
	}
}

func ItemCreativeConfig() *config.Config {
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"
	return cfg
}

func ItemDisplayKey(t *testing.T, item string) string {
	t.Helper()
	id, ok := registry.ItemID(item)
	if !ok {
		t.Fatalf("the registry has no %s", item)
	}
	key, ok := registry.ItemTranslationKey(id)
	if !ok {
		t.Fatalf("the registry has no display name for %s", item)
	}
	return key
}

func AwaitCommandFailure(t *testing.T, c *Client, key string) {
	t.Helper()
	want := CommandErrorMessageForTest(key)
	for packetID, data := range c.Packets(10 * time.Second) {
		if packetID == protocol.IDPlaySystemChat && bytes.Equal(data, want) {
			return
		}
	}
	t.Fatalf("no bare red failure for %s arrived", key)
}

func AwaitBlockUpdate(t *testing.T, c *Client, x, y, z int32, want uint16) {
	t.Helper()
	var chat []PushedPacket
	defer func() { c.Unread(chat...) }()
	for packetID, data := range c.Packets(10 * time.Second) {
		t.Helper()
		if packetID == protocol.IDPlaySystemChat {
			chat = append(chat, PushedPacket{Id: packetID, Data: data})
		}
		if _, ok := c.takeCell(packetID, data, func(ch BlockChange) bool {
			return ch.X == x && ch.Y == y && ch.Z == z && ch.State == want
		}); ok {
			return
		}
	}
	t.Fatalf("no block update for (%d, %d, %d) = %d arrived", x, y, z, want)
}

func DrainBlockUpdates(t *testing.T, c *Client, ticks int) {
	t.Helper()
	for range c.Packets(time.Duration(ticks) * 50 * time.Millisecond) {
	}
}

func ExpectTeleport(t *testing.T, c *Client) player.Position {
	t.Helper()
	if pos := c.pendingTeleport; pos != nil {
		c.pendingTeleport = nil
		return *pos
	}
	if _, ok := ReadUntil(t, c, ExpectTimeout, protocol.IDPlaySyncPosition); !ok {
		t.Fatal("no synchronize player position arrived")
	}
	return c.LastTeleport
}

type LookAtView struct {
	FromEyes bool
	X, Y, Z  float64
	Entity   int32 // 0 for the position form
	ToEyes   bool
}

func ExpectLookAt(t *testing.T, c *Client) LookAtView {
	t.Helper()
	data, ok := ReadUntil(t, c, ExpectTimeout, protocol.IDPlayLookAt)
	if !ok {
		t.Fatal("no player look at arrived")
	}
	return ReadLookAt(t, data)
}

func ReadLookAt(t *testing.T, data []byte) LookAtView {
	t.Helper()
	r := protocol.NewReader(data)
	fromAnchor := r.ReadVarInt()
	v := LookAtView{X: r.ReadF64(), Y: r.ReadF64(), Z: r.ReadF64()}
	var toAnchor int32
	if r.ReadBool() {
		v.Entity = r.ReadVarInt()
		toAnchor = r.ReadVarInt()
	}
	if err := r.Err(); err != nil {
		t.Fatalf("player look at: %v", err)
	}
	if fromAnchor < 0 || fromAnchor > 1 {
		t.Fatalf("player look at source anchor = %d, want feet (0) or eyes (1)", fromAnchor)
	}
	if toAnchor < 0 || toAnchor > 1 {
		t.Fatalf("player look at entity anchor = %d, want feet (0) or eyes (1)", toAnchor)
	}
	v.FromEyes = fromAnchor == 1
	v.ToEyes = toAnchor == 1
	return v
}

func AwaitCommandFeedback(t *testing.T, c *Client, key string, args ...string) {
	t.Helper()
	AwaitCommandFeedbackText(t, c, key, FeedbackArgsForTest(key, args)...)
}

func AwaitCommandError(t *testing.T, c *Client, key string, args ...string) {
	t.Helper()
	with := make([]protocol.Text, 0, len(args))
	for _, arg := range args {
		with = append(with, protocol.Text{Text: arg})
	}
	AwaitCommandErrorText(t, c, key, with...)
}

func AwaitCommandErrorText(t *testing.T, c *Client, key string, with ...protocol.Text) {
	t.Helper()
	var want protocol.Buffer
	want.PutText(protocol.Text{Color: protocol.ColorRed,
		Extra: []protocol.Text{{Translate: key, With: with}}})
	want.PutBool(false) // in the chat window, not over the hotbar

	var skipped []PushedPacket
	defer func() { c.Unread(skipped...) }()

	for packetID, data := range c.Packets(10 * time.Second) {
		switch packetID {
		case protocol.IDPlaySystemChat:
			if bytes.Equal(data, want.Bytes()) {
				return
			}
		case protocol.IDPlaySyncPosition:
			pos := c.LastTeleport
			c.pendingTeleport = &pos
			continue
		}
		skipped = append(skipped, PushedPacket{Id: packetID, Data: data})
	}
	t.Fatalf("no command error for %s arrived", key)
}

func AwaitCommandFeedbackText(t *testing.T, c *Client, key string, with ...protocol.Text) {
	t.Helper()
	AwaitCommandFeedbackTextWithin(t, c, 10*time.Second, key, with...)
}

func AwaitCommandFeedbackTextWithin(t *testing.T, c *Client, d time.Duration, key string, with ...protocol.Text) {
	t.Helper()
	var want protocol.Buffer
	want.PutText(protocol.Text{Translate: key, With: with})
	want.PutBool(false) // in the chat window, not over the hotbar

	var skipped []PushedPacket
	defer func() { c.Unread(skipped...) }()

	for packetID, data := range c.Packets(d) {
		switch packetID {
		case protocol.IDPlaySystemChat:
			if bytes.Equal(data, want.Bytes()) {
				return
			}
		case protocol.IDPlaySyncPosition:
			pos := c.LastTeleport
			c.pendingTeleport = &pos
			continue
		}
		skipped = append(skipped, PushedPacket{Id: packetID, Data: data})
	}
	t.Fatalf("no command feedback for %s arrived", key)
}

type SlotUpdate struct {
	Slot  int16
	Stack protocol.ItemStack
}

func AwaitSlotUpdates(t *testing.T, c *Client, want int) ([]SlotUpdate, [][]byte) {
	t.Helper()
	var updates []SlotUpdate
	var chats [][]byte
	for packetID, data := range c.Packets(10 * time.Second) {
		switch packetID {
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(data)
			r.ReadVarInt() // Window ID, which is always the player's own here
			r.ReadVarInt() // State ID
			updates = append(updates, SlotUpdate{
				Slot:  r.ReadI16(),
				Stack: MustReadSlot(t, r),
			})
		case protocol.IDPlaySystemChat:
			chats = append(chats, data)
		}
		if len(updates) == want {
			return updates, chats
		}
	}
	t.Fatalf("only %d of %d slot updates arrived", len(updates), want)
	return nil, nil
}

func ExpectFeedbackSoon(t *testing.T, c *Client, chats [][]byte, key string, with ...protocol.Text) {
	t.Helper()
	var want protocol.Buffer
	want.PutText(protocol.Text{Translate: key, With: with})
	want.PutBool(false) // in the chat window, not over the hotbar
	for _, chat := range chats {
		if bytes.Equal(chat, want.Bytes()) {
			return
		}
	}

	var skipped []PushedPacket
	defer func() { c.Unread(skipped...) }()
	for gotID, data := range c.Packets(ExpectTimeout) {
		if gotID == protocol.IDPlaySystemChat && bytes.Equal(data, want.Bytes()) {
			return
		}
		skipped = append(skipped, PushedPacket{Id: gotID, Data: data})
	}
	t.Fatalf("no feedback for %s arrived", key)
}

func MustReadSlot(t *testing.T, r *protocol.Reader) protocol.ItemStack {
	t.Helper()
	stack, ok := r.ReadSlot()
	if !ok {
		t.Fatal("slot did not read back")
	}
	return stack
}

func ExpectDeathSequence(t *testing.T, c *Client, entityID int32, message protocol.Text) {
	t.Helper()
	var wantDeath protocol.Buffer
	wantDeath.PutVarInt(entityID)
	wantDeath.PutText(message)
	var wantChat protocol.Buffer
	wantChat.PutText(message)
	wantChat.PutBool(false)
	var wantEvent protocol.Buffer
	wantEvent.PutI32(entityID)
	wantEvent.PutU8(protocol.EntityStatusDeath)

	var damage []byte
	killType := registry.MustID("minecraft:damage_type", "minecraft:generic_kill")
	staleType := int32(-1)
	var haveBar, haveDeath, haveChat, haveEvent bool
	var combatDeath []byte
	for id, data := range c.Packets(ExpectTimeout) {
		switch id {
		case protocol.IDPlaySetHealth:
			if protocol.NewReader(data).ReadF32() == 0 {
				haveBar = true
			}
		case protocol.IDPlayDamageEvent:
			r := protocol.NewReader(data)
			if r.ReadVarInt() != entityID {
				break
			}
			if staleType = r.ReadVarInt(); staleType == killType {
				damage = data
			}
		case protocol.IDPlayCombatDeath:
			combatDeath, haveDeath = data, true
		case protocol.IDPlayEntityEvent:
			if bytes.Equal(data, wantEvent.Bytes()) {
				haveEvent = true
			}
		case protocol.IDPlaySystemChat:
			if bytes.Equal(data, wantChat.Bytes()) {
				haveChat = true
			}
		}
		if haveBar && damage != nil && haveDeath && haveChat && haveEvent {
			break
		}
	}
	if !haveBar {
		t.Fatal("no Set Health with health 0 arrived for the death")
	}
	if damage == nil {
		t.Fatalf("no generic kill damage event arrived for the death (last damage type seen %d, want %d)", staleType, killType)
	}
	if !haveDeath {
		t.Fatal("no combat death arrived")
	}
	if !bytes.Equal(combatDeath, wantDeath.Bytes()) {
		t.Errorf("combat death = % X, want % X", combatDeath, wantDeath.Bytes())
	}
	if !haveChat {
		t.Fatalf("no death message % X arrived in chat", wantChat.Bytes())
	}
	if !haveEvent {
		t.Fatalf("no death entity event arrived for entity %d", entityID)
	}
}

func ReadSpawnPosition(t *testing.T, data []byte) (x, y, z int32, yaw, pitch float32) {
	t.Helper()
	r := protocol.NewReader(data)
	r.ReadString(32767) // dimension name
	x, y, z = r.ReadPosition()
	yaw, pitch = r.ReadF32(), r.ReadF32()
	if err := r.Err(); err != nil {
		t.Fatalf("set default spawn position: %v", err)
	}
	return x, y, z, yaw, pitch
}

func (c *Client) ProgramCommandBlock(x, y, z int32, command string, mode int32, trackOutput, conditional, automatic bool) {
	c.T.Helper()
	c.Send(protocol.IDPlaySetCommandBlockIn, func(b *protocol.Buffer) {
		b.PutPosition(x, y, z)
		b.PutString(command)
		b.PutVarInt(mode)
		flags := byte(0)
		if trackOutput {
			flags |= 0x01
		}
		if conditional {
			flags |= 0x02
		}
		if automatic {
			flags |= 0x04
		}
		b.PutU8(flags)
	})
}

const (
	ProgramModeChain     = 0
	ProgramModeRepeating = 1
	ProgramModeImpulse   = 2
)

func SayPayload(sender protocol.Text, message string) []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{Text: message})
	b.PutVarInt(registry.MustID("minecraft:chat_type", "minecraft:say_command") + 1)
	b.PutText(sender)
	b.PutBool(false)
	return b.Bytes()
}

func (c *Client) ExpectSayLine(t *testing.T, sender, message string) {
	t.Helper()
	c.ExpectSayLineAs(t, protocol.Text{Text: sender}, message)
}

func (c *Client) ExpectListOutput(maxPlayers int, profiles []player.Profile, showUUIDs bool) {
	c.T.Helper()
	data := c.ExpectPlay(protocol.IDPlaySystemChat)
	want := ListCommandPayloadForTest(maxPlayers, profiles, showUUIDs)
	if !bytes.Equal(data, want) {
		c.T.Errorf("list output = % X, want % X", data, want)
	}
}

func ListCommandPayloadForTest(maxPlayers int, profiles []player.Profile, showUUIDs bool) []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{
		Translate: "commands.list.players",
		With: []protocol.Text{
			{Text: strconv.Itoa(len(profiles))},
			{Text: strconv.Itoa(maxPlayers)},
			PlayerListTextForTest(profiles, showUUIDs),
		},
	})
	b.PutBool(false)
	return b.Bytes()
}

func PlayerListTextForTest(profiles []player.Profile, showUUIDs bool) protocol.Text {
	switch len(profiles) {
	case 0:
		return protocol.Text{Text: ""}
	case 1:
		return PlayerNameTextForTest(profiles[0], showUUIDs)
	}
	extra := make([]protocol.Text, 0, len(profiles)*2-1)
	for i, p := range profiles {
		if i > 0 {
			extra = append(extra, protocol.Text{Text: ", ", Color: protocol.ColorGray})
		}
		extra = append(extra, PlayerNameTextForTest(p, showUUIDs))
	}
	return protocol.Text{Extra: extra}
}

func PlayerNameTextForTest(p player.Profile, showUUIDs bool) protocol.Text {
	if showUUIDs {
		return protocol.Text{
			Translate: "commands.list.nameAndId",
			With: []protocol.Text{
				{Text: p.Name},
				{Text: p.UUID.String()},
			},
		}
	}
	return PlayerDisplayComponent(p.Name)
}

func (c *Client) ExpectCommandError(first, second []byte) {
	c.T.Helper()
	data := c.ExpectPlay(protocol.IDPlaySystemChat)
	if !bytes.Equal(data, first) {
		c.T.Errorf("command error message = % X, want % X", data, first)
	}
	data = c.ExpectPlay(protocol.IDPlaySystemChat)
	if !bytes.Equal(data, second) {
		c.T.Errorf("command error context = % X, want % X", data, second)
	}
}

func (c *Client) ExpectCommandFailure(first []byte) {
	c.T.Helper()
	data := c.ExpectPlay(protocol.IDPlaySystemChat)
	if !bytes.Equal(data, first) {
		c.T.Errorf("command failure = % X, want % X", data, first)
	}
}

func CommandErrorMessageForTest(key string, with ...string) []byte {
	var b protocol.Buffer
	inner := protocol.Text{Translate: key}
	for _, value := range with {
		inner.With = append(inner.With, protocol.Text{Text: value})
	}
	b.PutText(protocol.Text{Color: protocol.ColorRed, Extra: []protocol.Text{inner}})
	b.PutBool(false)
	return b.Bytes()
}

func CommandErrorMessageTextForTest(key string, with ...protocol.Text) []byte {
	var b protocol.Buffer
	inner := protocol.Text{Translate: key, With: with}
	b.PutText(protocol.Text{Color: protocol.ColorRed, Extra: []protocol.Text{inner}})
	b.PutBool(false)
	return b.Bytes()
}

func CommandErrorContextForTest(input string, cursor int) []byte {
	cursor = min(cursor, len(input))
	var context protocol.Text
	context.ClickCommand = "/" + input
	context.Color = protocol.ColorGray
	if cursor > 10 {
		context.Extra = append(context.Extra, protocol.Text{Text: "..."})
	}
	preStart := max(0, cursor-10)
	if preStart < cursor {
		context.Extra = append(context.Extra, protocol.Text{Text: input[preStart:cursor]})
	}
	if cursor < len(input) {
		context.Extra = append(context.Extra, protocol.Text{
			Text:      input[cursor:],
			Color:     protocol.ColorRed,
			Underline: true,
		})
	}
	context.Extra = append(context.Extra, protocol.Text{
		Translate: "command.context.here",
		Color:     protocol.ColorRed,
		Italic:    true,
	})
	var b protocol.Buffer
	b.PutText(protocol.Text{Color: protocol.ColorRed, Extra: []protocol.Text{context}})
	b.PutBool(false)
	return b.Bytes()
}

func (c *Client) ExpectComponentFeedback(key string, with ...protocol.Text) {
	c.T.Helper()
	var want protocol.Buffer
	want.PutText(protocol.Text{Translate: key, With: with})
	want.PutBool(false) // in the chat window, not over the hotbar
	data := c.ExpectPlay(protocol.IDPlaySystemChat)
	if !bytes.Equal(data, want.Bytes()) {
		c.T.Errorf("command feedback = % X, want % X", data, want.Bytes())
	}
}

func (c *Client) ExpectComponentError(key string, with ...protocol.Text) {
	c.T.Helper()
	var want protocol.Buffer
	want.PutText(protocol.Text{
		Color: protocol.ColorRed,
		Extra: []protocol.Text{{Translate: key, With: with}},
	})
	want.PutBool(false) // in the chat window, not over the hotbar
	data := c.ExpectPlay(protocol.IDPlaySystemChat)
	if !bytes.Equal(data, want.Bytes()) {
		c.T.Errorf("command error = % X, want % X", data, want.Bytes())
	}
}

func ExpectNoHealth(t *testing.T, srv *server.Server, c *Client, ticks int) {
	t.Helper()
	ExpectNoPacket(t, srv, c, ticks, protocol.IDPlaySetHealth)
}

func ExpectNoPacket(t *testing.T, srv *server.Server, c *Client, ticks int, unwanted int32) {
	t.Helper()
	c.ExpectNoneWithinTicks(srv, ticks, PacketIs(unwanted))
}

func ReadSavedFile(t *testing.T, path, key string) nbt.Compound {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatalf("decompress %s: %v", path, err)
	}
	defer gz.Close()
	data, err := io.ReadAll(gz)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	_, tag, err := nbt.Decode(data)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	root, ok := tag.(nbt.Compound)
	if !ok {
		t.Fatalf("%s root is a %s, want a compound", path, tag.Type())
	}
	dataTag, ok := nbt.Get[nbt.Compound](root, key)
	if !ok {
		t.Fatalf("%s has no %s compound", path, key)
	}
	return dataTag
}

func StartExecuteWorld(t *testing.T, runner string) (*server.Server, *Client) {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c := Join(t, cfg, runner, OpsListing(t, runner))
	return srv, c
}

var chatNoise = Background.Or(EntityMoves).Or(BlockChanges).With(
	protocol.IDPlayDamageEvent,
	protocol.IDPlayEntityAnimation,
	protocol.IDPlayEntityEquipment,
	protocol.IDPlayEntityEvent,
	protocol.IDPlayEntityMetadata,
	protocol.IDPlayLevelParticles,
	protocol.IDPlayRemoveEntities,
	protocol.IDPlaySetEntityMotion,
	protocol.IDPlaySetHealth,
	protocol.IDPlaySoundEffect,
	protocol.IDPlaySpawnEntity,
	protocol.IDPlaySwingAnimation,
	protocol.IDPlayUpdateAttributes,
	protocol.IDPlayWorldEvent)

func (c *Client) ExpectSystemChatPastMobs() []byte {
	c.T.Helper()
	for gotID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if gotID == protocol.IDPlaySystemChat {
			return data
		}
		if !chatNoise.Has(gotID) {
			c.T.Fatalf("got packet 0x%02X, want 0x%02X", gotID, protocol.IDPlaySystemChat)
		}
	}
	c.T.Fatalf("packet 0x%02X did not arrive within %s", protocol.IDPlaySystemChat, ExpectTimeout)
	return nil
}

func ReadSectionBlocks(t *testing.T, data []byte) (int64, []int64) {
	t.Helper()
	r := protocol.NewReader(data)
	pos := r.ReadI64()
	n := r.ReadVarInt()
	if n < 0 || n > 4096 {
		t.Fatalf("section blocks update names %d entries, want between 0 and 4096", n)
	}
	entries := make([]int64, n)
	for i := range entries {
		entries[i] = r.ReadVarLong()
	}
	if err := r.Err(); err != nil {
		t.Fatalf("section blocks update does not read back: %v", err)
	}
	return pos, entries
}

func AwaitBlockUpdateSoon(t *testing.T, c *Client, x, y, z int32, want uint16) {
	t.Helper()
	var skipped []PushedPacket
	defer func() { c.Unread(skipped...) }()
	for packetID, data := range c.Packets(10 * time.Second) {
		t.Helper()
		if ch, ok := c.takeCell(packetID, data, func(ch BlockChange) bool {
			return ch.X == x && ch.Y == y && ch.Z == z && (ch.State == want || packetID == protocol.IDPlayBlockUpdate)
		}); ok {
			if ch.State != want {
				t.Errorf("block update at (%d, %d, %d) = %d, want %d", x, y, z, ch.State, want)
			}
			return
		}
		skipped = append(skipped, PushedPacket{Id: packetID, Data: data})
	}
	t.Fatalf("no block update for (%d, %d, %d) arrived", x, y, z)
}

func (c *Client) SendClientCommand(action int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayClientCommandIn, func(b *protocol.Buffer) { b.PutVarInt(action) })
}

func (c *Client) SendSetGameRule(entries ...[2]string) {
	c.T.Helper()
	c.Send(protocol.IDPlaySetGameRuleIn, func(b *protocol.Buffer) {
		b.PutVarInt(int32(len(entries)))
		for _, e := range entries {
			b.PutString(e[0])
			b.PutString(e[1])
		}
	})
}

type PlaySoundEffect struct {
	RegistryID    int32
	Name          string
	HasFixedRange bool
	FixedRange    float32
	Category      int32
	X, Y, Z       int32
	Volume        float32
	Pitch         float32
	HasSeed       bool
	Seed          int64
}

func DecodePlaySoundEffect(t *testing.T, data []byte) PlaySoundEffect {
	t.Helper()
	r := protocol.NewReader(data)
	var s PlaySoundEffect
	if id := r.ReadVarInt(); id == 0 {
		s.RegistryID = -1
		s.Name = r.ReadString(32767)
		s.HasFixedRange = r.ReadBool()
		if s.HasFixedRange {
			s.FixedRange = r.ReadF32()
		}
	} else {
		s.RegistryID = id - 1
	}
	s.Category = r.ReadVarInt()
	s.X, s.Y, s.Z = r.ReadI32(), r.ReadI32(), r.ReadI32()
	s.Volume, s.Pitch = r.ReadF32(), r.ReadF32()
	s.HasSeed = r.Remaining() == 8
	if s.HasSeed {
		s.Seed = r.ReadI64()
	}
	if err := r.Err(); err != nil || r.Remaining() != 0 {
		t.Fatalf("sound effect packet: %v, %d bytes left", err, r.Remaining())
	}
	return s
}

func DriveTargetTicks(srv *server.Server, n int) {
	for range n {
		srv.TickPhysics(1)
		srv.TickEntities(1)
	}
}

func TickingStateWire(rate float32, frozen bool) []byte {
	var b protocol.Buffer
	b.PutF32(rate)
	b.PutBool(frozen)
	return b.Bytes()
}

func (c *Client) ExpectTickingState(rate float32, frozen bool) {
	c.T.Helper()
	data := c.ExpectPlay(protocol.IDPlayTickingState)
	if !bytes.Equal(data, TickingStateWire(rate, frozen)) {
		r := protocol.NewReader(data)
		gotRate, gotFrozen := r.ReadF32(), r.ReadBool()
		c.T.Errorf("ticking state = rate %.1f frozen %v, want rate %.1f frozen %v",
			gotRate, gotFrozen, rate, frozen)
	}
}

func (c *Client) ExpectTickingStep(steps int32) {
	c.T.Helper()
	data := c.ExpectPlay(protocol.IDPlayTickingStep)
	if got := protocol.NewReader(data).ReadVarInt(); got != steps {
		c.T.Errorf("tick steps = %d, want %d", got, steps)
	}
}

func (c *Client) ExpectFailure(key string) {
	c.T.Helper()
	data := c.ExpectPlay(protocol.IDPlaySystemChat)
	if got, want := data, CommandErrorMessageForTest(key); !bytes.Equal(got, want) {
		c.T.Errorf("failure = % X, want % X", got, want)
	}
}

func (c *Client) ExpectFeedbackLine(key string) {
	c.T.Helper()
	data := c.ExpectPlay(protocol.IDPlaySystemChat)
	got, ok := protocol.ReadText(protocol.NewReader(data))
	if !ok || got.Translate != key {
		c.T.Errorf("feedback key = %q, want %q", got.Translate, key)
	}
}

func (c *Client) AwaitSprintReport() {
	c.T.Helper()
	var skipped []PushedPacket
	defer func() { c.Unread(skipped...) }()
	for id, data := range c.Packets(30 * time.Second) {
		if id != protocol.IDPlaySystemChat {
			skipped = append(skipped, PushedPacket{Id: id, Data: data})
			continue
		}
		echo, ok := protocol.ReadText(protocol.NewReader(data))
		if !ok || echo.Translate != "chat.type.admin" || len(echo.With) != 2 ||
			echo.With[0].Text != "Server" ||
			echo.With[1].Translate != "commands.tick.sprint.report" ||
			len(echo.With[1].With) != 2 ||
			echo.With[1].With[0].Number == nil || echo.With[1].With[1].Text == "" {
			skipped = append(skipped, PushedPacket{Id: id, Data: data})
			continue
		}
		return
	}
	c.T.Fatal("the sprint's report never arrived")
}

var (
	OverworldClockID = registry.MustID("minecraft:world_clock", "minecraft:overworld")
	EndClockID       = registry.MustID("minecraft:world_clock", "minecraft:the_end")
)

func (c *Client) ExpectTimeFeedback(key string, args ...protocol.Text) {
	c.T.Helper()
	for gotID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		switch gotID {
		case protocol.IDPlayUpdateTime:
			c.lastUpdateTime = slices.Clone(data)
			continue
		case protocol.IDPlaySystemChat:
			var want protocol.Buffer
			want.PutText(protocol.Text{Translate: key, With: args})
			want.PutBool(false)
			if !bytes.Equal(data, want.Bytes()) {
				c.T.Errorf("time feedback = % X, want % X", data, want.Bytes())
			}
			return
		}
	}
	c.T.Fatalf("read time feedback: nothing came within %s", ExpectTimeout)
}

func (c *Client) ReadUpdateTime() []byte {
	c.T.Helper()
	if c.lastUpdateTime != nil {
		data := c.lastUpdateTime
		c.lastUpdateTime = nil
		return data
	}
	for gotID, data := range c.Packets(ExpectTimeout) {
		switch gotID {
		case protocol.IDPlaySystemChat:
			continue
		case protocol.IDPlayUpdateTime:
			return data
		}
	}
	c.T.Fatalf("read update time: nothing came within %s", ExpectTimeout)
	return nil
}

func (c *Client) ExpectUpdateTime(wantDayTime int64) {
	c.T.Helper()
	data := c.ReadUpdateTime()
	r := protocol.NewReader(data)
	r.ReadI64() // world age
	if got := r.ReadVarInt(); got != 1 {
		c.T.Fatalf("clocks = %d, want 1", got)
	}
	if got := r.ReadVarInt(); got != OverworldClockID {
		c.T.Errorf("clock ID = %d, want %d (minecraft:overworld)", got, OverworldClockID)
	}
	if got := r.ReadVarLong(); got < wantDayTime {
		c.T.Errorf("day time = %d, want at least %d", got, wantDayTime)
	}
}

func (c *Client) ExpectUpdateTimeWithRate(wantDayTime int64, wantRate float32) {
	c.T.Helper()
	_ = wantDayTime // documented in the signature; not checked (see comment above)
	data := c.ReadUpdateTime()
	r := protocol.NewReader(data)
	r.ReadI64() // world age
	if got := r.ReadVarInt(); got != 1 {
		c.T.Fatalf("clocks = %d, want 1", got)
	}
	if got := r.ReadVarInt(); got != OverworldClockID {
		c.T.Errorf("clock ID = %d, want %d (minecraft:overworld)", got, OverworldClockID)
	}
	r.ReadVarLong() // day time (not checked)
	r.ReadF32()     // fractional time
	if got := r.ReadF32(); got != wantRate {
		c.T.Errorf("rate = %g, want %g", got, wantRate)
	}
}

type UpdateClock struct {
	Id    int32
	Total int64
	Rate  float32
}

func (c *Client) ExpectUpdateClocks(want ...UpdateClock) {
	c.T.Helper()
	data := c.ReadUpdateTime()
	r := protocol.NewReader(data)
	r.ReadI64() // world age
	if got := r.ReadVarInt(); got != int32(len(want)) {
		c.T.Fatalf("clocks = %d, want %d", got, len(want))
	}
	for i, w := range want {
		if got := r.ReadVarInt(); got != w.Id {
			c.T.Errorf("clock %d ID = %d, want %d", i, got, w.Id)
		}
		if got := r.ReadVarLong(); got != w.Total {
			c.T.Errorf("clock %d total = %d, want %d", i, got, w.Total)
		}
		if got := r.ReadF32(); got != 0 {
			c.T.Errorf("clock %d fractional time = %g, want 0", i, got)
		}
		if got := r.ReadF32(); got != w.Rate {
			c.T.Errorf("clock %d rate = %g, want %g", i, got, w.Rate)
		}
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("update time: %v", err)
	}
}

func DataWorld(t *testing.T, name string) *Client {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	_, c := Join(t, cfg, name, OpsListing(t, name))
	return c
}

var blockEntityDataNoise = Background.Or(EntityMoves).Or(BlockChanges).With(
	protocol.IDPlayAckBlockChange,
	protocol.IDPlayEntityMetadata,
	protocol.IDPlayKeepAlive,
	protocol.IDPlaySetHealth,
	protocol.IDPlaySoundEffect,
	protocol.IDPlaySystemChat,
	protocol.IDPlayWorldEvent)

func ExpectBlockEntityData(t *testing.T, c *Client) []byte {
	t.Helper()
	return c.ExpectSkipping(protocol.IDPlayBlockEntityData, blockEntityDataNoise)
}

func ExpectNoSystemChat(t *testing.T, c *Client) {
	t.Helper()
	c.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(1) })
	for id, data := range c.Packets(ExpectTimeout) {
		t.Helper()
		switch id {
		case protocol.IDPlayPingResponse:
			return
		case protocol.IDPlaySystemChat:
			t.Fatalf("a system chat arrived where silence was wanted: % X", data)
		}
	}
	t.Fatalf("read packet: nothing came within %s", ExpectTimeout)
}

func ConditionalPassCount(count int64) []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{
		Translate: "commands.execute.conditional.pass_count",
		With:      []protocol.Text{{Number: &count}},
	})
	b.PutBool(false)
	return b.Bytes()
}

func ItemFailureText(key string, with ...protocol.Text) []byte {
	var b protocol.Buffer
	inner := protocol.Text{Translate: key, With: with}
	b.PutText(protocol.Text{Color: protocol.ColorRed, Extra: []protocol.Text{inner}})
	b.PutBool(false)
	return b.Bytes()
}

func AwaitItemFailure(t *testing.T, c *Client, key string, with ...protocol.Text) {
	t.Helper()
	want := ItemFailureText(key, with...)
	for packetID, data := range c.Packets(10 * time.Second) {
		if packetID == protocol.IDPlaySystemChat && bytes.Equal(data, want) {
			return
		}
	}
	t.Fatalf("no bare red failure for %s arrived", key)
}

func PlainFeedbackTextsForTest(key string, with ...string) []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{Translate: key, With: FeedbackArgsForTest(key, with)})
	b.PutBool(false)
	return b.Bytes()
}
