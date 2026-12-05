package servertest

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/golem-mc/golem/internal/config"
	"iter"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
)

type PushedPacket struct {
	Id   int32
	Data []byte
}

const ExpectTimeout = time.Minute

const SettlePing = 1

var ErrWaitOver = os.ErrDeadlineExceeded

func (c *Client) Read() (int32, []byte, error) {
	return c.ReadBy(time.Now().Add(ExpectTimeout))
}

func (c *Client) ReadBy(deadline time.Time) (int32, []byte, error) {
	if len(c.Pushback) > 0 {
		p := c.Pushback[0]
		c.Pushback = c.Pushback[1:]
		return p.Id, p.Data, nil
	}
	if err := c.Conn.SetReadDeadline(deadline); err != nil {
		return 0, nil, err
	}
	if _, err := c.Conn.Peek(1); err != nil {
		return 0, nil, err
	}
	if err := c.Conn.SetReadDeadline(time.Now().Add(ExpectTimeout)); err != nil {
		return 0, nil, err
	}
	id, data, err := c.Conn.ReadPacket()
	if err != nil {
		return 0, nil, fmt.Errorf("packet cut short: %v", err)
	}
	if id == protocol.IDPlayLogin && c.Playing {
		r := protocol.NewReader(data)
		r.ReadI32() // entity ID
		r.ReadBool()
		for range r.ReadVarInt() {
			r.ReadString(32767)
		}
		r.ReadVarInt() // max players
		serverView := r.ReadVarInt()
		if err := r.Err(); err != nil {
			c.T.Fatalf("login (play): %v", err)
		}
		c.ChunkRadius = min(serverView, max(int32(c.ViewAsk), config.MinDistance))
	}
	if c.Playing && id == protocol.IDPlayChunkBatchFinished && !c.NoBatchAcks {
		c.Send(protocol.IDPlayChunkBatchReceived, func(b *protocol.Buffer) {
			b.PutF32(64)
		})
	}
	if c.PlayerAttributes(id, data) {
		return c.ReadBy(deadline)
	}
	if c.Playing && !c.WatchBook && id == protocol.IDPlayRecipeBookAdd {
		return c.ReadBy(deadline)
	}
	if c.Playing && !c.WatchAdvancements && (id == protocol.IDPlayUpdateAdvancements || isAdvancementAnnouncement(id, data)) {
		return c.ReadBy(deadline)
	}
	if c.Playing && !c.WatchBundles && id == protocol.IDPlayBundleDelimiter {
		return c.ReadBy(deadline)
	}
	if !c.WatchWaypoints && id == protocol.IDPlayWaypoint {
		c.WaypointBacklog = append(c.WaypointBacklog, PushedPacket{Id: id, Data: data})
		return c.ReadBy(deadline)
	}
	if id == protocol.IDPlaySyncPosition {
		c.AcceptTeleport(data)
	}
	return id, data, nil
}

func (c *Client) PlayerAttributes(id int32, data []byte) bool {
	if c.PlayerEntityID == 0 {
		if id == protocol.IDPlayLogin && c.Playing {
			c.PlayerEntityID = protocol.NewReader(data).ReadI32()
		}
		return false
	}
	switch id {
	case protocol.IDPlaySpawnEntity:
		r := protocol.NewReader(data)
		entity := r.ReadVarInt()
		r.ReadUUID()
		if r.ReadVarInt() == protocol.EntityTypePlayer && r.Err() == nil {
			if c.bodies == nil {
				c.bodies = map[int32]bool{}
			}
			c.bodies[entity] = true
		}
	case protocol.IDPlayUpdateAttributes:
		entity := protocol.NewReader(data).ReadVarInt()
		return !c.SeePlayerAttributes && (entity == c.PlayerEntityID || c.bodies[entity] || c.players[entity])
	}
	return false
}

func (c *Client) AcceptTeleport(data []byte) {
	id := protocol.NewReader(data).ReadVarInt()
	c.ApplyTeleport(data)
	var b protocol.Buffer
	b.PutVarInt(id)
	b.PutF64(c.pos.X)
	b.PutF64(c.pos.Y)
	b.PutF64(c.pos.Z)
	b.PutF32(c.pos.Yaw)
	b.PutF32(c.pos.Pitch)
	_ = c.Conn.WritePacket(protocol.IDPlayConfirmTeleport, b.Bytes())
}

