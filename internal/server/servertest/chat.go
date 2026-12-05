package servertest

import (
	"bytes"
	"errors"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type LogBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *LogBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *LogBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func (c *Client) ChatBestEffort(message string) {
	c.T.Helper()
	err := c.WriteChat(message)
	if err == nil || errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET) {
		return
	}
	c.T.Fatalf("write packet 0x%02X: %v", protocol.IDPlayChatMessage, err)
}

func (c *Client) SetChatMode(mode int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayClientInformation, func(b *protocol.Buffer) {
		b.PutString("en_GB")
		b.PutI8(4) // render distance
		b.PutVarInt(mode)
		b.PutBool(true)
		b.PutU8(0x7F)
		b.PutVarInt(1)
		b.PutBool(false)
		b.PutBool(true)
		b.PutVarInt(0)
	})
}

func ExpectDisguisedChat(t *testing.T, c *Client, chatType string, sender any, message, target string) {
	t.Helper()
	ExpectDisguisedChatComponent(t, c, chatType, sender, protocol.Text{Text: message}, target)
}

func ExpectDisguisedChatComponent(t *testing.T, c *Client, chatType string, sender any, message protocol.Text, target string) {
	t.Helper()
	if target == "" {
		ExpectDisguisedChatTo(t, c, chatType, sender, message, nil)
		return
	}
	to := PlayerDisplayComponent(target)
	ExpectDisguisedChatTo(t, c, chatType, sender, message, &to)
}

func ExpectDisguisedChatTo(t *testing.T, c *Client, chatType string, sender any, message protocol.Text, target *protocol.Text) {
	t.Helper()
	var want protocol.Buffer
	want.PutText(message)
	want.PutVarInt(ChatTypeOf(chatType))
	want.PutText(ChatSenderComponent(sender))
	if target == nil {
		want.PutBool(false) // no target, which only a direct or team message has
	} else {
		want.PutBool(true)
		want.PutText(*target)
	}
	for packetID, data := range c.Packets(10 * time.Second) {
		t.Helper()
		switch packetID {
		case protocol.IDPlayDisguisedChat:
			if bytes.Equal(data, want.Bytes()) {
				return
			}
			t.Errorf("disguised chat = % X, want % X", data, want.Bytes())
			return
		}
	}
	t.Fatalf("no disguised chat message arrived within the wait")
}

func ChatSenderComponent(sender any) protocol.Text {
	switch name := sender.(type) {
	case protocol.Text:
		return name
	case string:
		if name == "Server" {
			return protocol.Text{Text: name}
		}
		return PlayerDisplayComponent(name)
	}
	panic("chat sender is a name or a component")
}

func ChatTypeOf(name string) int32 {
	return registry.MustID("minecraft:chat_type", name) + 1
}

func (c *Client) ExpectHelpLines(lines []string) {
	c.T.Helper()
	for _, line := range lines {
		var want protocol.Buffer
		want.PutText(protocol.Text{Text: line})
		want.PutBool(false)
		data := c.ExpectPlay(protocol.IDPlaySystemChat)
		if !bytes.Equal(data, want.Bytes()) {
			c.T.Errorf("help line = % X, want % X", data, want.Bytes())
		}
	}
}

const ServerStampedChatTimestamp = int64(-1)

func ParsePlayerChat(t *testing.T, data []byte, chatType, sender string, senderID uuid.UUID, body string, resolved protocol.Text, target string, timestamp int64) int32 {
	t.Helper()
	r := protocol.NewReader(data)
	globalIndex := r.ReadVarInt()
	senderBy := r.ReadUUID()
	linkIndex := r.ReadVarInt()
	signed := r.ReadBool()
	gotBody := r.ReadString(256)
	gotTimestamp := r.ReadI64()
	salt := r.ReadI64()
	previous := r.ReadVarInt()

	if err := r.Err(); err != nil {
		t.Fatalf("player chat: %v", err)
	}
	if senderBy != senderID {
		t.Errorf("sender UUID = %s, want %s", senderBy, senderID)
	}
	if linkIndex != 0 {
		t.Errorf("chain index = %d, want the unsigned link's 0", linkIndex)
	}
	if signed {
		t.Error("the message is signed, want the unsigned form")
	}
	if gotBody != body {
		t.Errorf("message body = %q, want %q", gotBody, body)
	}
	if salt != 0 {
		t.Errorf("salt = %d, want 0", salt)
	}
	if previous != 0 {
		t.Errorf("the message carries %d previous signatures, want none", previous)
	}
	if timestamp == ServerStampedChatTimestamp {
		if delta := gotTimestamp - time.Now().UnixMilli(); delta < -60_000 || delta > 60_000 {
			t.Errorf("timestamp = %d, want the server's own clock", gotTimestamp)
		}
	} else if gotTimestamp != timestamp {
		t.Errorf("timestamp = %d, want the relayed %d", gotTimestamp, timestamp)
	}

	var wantTail protocol.Buffer
	if resolved.Plain() != body {
		wantTail.PutBool(true)
		wantTail.PutText(resolved)
	} else {
		wantTail.PutBool(false)
	}
	wantTail.PutVarInt(0) // filter: pass through
	wantTail.PutVarInt(ChatTypeOf(chatType))
	wantTail.PutText(ChatSenderComponent(sender))
	if target == "" {
		wantTail.PutBool(false) // no target, which only a direct message has
	} else {
		wantTail.PutBool(true)
		wantTail.PutText(PlayerDisplayComponent(target))
	}
	if tail := r.Rest(); !bytes.Equal(tail, wantTail.Bytes()) {
		t.Errorf("player chat tail = % X, want % X", tail, wantTail.Bytes())
	}
	return globalIndex
}

func (c *Client) ChatWithAck(message string, offset int32, checksum byte) {
	c.T.Helper()
	c.Send(protocol.IDPlayChatMessage, func(b *protocol.Buffer) {
		b.PutString(message)
		b.PutI64(0)      // timestamp
		b.PutI64(0)      // salt
		b.PutBool(false) // no signature
		b.PutVarInt(offset)
		b.PutRaw([]byte{0, 0, 0})
		b.PutU8(checksum)
	})
}

func (c *Client) ChatAckWithBitset(message string, bits, checksum byte) {
	c.T.Helper()
	c.Send(protocol.IDPlayChatMessage, func(b *protocol.Buffer) {
		b.PutString(message)
		b.PutI64(0) // timestamp
		b.PutI64(0) // salt
		b.PutBool(false)
		b.PutVarInt(0)
		b.PutRaw([]byte{bits, 0, 0})
		b.PutU8(checksum)
	})
}

func (c *Client) ChatAck(offset int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayChatAck, func(b *protocol.Buffer) {
		b.PutVarInt(offset)
	})
}
