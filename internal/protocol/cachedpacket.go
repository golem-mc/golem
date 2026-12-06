package protocol

import (
	"slices"
	"sync"
	"sync/atomic"
)

type CachedPacket struct {
	id   int32
	data []byte

	mu     sync.Mutex
	framed atomic.Pointer[cachedFrame]
}

type cachedFrame struct {
	threshold int
	bytes     []byte
}

func NewCachedPacket(id int32, data []byte) *CachedPacket {
	return &CachedPacket{id: id, data: data}
}

func (p *CachedPacket) Data() []byte { return p.data }

func (p *CachedPacket) frame(c *Conn) ([]byte, error) {
	threshold := c.threshold
	if cached := p.framed.Load(); cached != nil && cached.threshold == threshold {
		return cached.bytes, nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if cached := p.framed.Load(); cached != nil && cached.threshold == threshold {
		return cached.bytes, nil
	}
	f := frames.Get().(*frame)
	defer frames.Put(f)
	packet, err := c.framePacket(f, p.id, p.data)
	if err != nil {
		return nil, err
	}
	cached := &cachedFrame{threshold: threshold, bytes: slices.Clone(packet)}
	p.framed.Store(cached)
	return cached.bytes, nil
}

func (c *Conn) WriteCachedPacket(p *CachedPacket) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	packet, err := p.frame(c)
	if err != nil {
		return err
	}
	if c.encrypter != nil {
		// The cached frame is shared; only a private copy may be encrypted.
		f := frames.Get().(*frame)
		defer frames.Put(f)
		f.out.Reset()
		f.out.PutRaw(packet)
		packet = f.out.Bytes()
	}
	if err := c.writeFrames(packet); err != nil {
		return err
	}
	if c.tracing() {
		c.traceOut(p.id, len(p.data))
	}
	return nil
}