func (c *Client) ApplyTeleport(data []byte) {
	r := protocol.NewReader(data)
	r.ReadVarInt() // teleport ID
	pos := player.Position{X: r.ReadF64(), Y: r.ReadF64(), Z: r.ReadF64()}
	r.ReadF64() // velocity
	r.ReadF64()
	r.ReadF64()
	pos.Yaw, pos.Pitch = r.ReadF32(), r.ReadF32()
	flags := r.ReadI32()
	if err := r.Err(); err != nil {
		c.T.Fatalf("synchronize player position: %v", err)
	}
	cur := c.pos
	if flags&0x01 != 0 {
		pos.X += cur.X
	}
	if flags&0x02 != 0 {
		pos.Y += cur.Y
	}
	if flags&0x04 != 0 {
		pos.Z += cur.Z
	}
	if flags&0x08 != 0 {
		pos.Yaw += cur.Yaw
	}
	if flags&0x10 != 0 {
		pos.Pitch += cur.Pitch
	}
	c.LastTeleport = pos
	c.pos = pos
	if c.pos.Pitch > 90 {
		c.pos.Pitch = 90
	}
	if c.pos.Pitch < -90 {
		c.pos.Pitch = -90
	}
}

func (c *Client) Unread(packets ...PushedPacket) {
	c.Pushback = append(packets, c.Pushback...)
}

func (c *Client) Packets(d time.Duration) iter.Seq2[int32, []byte] {
	deadline := time.Now().Add(d)
	return func(yield func(int32, []byte) bool) {
		c.T.Helper()
		for {
			id, data, err := c.ReadBy(deadline)
			if errors.Is(err, ErrWaitOver) {
				return
			}
			if err != nil {
				c.T.Fatalf("read packet: %v", err)
			}
			if id == protocol.IDPlayKeepAlive {
				c.AnswerKeepAlive(data)
				continue
			}
			if !yield(id, data) {
				return
			}
		}
	}
}

type PacketSet [256]bool

func NewPacketSet(ids ...int32) PacketSet { return PacketSet{}.With(ids...) }

func (s PacketSet) With(ids ...int32) PacketSet {
	for _, id := range ids {
		s[id] = true
	}
	return s
}

func (s PacketSet) Or(o PacketSet) PacketSet {
	for id, in := range o {
		s[id] = s[id] || in
	}
	return s
}

func (s PacketSet) Has(id int32) bool { return uint32(id) < uint32(len(s)) && s[id] }

var TimeSync = NewPacketSet(protocol.IDPlayUpdateTime)

var Background = TimeSync.With(protocol.IDPlayUpdateLight)

var ChunkLoad = NewPacketSet(
	protocol.IDPlayChunkData, protocol.IDPlayChunkBatchStart, protocol.IDPlayChunkBatchFinished,
	protocol.IDPlayCenterChunk)

var ChunkStream = ChunkLoad.With(protocol.IDPlayUnloadChunk)

var EntityMoves = NewPacketSet(
	protocol.IDPlayEntityPosition, protocol.IDPlayEntityPositionRot, protocol.IDPlayEntityRotation,
	protocol.IDPlayHeadRotation, protocol.IDPlayTeleportEntity)

var BlockChanges = NewPacketSet(protocol.IDPlayBlockUpdate, protocol.IDPlaySectionBlocks)

func (c *Client) ExpectSkipping(packetID int32, skip PacketSet, steps ...func(id int32, data []byte) bool) []byte {
	c.T.Helper()
	for gotID, data := range c.Packets(ExpectTimeout) {
		if gotID == packetID {
			return data
		}
		if skip.Has(gotID) || slices.ContainsFunc(steps, func(step func(int32, []byte) bool) bool { return step(gotID, data) }) {
			continue
		}
		c.T.Fatalf("got packet 0x%02X, want 0x%02X", gotID, packetID)
	}
	c.T.Fatalf("packet 0x%02X did not arrive within %s", packetID, ExpectTimeout)
	return nil
}

func (c *Client) Pump(d time.Duration, skip func(int32) bool, consume func(id int32, data []byte) bool) bool {
	c.T.Helper()
	for id, data := range c.Packets(d) {
		c.T.Helper()
		if skip != nil && skip(id) {
			continue
		}
		if consume(id, data) {
			return true
		}
	}
	return false
}

func (c *Client) Settle() {
	c.T.Helper()
	c.SettleAndCollect(func(int32, []byte) {})
}

func (c *Client) SettleAndCollect(record func(id int32, data []byte)) {
	c.T.Helper()
	c.SettleAndCollectWithin(ExpectTimeout, record)
}

func (c *Client) SettleAndCollectWithin(d time.Duration, record func(id int32, data []byte)) {
	c.T.Helper()
	c.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(SettlePing) })
	for id, data := range c.Packets(d) {
		c.T.Helper()
		switch id {
		case protocol.IDPlayPingResponse:
			if IsPingAnswer(id, data, SettlePing) {
				return
			}
		default:
			if id != protocol.IDPlayUpdateTime {
				record(id, data)
			}
		}
	}
	c.T.Fatalf("no ping response within %s", d)
}

func IsPingAnswer(id int32, data []byte, payload int64) bool {
	return id == protocol.IDPlayPingResponse && protocol.NewReader(data).ReadI64() == payload
}

func (c *Client) PumpTicks(srv *server.Server, n uint64, see func(id int32, data []byte) bool) bool {
	c.T.Helper()
	return c.ReadTicks(srv, int(n), see)
}

