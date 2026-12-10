package server

import (
	"errors"
	"fmt"
	"github.com/golem-mc/golem/internal/config"
	"runtime/debug"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/plugin"
)

func (c *client) writePacket(id int32, name string, data []byte) error {
	return c.writePacketCached(id, name, data, nil)
}

func (c *client) writePacketCached(id int32, name string, data []byte, cached *protocol.CachedPacket) error {
	return c.writePackets(name, []outbound{{id: id, data: data, shared: cached}})
}

func (c *client) writePackets(name string, packets []outbound) error {
	var err error
	if m := c.out; m != nil && c.joined() && !m.held.Load() {
		m.writing.Lock()
		m.mu.Lock()
		batch := m.queue
		m.queue = nil
		m.queued = 0
		m.mu.Unlock()
		batch = append(batch, packets...)
		err = c.writeOutbound(batch)
		m.writing.Unlock()
	} else {
		err = c.writeOutbound(packets)
	}
	if err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}

func (c *client) writeOutbound(batch []outbound) error {
	return c.conn.WritePacketsCached(len(batch), func(i int) (int32, []byte, *protocol.CachedPacket) {
		return batch[i].id, batch[i].data, batch[i].shared
	})
}

func (c *client) write(id int32, name string, build func(*protocol.Buffer)) error {
	var b protocol.Buffer
	if build != nil {
		build(&b)
	}
	return c.writePacket(id, name, b.Bytes())
}

func (c *client) handleClientInformation(r *protocol.Reader) error {
	locale := r.ReadString(16)
	viewDistance := r.ReadI8()
	chatMode := r.ReadVarInt()
	r.ReadBool() // chat colors
	skinParts := r.ReadU8()
	mainHand := r.ReadVarInt()
	r.ReadBool() // text filtering, which this server does not apply
	allowsListing := r.ReadBool()
	r.ReadVarInt() // particle status, which this server does not apply
	if err := r.Err(); err != nil {
		return c.decodeFailure("client_information", err)
	}
	chatMode = protocol.IDWrap(chatMode, protocol.ChatModeHidden+1)
	mainHand = protocol.IDOrZero(mainHand, protocol.MainHandRight+1)

	c.viewDistance.Store(max(int32(viewDistance), config.MinDistance))
	c.skinParts = skinParts
	c.language = locale
	if c.srv.plugins != nil {
		c.pluginLocale.Store(&locale)
		c.pluginViewDistance.Store(int32(viewDistance))
	}
	leftHanded := mainHand == protocol.MainHandLeft
	c.leftHanded = leftHanded
	if c.player != nil {
		c.updateAppearance(func(a *player.Appearance) {
			a.SkinParts = skinParts
			a.LeftHanded = leftHanded
		})
	}
	c.chatMode.Store(chatMode)
	c.allowsListing.Store(allowsListing)
	if c.srv.plugins != nil && c.srv.plugins.Has(pluginruntime.PlayerClientSettings) {
		c.enqueuePluginNotification(&plugin.PlayerClientSettingsEvent{Player: c.connectionPlayer(), Locale: locale, ViewDistance: int(viewDistance)})
	}
	c.log.Debug("client information",
		"locale", locale, "viewDistance", viewDistance, "chatMode", chatMode, "skinParts", skinParts)
	return nil
}

func (c *client) logPluginMessage(r *protocol.Reader) error {
	channel := r.ReadString(32767)
	if err := r.Err(); err != nil {
		return c.decodeFailure("custom_payload", err)
	}
	if channel == "minecraft:brand" {
		raw := *r
		brand := r.ReadString(32767)
		if err := r.Err(); err != nil {
			return c.decodeFailure("custom_payload", err)
		}
		c.log.Debug("client brand", "brand", brand)
		if c.srv.plugins != nil {
			c.pluginBrand.Store(&brand)
		}
		c.pluginChannelMessage(channel, raw.Rest())
		return nil
	}
	payload := r.Rest()
	if len(payload) > 32767 {
		return c.decodeFailure("custom_payload", fmt.Errorf("payload may not be larger than 32767 bytes"))
	}
	c.pluginChannelMessage(channel, payload)
	return nil
}

func (c *client) serve() (err error) {
	defer func() {
		p := recover()
		if p == nil {
			return
		}
		c.log.Error("connection panicked", "state", c.conn.State, "panic", p, "stack", string(debug.Stack()))
		err = fmt.Errorf("panic: %v", p)
		if c.conn.State != protocol.StateConfiguration && c.conn.State != protocol.StatePlay {
			return
		}
		defer func() { _ = recover() }()
		err = c.disconnect(err, protocol.Text{
			Translate: "disconnect.genericReason",
			With:      []protocol.Text{{Text: fmt.Sprintf("Internal Exception: %v", p)}},
		})
	}()
	return c.handle()
}

func decodeFailed(packet string) protocol.Text {
	return protocol.Text{
		Translate: "disconnect.genericReason",
		With: []protocol.Text{{Text: fmt.Sprintf(
			"Internal Exception: io.netty.handler.codec.DecoderException: Failed to decode packet 'serverbound/minecraft:%s'", packet)}},
	}
}

func (c *client) decodeFailure(packet string, err error) error {
	return c.disconnect(err, decodeFailed(packet))
}

func (c *client) readFailure(err error) error {
	var bad *protocol.BadCompressionError
	if !errors.As(err, &bad) {
		return err
	}
	return c.disconnect(err, protocol.Text{
		Translate: "disconnect.genericReason",
		With:      []protocol.Text{{Text: "Internal Exception: io.netty.handler.codec.DecoderException: " + bad.Error()}},
	})
}

func unexpectedQueryResponse() protocol.Text {
	return protocol.Text{Translate: "multiplayer.disconnect.unexpected_query_response"}
}

func (c *client) rejectUnexpectedQuery(phase string) error {
	return c.disconnect(
		fmt.Errorf("%s cookie response without a request", phase),
		unexpectedQueryResponse())
}

func (c *client) disconnect(reason error, message protocol.Text) error {
	if c.queuePluginKick(message) {
		return nil
	}
	c.disconnectReason.Store(&message)
	packetID := int32(protocol.IDConfigDisconnect)
	if c.conn.State == protocol.StatePlay && !c.waitingForSwitchToConfig.Load() {
		packetID = protocol.IDPlayDisconnect
	}

	var b protocol.Buffer
	b.PutText(message)
	if err := c.conn.WritePacket(packetID, b.Bytes()); err != nil {
		return fmt.Errorf("%w (and writing the disconnect failed: %w)", reason, err)
	}
	return reason
}
