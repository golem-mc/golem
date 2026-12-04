package server

import (
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
)

const mailboxLimit = 32 << 20

type outbound struct {
	id int32

	playerChat bool

	raw bool

	lazy   bool
	data   []byte
	shared *protocol.CachedPacket
}

type mailbox struct {
	c *client

	// Take writing before mu.
	writing sync.Mutex
	held    atomic.Bool

	holdSeam atomic.Pointer[func()]

	// mu guards queue, queued (bytes) and closing.
	mu    sync.Mutex
	queue []outbound
	spare []outbound // the last batch's storage, emptied, for the next queue

	queueSlack int
	spareSlack int
	queued     int
	closing    bool
	wake       chan struct{}

	ready     chan struct{}
	readyOnce sync.Once
	released  atomic.Bool

	done chan struct{}
	once sync.Once
}

func (c *client) startMailbox() *mailbox {
	m := &mailbox{
		c:     c,
		wake:  make(chan struct{}, 1),
		ready: make(chan struct{}),
		done:  make(chan struct{}),
	}

	go func() {
		select {
		case <-m.done:
			return
		case <-m.ready:
		}
		for {
			select {
			case <-m.done:
				return
			case <-m.wake:
			}
			if !m.writeBatch() {
				return
			}
			// Drain the queue before closing so the disconnect reason can reach the client.
			m.mu.Lock()
			closing, drained := m.closing, len(m.queue) == 0
			m.mu.Unlock()
			if closing && drained {
				c.conn.Close()
				return
			}
		}
	}()

	return m
}

const (
	spareMin          = 1024  // capacity kept without question
	spareMax          = 16384 // capacity never kept
	spareSlackFlushes = 8
)

func (m *mailbox) writeBatch() bool {
	m.writing.Lock()
	defer m.writing.Unlock()
	m.mu.Lock()
	batch := m.queue
	slack := m.queueSlack
	m.queue, m.queueSlack = m.spare, m.spareSlack
	m.spare, m.spareSlack = nil, 0
	m.queued = 0
	m.mu.Unlock()
	select {
	case <-m.done:
		return false
	default:
	}
	err := m.c.conn.WritePacketsRaw(len(batch), func(i int) (int32, []byte, *protocol.CachedPacket, bool) {
		return batch[i].id, batch[i].data, batch[i].shared, batch[i].raw
	})
	if cap(batch) > spareMin {
		if len(batch) <= cap(batch)/4 {
			slack++
		} else {
			slack = 0
		}
	}
	if cap(batch) <= spareMax && (cap(batch) <= spareMin || slack < spareSlackFlushes) {
		clear(batch) // do not pin the payloads
		m.mu.Lock()
		m.spare, m.spareSlack = batch[:0], slack
		m.mu.Unlock()
	}
	if err != nil {
		m.c.log.Debug("stopped writing to client", "error", err)
		m.c.conn.Close()
		return false
	}
	return true
}

func (c *client) send(packetID int32, data []byte) bool { return c.sendIn(nil, packetID, data) }

func (c *client) sendImmediate(packetID int32, data []byte) bool {
	return c.sendImmediateOutbound(outbound{id: packetID, data: data})
}

func (c *client) sendImmediateOutbound(p outbound) bool {
	if !c.sendOutboundIn(nil, p) {
		return false
	}
	c.out.signal()
	return true
}

func (c *client) sendIn(w *world.World, packetID int32, data []byte) bool {
	return c.sendOutboundIn(w, outbound{id: packetID, data: data})
}

func (c *client) sendOutboundIn(w *world.World, p outbound) bool {
	p, ok := c.filterOutbound(p)
	if !ok {
		return true
	}
	return c.queueIn(w, p)
}

func (c *client) filterOutbound(p outbound) (_ outbound, ok bool) {
	if c.dropsPlayerChat(p) {
		return p, false
	}
	if c.sky.Load() != nil {
		data, ok := c.skyFilter(p.id, p.data)
		if !ok {
			return p, false
		}
		p.data = data
	}
	return p, !c.dropsHiddenSystemChat(p)
}

func (c *client) dropsPlayerChat(p outbound) bool {
	return p.playerChat && !c.acceptsChatMessages()
}

func (c *client) dropsHiddenSystemChat(p outbound) bool {
	return p.id == protocol.IDPlaySystemChat && c.chatMode.Load() == protocol.ChatModeHidden && len(p.data) > 0 && p.data[len(p.data)-1] == 0
}

func (c *client) sendOutboundsIn(entries []sendEntry) {
	m := c.out
	if m == nil {
		return
	}
	if c.sky.Load() != nil {
		// skyFilter may take other locks, so it runs outside the mailbox's.
		filtered := entries[:0]
		for _, e := range entries {
			if data, ok := c.skyFilter(e.p.id, e.p.data); ok {
				e.p.data = data
				filtered = append(filtered, e)
			}
		}
		entries = filtered
	}
	wake := false
	soon := c.srv.tickFlushSoon()
	m.mu.Lock()
	queueStart, queued := len(m.queue), m.queued
	for i := range entries {
		e := &entries[i]
		if c.dropsPlayerChat(e.p) || c.dropsHiddenSystemChat(e.p) {
			continue
		}
		if e.w != nil && c.theWorld() != e.w {
			continue
		}
		if queued+len(e.p.data) > mailboxLimit {
			clear(m.queue[queueStart:])
			m.queue = m.queue[:queueStart]
			m.mu.Unlock()
			c.log.Warn("dropping client that is not keeping up", "queuedBytes", queued)
			c.conn.Close()
			return
		}
		m.queue = append(m.queue, e.p)
		queued += len(e.p.data)
		wake = wake || !e.p.lazy || !soon
	}
	m.queued = queued
	m.mu.Unlock()
	if wake && !c.srv.deferWakes.Load() {
		m.signal()
	}
}