func (c *Client) PumpTicksSince(srv *server.Server, since, n uint64, see func(id int32, data []byte) bool) bool {
	c.T.Helper()
	left := int64(since+n) - int64(srv.TicksRun())
	return c.ReadTicks(srv, int(max(left, 0)), see)
}

func (c *Client) SettleKeeping() {
	c.T.Helper()
	var kept []PushedPacket
	c.SettleAndCollect(func(id int32, data []byte) {
		kept = append(kept, PushedPacket{Id: id, Data: data})
	})
	c.Unread(kept...)
}

func ReadUntil(t *testing.T, c *Client, timeout time.Duration, want int32) ([]byte, bool) {
	t.Helper()
	for id, data := range c.Packets(timeout) {
		t.Helper()
		if id == want {
			return data, true
		}
	}
	return nil, false
}

func ReadUntilViewSent(t *testing.T, c *Client) ([]byte, bool) {
	t.Helper()
	const timeout = ExpectTimeout
	sent := int32(0)
	whole := ViewChunks(c.ChunkRadius)
	deadline := time.Now().Add(timeout)
	for {
		id, data, err := c.ReadBy(deadline)
		if errors.Is(err, ErrWaitOver) {
			return nil, false
		}
		if err != nil {
			t.Fatalf("read packet: %v", err)
		}
		switch id {
		case protocol.IDPlayKeepAlive:
			c.AnswerKeepAlive(data)
		case protocol.IDPlayRespawn:
			sent = 0
			deadline = time.Now().Add(timeout)
		case protocol.IDPlayChunkData:
			sent++
			deadline = time.Now().Add(timeout)
		case protocol.IDPlayChunkBatchFinished:
			if sent >= whole {
				return data, true
			}
		}
	}
}

func (c *Client) ExpectViewWithinTicks(srv *server.Server, n int) {
	c.T.Helper()
	sent := int32(0)
	whole := ViewChunks(c.ChunkRadius)
	if !c.ReadTicks(srv, n, func(id int32, _ []byte) bool {
		switch id {
		case protocol.IDPlayRespawn:
			sent = 0
		case protocol.IDPlayChunkData:
			sent++
		case protocol.IDPlayChunkBatchFinished:
			return sent >= whole
		}
		return false
	}) {
		c.T.Fatalf("destination view did not arrive within %d ticks", n)
	}
}

func AwaitViewSent(t *testing.T, c *Client) []byte {
	t.Helper()
	sent := int32(0)
	whole := ViewChunks(c.ChunkRadius)
	for id, data := range c.Stream() {
		switch id {
		case protocol.IDPlayRespawn:
			sent = 0
		case protocol.IDPlayChunkData:
			sent++
		case protocol.IDPlayChunkBatchFinished:
			if sent >= whole {
				return data
			}
		}
	}
	return nil // unreachable: Stream ends only by the caller or a failure
}

func (c *Client) ReadJoin(see func(id int32, data []byte)) {
	c.T.Helper()
	sawChunks := int32(0)
	deadline := time.Now().Add(JoinTimeout)
	for {
		id, data, err := c.ReadBy(deadline)
		if errors.Is(err, ErrWaitOver) {
			c.T.Fatalf("the join chunks stalled: none arrived for %s (saw %d, radius %d)", JoinTimeout, sawChunks, c.ChunkRadius)
		}
		if err != nil {
			c.T.Fatalf("read packet: %v", err)
		}
		switch id {
		case protocol.IDPlayKeepAlive:
			c.AnswerKeepAlive(data)
			continue
		case protocol.IDPlayChunkData:
			sawChunks++
			deadline = time.Now().Add(JoinTimeout)
		case protocol.IDPlayChunkBatchFinished:
			see(id, data)
			if c.ChunkRadius > 0 && sawChunks >= ViewChunks(c.ChunkRadius) {
				return
			}
			continue
		}
		see(id, data)
	}
}

func (c *Client) ExpectNext(packetID int32) []byte {
	c.T.Helper()
	for id, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if id == protocol.IDPlayUpdateTime && packetID != protocol.IDPlayUpdateTime {
			continue
		}
		if id != packetID {
			c.T.Fatalf("got packet 0x%02X, want 0x%02X", id, packetID)
		}
		return data
	}
	c.T.Fatalf("packet 0x%02X did not arrive within %s", packetID, ExpectTimeout)
	return nil
}

func isAdvancementAnnouncement(id int32, data []byte) bool {
	return id == protocol.IDPlaySystemChat && bytes.Contains(data, []byte("chat.type.advancement."))
}

func ViewChunks(radius int32) int32 {
	n := int32(0)
	for x := -radius - 2; x <= radius+2; x++ {
		for z := -radius - 2; z <= radius+2; z++ {
			if world.InSendView(world.ChunkPos{X: x, Z: z}, world.ChunkPos{}, radius) {
				n++
			}
		}
	}
	return n
}
