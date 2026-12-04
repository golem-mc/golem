package server

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/chatsecurity"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const maxChatLength = 256

const (
	joinedMessage        = "multiplayer.player.joined"
	joinedRenamedMessage = "multiplayer.player.joined.renamed"
	leftMessage          = "multiplayer.player.left"
)

const chatType = "minecraft:chat"

func (c *client) announce(key string) {
	c.srv.broadcast(protocol.IDPlaySystemChat, announcementPayload(key, c.DisplayName()))
}

func announcementPayload(key string, name protocol.Text, extra ...string) []byte {
	return systemChatPayload(announcementComponent(key, name, extra...), false)
}

func announcementComponent(key string, name protocol.Text, extra ...string) protocol.Text {
	with := []protocol.Text{name}
	for _, e := range extra {
		with = append(with, protocol.Text{Text: e})
	}
	return protocol.Text{Translate: key, With: with, Color: protocol.ColorYellow}
}

func announcementText(key, name string, extra ...string) string {
	with := []protocol.Text{{Text: name}}
	for _, e := range extra {
		with = append(with, protocol.Text{Text: e})
	}
	return systemChatLogPrefix + protocol.Text{Translate: key, With: with}.Plain()
}

const systemChatLogPrefix = "System chat: "

func (s *Server) broadcastSystemMessage(text protocol.Text) {
	s.broadcast(protocol.IDPlaySystemChat, systemChatPayload(text, false))
	slog.Info(systemChatLogPrefix+text.Plain(), protocol.LogComponentKey, text)
}

var chatDecorations = map[string]string{
	chatType:                              "chat.type.text",
	"minecraft:say_command":               "chat.type.announcement",
	"minecraft:emote_command":             "chat.type.emote",
	"minecraft:msg_command_incoming":      "commands.message.display.incoming",
	"minecraft:msg_command_outgoing":      "commands.message.display.outgoing",
	"minecraft:team_msg_command_incoming": "chat.type.team.text",
	"minecraft:team_msg_command_outgoing": "chat.type.team.sent",
}

const chatDisabledOptions = "chat.disabled.options"

const chatValidationFailed = "multiplayer.disconnect.chat_validation_failed"

func (s *Server) chatRecipients() []*client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	recipients := make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		if c.acceptsChatMessages() {
			recipients = append(recipients, c)
		}
	}
	return recipients
}

func (s *Server) broadcastChatMessage(chatType string, sender, message protocol.Text) {
	if s.pluginSay(chatType, sender, message, nil, s.plugins.Enqueue) {
		return
	}
	s.relayChatMessage(chatType, sender, message)
}

func (s *Server) relayChatMessage(chatType string, sender, message protocol.Text) {
	s.logChatMessage(chatType, sender, message, false)
	payload := disguisedChatPayload(chatType, sender, message, nil)
	for _, c := range s.chatRecipients() {
		if s.Config.PreventChatReports {
			c.sendConvertedChat(chatType, sender, message, nil)
			continue
		}
		c.send(protocol.IDPlayDisguisedChat, payload)
	}
}

func (s *Server) broadcastPlayerChat(sender *client, message chatsecurity.Message) {
	name := sender.DisplayName()
	s.logChatMessage(chatType, name, protocol.Text{Text: message.Body().Content()}, message.Signature() != nil)
	if message.ExpiredServer(time.Now()) {
		sender.log.Warn("Received expired chat message", "message", message.Body().Content())
	}
	for _, c := range s.chatRecipients() {
		c.sendVerifiedChat(chatType, name, message, protocol.Text{Text: message.Body().Content()}, nil)
	}
}

func (s *Server) broadcastCommandChat(kind string, sender protocol.Text, message *chatsecurity.Message, resolved protocol.Text, enqueue func(func())) {
	if s.pluginSay(kind, sender, resolved, message, enqueue) {
		return
	}
	s.relayCommandChat(kind, sender, message, resolved)
}