func (c *client) sendUnfiltered(packetID int32, data []byte) bool {
	return c.queueIn(nil, outbound{id: packetID, data: data})
}

func (c *client) queueIn(w *world.World, p outbound) bool {
	data := p.data
	m := c.out
	if m == nil {
		return false
	}
	m.mu.Lock()
	if w != nil && c.theWorld() != w {
		m.mu.Unlock()
		return false
	}
	if queued := m.queued; queued+len(data) > mailboxLimit {
		m.mu.Unlock()
		c.log.Warn("dropping client that is not keeping up", "queuedBytes", queued)
		c.conn.Close()
		return false
	}
	m.queue = append(m.queue, p)
	m.queued += len(data)
	m.mu.Unlock()
	if !c.srv.deferWakes.Load() && (!p.lazy || !c.srv.tickFlushSoon()) {
		m.signal()
	}
	return true
}

func (s *Server) tickFlushSoon() bool {
	return s.loopRunning() && !s.hasTickClock()
}

func (c *client) sendAllIn(w *world.World, packets []outbound) {
	switch len(packets) {
	case 0:
		return
	case 1:
		c.sendOutboundIn(w, packets[0])
		return
	}
	var buf [8]sendEntry
	entries := buf[:0]
	for _, p := range packets {
		entries = append(entries, sendEntry{w: w, p: p})
	}
	c.sendOutboundsIn(entries)
}

func shareOutbound(p *outbound, recipients int) {
	if p.shared == nil && (len(p.data) >= 256 || recipients >= 16) {
		p.shared = protocol.NewCachedPacket(p.id, p.data)
	}
}

func sendToAll(w *world.World, recipients []*client, p outbound) {
	if len(recipients) > 1 {
		shareOutbound(&p, len(recipients))
	}
	for _, c := range recipients {
		c.sendOutboundIn(w, p)
	}
}

func sendPacketsToAll(w *world.World, recipients []*client, packets []outbound) {
	if len(recipients) > 1 {
		for i := range packets {
			shareOutbound(&packets[i], len(recipients))
		}
	}
	for _, c := range recipients {
		c.sendAllIn(w, packets)
	}
}

// Call release even if flushing fails, or the writer stays blocked.
func (c *client) holdWriter() (release func(), err error) {
	m := c.out
	if m == nil {
		return func() {}, nil
	}
	if before := m.holdSeam.Swap(nil); before != nil {
		(*before)()
	}
	m.writing.Lock()
	m.held.Store(true)
	m.mu.Lock()
	before := m.queue
	m.queue, m.queueSlack = nil, 0
	m.queued = 0
	m.mu.Unlock()
	return func() { m.held.Store(false); m.writing.Unlock() }, c.writeAll(before)
}

// Change the dimension with the writer held so queued packets bracket the Respawn sequence.
func (c *client) switchDimension(dim *dimension) (release func(), err error) {
	release, err = c.holdWriter()
	if err != nil {
		return release, err
	}
	if m := c.out; m != nil {
		m.mu.Lock()
		before := m.queue
		m.queue, m.queueSlack = nil, 0
		m.queued = 0
		c.dim.Store(dim)
		m.mu.Unlock()
		err = c.writeAll(before)
	} else {
		c.dim.Store(dim)
	}
	return release, err
}

func (m *mailbox) release() {
	m.readyOnce.Do(func() {
		close(m.ready)
		m.released.Store(true)
		m.signal()
	})
}

func (c *client) joined() bool {
	return c.out != nil && c.out.released.Load()
}

func (c *client) disconnectAfterDrain(message protocol.Text) {
	if !c.queuePluginKick(message) {
		c.drainDisconnect(message)
	}
}

func (c *client) drainDisconnect(message protocol.Text) {
	c.disconnectReason.Store(&message)
	if c.out == nil {
		c.conn.Close()
		return
	}
	var b protocol.Buffer
	b.PutText(message)
	c.send(protocol.IDPlayDisconnect, b.Bytes())
	c.out.closeAfterDrain()
}

func (m *mailbox) closeAfterDrain() {
	m.mu.Lock()
	m.closing = true
	m.mu.Unlock()
	m.signal()
}

func (m *mailbox) signal() {
	select {
	case m.wake <- struct{}{}:
	default: // a wake is already pending
	}
}

func (m *mailbox) stop() { m.once.Do(func() { close(m.done) }) }

func (s *Server) wakeMailboxes() {
	s.deferWakes.Store(false)
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	for _, c := range clients {
		if m := c.out; m != nil {
			m.mu.Lock()
			pending := len(m.queue) != 0
			m.mu.Unlock()
			if pending {
				m.signal()
			}
		}
	}
}