func (s *Server) relayCommandChat(kind string, sender protocol.Text, message *chatsecurity.Message, resolved protocol.Text) {
	if message == nil {
		s.relayChatMessage(kind, sender, resolved)
		return
	}
	s.chatOrderMu.Lock()
	defer s.chatOrderMu.Unlock()
	s.logChatMessage(kind, sender, resolved, message.Signature() != nil)
	if message.ExpiredServer(time.Now()) {
		slog.Warn("Received expired chat message", "message", message.Body().Content())
	}
	for _, c := range s.chatRecipients() {
		c.sendVerifiedChat(kind, sender, *message, resolved, nil)
	}
}

func (c *client) sendPlayerChat(chatType string, sender protocol.Text, senderID uuid.UUID, body string, timestamp, salt int64, resolved protocol.Text, target *protocol.Text) {
	// Hold chatOrderMu across index assignment and queueing.
	c.srv.chatOrderMu.Lock()
	defer c.srv.chatOrderMu.Unlock()
	if !c.chatReady || c.kicked.Load() {
		return
	}
	c.chatMu.Lock()
	defer c.chatMu.Unlock()
	globalIndex := c.nextChatIndex
	c.nextChatIndex++
	c.sendImmediateOutbound(outbound{
		id:   protocol.IDPlayPlayerChat,
		data: playerChatPayload(globalIndex, sender, senderID, chatType, body, timestamp, salt, resolved, target),
		raw:  true,
	})
}

func playerChatPayload(globalIndex int32, sender protocol.Text, senderID uuid.UUID, chatType string, body string, timestamp, salt int64, resolved protocol.Text, target *protocol.Text) []byte {
	return chatMessagePayload(globalIndex, sender, senderID, chatType, 0, nil, chatsecurity.NewBody(body, timestamp, salt, nil), resolved, target)
}

func chatMessagePayload(globalIndex int32, sender protocol.Text, senderID uuid.UUID, chatType string, index int32, signature *chatsecurity.Signature, body chatsecurity.Body, resolved protocol.Text, target *protocol.Text) []byte {
	var b protocol.Buffer
	b.PutVarInt(globalIndex)
	b.PutUUID(senderID)
	b.PutVarInt(index)
	b.PutBool(signature != nil)
	if signature != nil {
		b.PutRaw(signature[:])
	}
	b.PutString(body.Content())
	b.PutI64(body.Timestamp())
	b.PutI64(body.Salt())
	lastSeen := body.LastSeen()
	b.PutVarInt(int32(len(lastSeen)))
	for _, seen := range lastSeen {
		b.PutVarInt(0) // MessageSignature.Packed: inline signature
		b.PutRaw(seen[:])
	}
	if resolved.Plain() != body.Content() {
		b.PutBool(true)
		b.PutText(resolved)
	} else {
		b.PutBool(false)
	}
	b.PutVarInt(0) // filter mask: pass through
	b.PutVarInt(registry.MustID("minecraft:chat_type", chatType) + 1)
	b.PutText(sender)
	if target == nil {
		b.PutBool(false)
	} else {
		b.PutBool(true)
		b.PutText(*target)
	}
	return b.Bytes()
}

func (c *client) acceptsChatMessages() bool {
	return c.chatMode.Load() == protocol.ChatModeFull
}

func (s *Server) logChatMessage(chatType string, sender, message protocol.Text, secure bool) {
	decorated := protocol.Text{
		Translate: chatDecorations[chatType],
		With:      []protocol.Text{sender, message},
	}
	line := decorated
	if !secure {
		line = protocol.Text{Text: "[Not Secure] ", Extra: []protocol.Text{decorated}}
	}
	slog.Info(line.Plain(), protocol.LogComponentKey, line)
}

func (c *client) readChatUpdate(r *protocol.Reader) ([]chatsecurity.Signature, bool) {
	offset := r.ReadVarInt()
	bits := uint32(r.ReadU8()) | uint32(r.ReadU8())<<8 | uint32(r.ReadU8())<<16
	checksum := r.ReadU8()
	if r.Err() != nil {
		return nil, true
	}
	c.chatMu.Lock()
	defer c.chatMu.Unlock()
	seen, err := c.chatAcks.ApplyUpdate(int(offset), bits, checksum)
	return seen, err == nil
}

// The caller holds chatOrderMu.
func (c *client) sendVerifiedChat(kind string, sender protocol.Text, message chatsecurity.Message, resolved protocol.Text, target *protocol.Text) {
	if !c.chatReady || c.kicked.Load() {
		return
	}
	if c.srv.Config.PreventChatReports {
		c.sendConvertedChat(kind, sender, resolved, target)
		return
	}
	c.chatMu.Lock()
	defer c.chatMu.Unlock()
	if !c.sendImmediateOutbound(outbound{
		id:   protocol.IDPlayPlayerChat,
		data: chatMessagePayload(c.nextChatIndex, sender, message.Sender(), kind, message.Index(), message.Signature(), message.Body(), resolved, target),
		raw:  true,
	}) {
		return
	}
	c.nextChatIndex++
	if signature := message.Signature(); signature != nil {
		if err := c.chatAcks.AddPending(*signature); err != nil {
			c.kicked.Store(true)
			c.disconnectAfterDrain(protocol.Text{Translate: "multiplayer.disconnect.too_many_pending_chats"})
		}
	}
}

func (c *client) sendConvertedChat(kind string, sender, message protocol.Text, target *protocol.Text) {
	text := protocol.Text{Translate: chatDecorations[kind], With: []protocol.Text{sender, message}}
	switch kind {
	case "minecraft:msg_command_incoming", "minecraft:msg_command_outgoing":
		text.Color, text.Italic = protocol.ColorGray, true
		if kind == "minecraft:msg_command_outgoing" && target != nil {
			text.With[0] = *target
		}
	case "minecraft:team_msg_command_incoming", "minecraft:team_msg_command_outgoing":
		name := protocol.Text{}
		if target != nil {
			name = *target
		}
		text.With = []protocol.Text{name, sender, message}
	}
	if c.sendOutboundIn(nil, outbound{id: protocol.IDPlaySystemChat, data: systemChatPayload(text, false), playerChat: true}) {
		c.out.signal()
	}
}

func (c *client) handleChatAck(r *protocol.Reader) error {
	offset := r.ReadVarInt()
	if err := r.Err(); err != nil {
		return c.decodeFailure("chat_ack", err)
	}
	c.chatMu.Lock()
	err := c.chatAcks.ApplyOffset(int(offset))
	c.chatMu.Unlock()
	if err != nil {
		return c.disconnectChatValidation()
	}
	return nil
}

func (c *client) disconnectChatValidation() error {
	return c.disconnect(fmt.Errorf("chat acknowledgement failed validation"),
		protocol.Text{Translate: chatValidationFailed})
}

// chatOrderMu orders verified relays with session publication.
func (c *client) handleChat(r *protocol.Reader) error {
	// Wait for pending relays before an immediate relay.
	if c.srv.plugins == nil || !c.srv.plugins.Has(pluginruntime.PlayerChat) {
		if err := c.awaitChatRelay(); err != nil {
			return err
		}
	}
	message := r.ReadString(maxChatLength)
	if err := r.Err(); err != nil {
		return c.decodeFailure("chat", err)
	}
	timestamp, salt := r.ReadI64(), r.ReadI64()
	var signature *chatsecurity.Signature
	if r.ReadBool() {
		signature = new(chatsecurity.Signature)
		for i := range signature {
			signature[i] = r.ReadU8()
		}
	}
	lastSeen, acknowledges := c.readChatUpdate(r)
	if err := r.Err(); err != nil {
		return c.decodeFailure("chat", err)
	}

	if c.kicked.Load() {
		return nil
	}

	if !acknowledges {
		return c.disconnectChatValidation()
	}
	if shown, reason := checkChat(message); reason != nil {
		return c.disconnect(reason, protocol.Text{Text: shown})
	}
	if c.chatMode.Load() == protocol.ChatModeHidden {
		var b protocol.Buffer
		b.PutText(protocol.Text{Translate: chatDisabledOptions, Color: protocol.ColorRed})
		b.PutBool(false) // in the chat window, not over the hotbar
		c.sendUnfiltered(protocol.IDPlaySystemChat, b.Bytes())
		return nil
	}
	c.srv.chatOrderMu.Lock()
	defer c.srv.chatOrderMu.Unlock()
	if c.chatDecoder == nil {
		c.chatDecoder = chatsecurity.NewDecoder(c.player.UUID, nil, c.srv.Config.EnforcesSecureChat())
	}
	decoded, err := c.chatDecoder.Decode(signature, chatsecurity.NewBody(message, timestamp, salt, lastSeen), time.Now())
	if err != nil {
		var b protocol.Buffer
		b.PutText(protocol.Text{Translate: err.Error(), Color: protocol.ColorRed})
		b.PutBool(false)
		c.send(protocol.IDPlaySystemChat, b.Bytes())
		return nil
	}
	if strings.TrimSpace(message) == "" {
		return nil
	}

	c.log.Debug("chat", "message", message)
	if c.srv.plugins != nil && c.srv.plugins.Has(pluginruntime.PlayerChat) {
		c.enqueueChatRelay(func() { c.srv.pluginChat(c, decoded.Body().Content(), &decoded) })
		return nil
	}
	c.srv.broadcastPlayerChat(c, decoded)
	c.detectChatRateSpam()
	return nil
}

func checkChat(message string) (shown string, reason error) {
	if r, ok := illegalChatCharacter(message); ok {
		return illegalCharactersShown, fmt.Errorf("chat message contains %q, which is not allowed", r)
	}
	return "", nil
}

const illegalCharactersShown = "Illegal characters in chat"

func illegalChatCharacter(s string) (rune, bool) {
	for _, r := range s {
		if r == '§' || r < ' ' || r == 0x7F {
			return r, true
		}
	}
	return 0, false
}

const spamStep = 20

func spamThreshold(seconds int) int { return 20 * seconds }

type spamThrottler struct {
	count int
	last  uint64 // tick count when the counter was last worn down
	set   bool
}

func (t *spamThrottler) wear(tick uint64) {
	if !t.set {
		t.last, t.set = tick, true
		return
	}
	if tick <= t.last {
		return
	}
	t.count -= int(min(tick-t.last, uint64(t.count)))
	t.last = tick
}

func (t *spamThrottler) hit(tick uint64, threshold int) bool {
	t.wear(tick)
	t.count += spamStep
	return threshold > 0 && t.count >= threshold
}

func (t *spamThrottler) allow(tick uint64, limit int) bool {
	t.wear(tick)
	if t.count >= limit {
		return false
	}
	t.count += spamStep
	return true
}

func (c *client) spamTime() time.Time {
	return c.srv.loopClock().Now()
}

func (c *client) spamTick() uint64 { return c.srv.ticksRun.Load() }

func (c *client) detectChatRateSpam() {
	c.detectRateSpam(&c.chatSpam, spamThreshold(c.srv.Config.ChatSpamThresholdSeconds))
}

func (c *client) detectCommandRateSpam() {
	c.detectRateSpam(&c.commandSpam, spamThreshold(c.srv.Config.CommandSpamThresholdSeconds))
}

func (c *client) detectRateSpam(counter *spamThrottler, threshold int) {
	if !counter.hit(c.spamTick(), threshold) || c.srv.ops.listed(c.player.UUID) {
		return
	}
	if !c.kicked.CompareAndSwap(false, true) {
		return
	}
	c.disconnectAfterDrain(protocol.Text{Translate: "disconnect.spam"})
}
