package protocol

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/klauspost/compress/zlib"
)

type State int

const (
	StateHandshaking State = iota
	StateStatus
	StateLogin
	StateConfiguration
	StatePlay
)

func (s State) String() string {
	switch s {
	case StateHandshaking:
		return "handshaking"
	case StateStatus:
		return "status"
	case StateLogin:
		return "login"
	case StateConfiguration:
		return "configuration"
	case StatePlay:
		return "play"
	default:
		return fmt.Sprintf("state(%d)", int(s))
	}
}

const (
	packetLengthBytes   = 3
	maxDecompressedSize = 8 * 1024 * 1024
	compressionDisabled = -1
	writeTimeout        = 30 * time.Second
)

type Conn struct {
	conn net.Conn
	br   *bufio.Reader

	r io.Reader

	// State is the connection state. It is only touched by the goroutine
	// reading from the connection.
	State State

	Trace *slog.Logger

	writeMu   sync.Mutex
	encrypter *cfb8
	threshold int

	received atomic.Int64
}

func NewConn(conn net.Conn) *Conn {
	br := bufio.NewReader(conn)
	return &Conn{
		conn:      conn,
		br:        br,
		r:         br,
		threshold: compressionDisabled,
	}
}

func (c *Conn) TakeReceived() int64 { return c.received.Swap(0) }

func (c *Conn) RemoteAddr() net.Addr { return c.conn.RemoteAddr() }

func (c *Conn) SetReadDeadline(t time.Time) error { return c.conn.SetReadDeadline(t) }

func (c *Conn) Close() error { return c.conn.Close() }

func (c *Conn) Peek(n int) ([]byte, error) { return c.br.Peek(n) }

func (c *Conn) PeekBuffered() ([]byte, error) {
	if _, err := c.br.Peek(1); err != nil {
		return nil, err
	}
	return c.br.Peek(c.br.Buffered())
}

func (c *Conn) WriteRaw(b []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err := c.conn.Write(b)
	return err
}

func (c *Conn) EnableCompression(threshold int) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.threshold = threshold
}

func (c *Conn) EnableEncryption(secret []byte) error {
	// The secret is also the feedback register, so any other key size would
	// garble the stream a few packets later rather than fail here.
	if len(secret) != aes.BlockSize {
		return fmt.Errorf("shared secret is %d bytes, want %d", len(secret), aes.BlockSize)
	}
	block, err := aes.NewCipher(secret)
	if err != nil {
		return fmt.Errorf("shared secret: %w", err)
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	// The buffered reader sits below the cipher, so bytes it read ahead are
	// decrypted as they are consumed.
	c.r = &encryptedReader{
		S: newCFB8(block, secret, true),
		R: c.br}
	c.encrypter = newCFB8(block, secret, false)
	return nil
}

type encryptedReader struct {
	cipher.StreamReader
	prefix [1]byte
}

func (r *encryptedReader) ReadByte() (byte, error) {
	_, err := io.ReadFull(&r.StreamReader, r.prefix[:])
	return r.prefix[0], err
}

func (c *Conn) ReadPacket() (packetID int32, data []byte, err error) {
	length, _, err := readVarInt(c.r, packetLengthBytes)
	if err != nil {
		return 0, nil, fmt.Errorf("read packet length: %w", err)
	}

	frame, err := readFrame(c.r, int(length))
	if err != nil {
		return 0, nil, fmt.Errorf("read packet: %w", err)
	}

	if c.threshold >= 0 {
		frame, err = decompress(frame, c.threshold)
		if err != nil {
			return 0, nil, err
		}
	}

	r := NewReader(frame)
	packetID = r.ReadVarInt()
	if r.Err() != nil {
		return 0, nil, fmt.Errorf("read packet id: %w", r.Err())
	}
	data = r.Rest()
	c.received.Add(1)

	if c.Trace != nil && c.Trace.Enabled(context.Background(), slog.LevelDebug) {
		c.Trace.Debug("packet in", "state", c.State, "id", packetHex(packetID), "bytes", len(data))
	}
	return packetID, data, nil
}

const frameChunk = 64 << 10

func readFrame(r io.Reader, n int) ([]byte, error) {
	if n <= frameChunk {
		frame := make([]byte, n)
		if _, err := io.ReadFull(r, frame); err != nil {
			return nil, err
		}
		return frame, nil
	}
	frame := make([]byte, 0, frameChunk)
	for len(frame) < n {
		if len(frame) == cap(frame) {
			frame = slices.Grow(frame, min(len(frame), n-len(frame)))
		}
		got, err := io.ReadFull(r, frame[len(frame):min(cap(frame), n)])
		frame = frame[:len(frame)+got]
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
	return frame, nil
}

type BadCompressionError struct {
	Size, Threshold int
}

func (e *BadCompressionError) Error() string {
	return fmt.Sprintf("Badly compressed packet - size of %d is below server threshold of %d", e.Size, e.Threshold)
}

type packetInflater struct {
	bytes.Reader
	zr io.ReadCloser
}

var packetInflaters = sync.Pool{New: func() any { return new(packetInflater) }}

func decompress(frame []byte, threshold int) ([]byte, error) {
	r := NewReader(frame)
	size := r.ReadVarInt()
	if r.Err() != nil {
		return nil, fmt.Errorf("read uncompressed size: %w", r.Err())
	}
	body := r.Rest()
	if size == 0 {
		return body, nil
	}
	if size > 0 && int(size) < threshold {
		return nil, &BadCompressionError{Size: int(size), Threshold: threshold}
	}
	if size < 0 || size > maxDecompressedSize {
		return nil, fmt.Errorf("uncompressed size %d out of range", size)
	}

	inflater := packetInflaters.Get().(*packetInflater)
	inflater.Reset(body)
	var err error
	if inflater.zr == nil {
		inflater.zr, err = zlib.NewReader(&inflater.Reader)
	} else {
		err = inflater.zr.(zlib.Resetter).Reset(&inflater.Reader, nil)
	}
	if err != nil {
		if inflater.zr != nil {
			inflater.zr.Close()
		}
		return nil, fmt.Errorf("decompress packet: %w", err)
	}

	out, err := readFrame(inflater.zr, int(size))
	closeErr := inflater.zr.Close()
	inflater.Reset(nil)
	if err != nil {
		return nil, fmt.Errorf("decompress packet: %w", err)
	}
	if closeErr == nil {
		packetInflaters.Put(inflater)
	}
	return out, nil
}

const varIntRoom = 5

var zlibWriters = sync.Pool{New: func() any {
	zw, _ := zlib.NewWriterLevel(nil, 6)
	return zw
}}

type frame struct{ id, out Buffer }

var frames = sync.Pool{New: func() any { return new(frame) }}

func (c *Conn) WritePacket(packetID int32, data []byte) error {
	f := frames.Get().(*frame)
	defer frames.Put(f)

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	packet, err := c.framePacket(f, packetID, data)
	if err != nil {
		return err
	}
	if err := c.writeFrames(packet); err != nil {
		return err
	}
	c.traceOut(packetID, len(data))
	return nil
}

const batchFlushSize = 64 << 10

var batches = sync.Pool{New: func() any { return new(Buffer) }}

func (c *Conn) WritePackets(n int, at func(i int) (int32, []byte)) error {
	return c.WritePacketsCached(n, func(i int) (int32, []byte, *CachedPacket) {
		id, data := at(i)
		return id, data, nil
	})
}

func (c *Conn) WritePacketsCached(n int, at func(i int) (int32, []byte, *CachedPacket)) error {
	return c.WritePacketsRaw(n, func(i int) (int32, []byte, *CachedPacket, bool) {
		id, data, cached := at(i)
		return id, data, cached, false
	})
}

func (c *Conn) WritePacketsRaw(n int, at func(i int) (int32, []byte, *CachedPacket, bool)) error {
	f := frames.Get().(*frame)
	defer frames.Put(f)
	batch := batches.Get().(*Buffer)
	defer batches.Put(batch)
	batch.Reset()

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	for i := range n {
		packetID, data, cached, raw := at(i)
		if cached != nil {
			packetID, data = cached.id, cached.data
			packet, err := cached.frame(c)
			if err != nil {
				return err
			}
			if c.encrypter == nil && batch.Len() == 0 && (len(packet) >= batchFlushSize || i == n-1) {
				c.traceOut(packetID, len(data))
				if err := c.writeFrames(packet); err != nil {
					return err
				}
				continue
			}
			batch.PutRaw(packet)
		} else {
			f.id.Reset()
			f.id.PutVarInt(packetID)
			bodyLen := f.id.Len() + len(data)
			if c.threshold < 0 || raw || bodyLen < c.threshold {
				f.appendUncompressed(batch, data, bodyLen, c.threshold >= 0)
			} else {
				packet, err := f.deflate(data, bodyLen)
				if err != nil {
					return err
				}
				batch.PutRaw(packet)
			}
		}
		c.traceOut(packetID, len(data))
		if batch.Len() >= batchFlushSize {
			if err := c.writeFrames(batch.Bytes()); err != nil {
				return err
			}
			batch.Reset()
		}
	}
	if batch.Len() == 0 {
		return nil
	}
	return c.writeFrames(batch.Bytes())
}

func (c *Conn) framePacket(f *frame, packetID int32, data []byte) ([]byte, error) {
	f.id.Reset()
	f.id.PutVarInt(packetID)
	bodyLen := f.id.Len() + len(data)
	if c.threshold >= 0 && bodyLen >= c.threshold {
		return f.deflate(data, bodyLen)
	}

	f.out.Reset()
	f.out.Grow(varIntRoom + 1 + bodyLen)
	f.appendUncompressed(&f.out, data, bodyLen, c.threshold >= 0)
	return f.out.Bytes(), nil
}

func (f *frame) appendUncompressed(out *Buffer, data []byte, bodyLen int, compression bool) {
	if compression {
		out.PutVarInt(int32(bodyLen + 1))
		out.PutU8(0)
	} else {
		out.PutVarInt(int32(bodyLen))
	}
	out.PutRaw(f.id.Bytes())
	out.PutRaw(data)
}

func (f *frame) deflate(data []byte, bodyLen int) ([]byte, error) {
	id, out := &f.id, &f.out
	out.data = slices.Grow(out.data[:0], varIntRoom+varIntRoom+bodyLen)[:varIntRoom]
	out.PutVarInt(int32(bodyLen))
	zw := zlibWriters.Get().(*zlib.Writer)
	defer zlibWriters.Put(zw)
	zw.Reset(out)
	if _, err := zw.Write(id.Bytes()); err != nil {
		return nil, fmt.Errorf("compress packet: %w", err)
	}
	if _, err := zw.Write(data); err != nil {
		return nil, fmt.Errorf("compress packet: %w", err)
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("compress packet: %w", err)
	}

	id.Reset()
	id.PutVarInt(int32(out.Len() - varIntRoom))
	start := varIntRoom - id.Len()
	copy(out.data[start:], id.Bytes())
	return out.data[start:], nil
}

// reading must not be able to block us forever. The caller holds writeMu and
// must own b if encryption is enabled, since the cipher modifies it in place.
func (c *Conn) writeFrames(b []byte) error {
	if err := c.conn.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return err
	}
	if c.encrypter != nil {
		c.encrypter.XORKeyStream(b, b)
	}
	if _, err := c.conn.Write(b); err != nil {
		return fmt.Errorf("write packet: %w", err)
	}
	return nil
}

func (c *Conn) traceOut(packetID int32, size int) {
	if c.Trace != nil && c.Trace.Enabled(context.Background(), slog.LevelDebug) {
		c.Trace.Debug("packet out", "state", c.State, "id", packetHex(packetID), "bytes", size)
	}
}

func packetHex(packetID int32) string { return fmt.Sprintf("0x%02X", packetID) }

type cfb8 struct {
	block   cipher.Block
	iv      [aes.BlockSize]byte
	keyByte [aes.BlockSize]byte
	decrypt bool
}

func newCFB8(block cipher.Block, iv []byte, decrypt bool) *cfb8 {
	c := &cfb8{block: block, decrypt: decrypt}
	copy(c.iv[:], iv)
	return c
}

func (c *cfb8) XORKeyStream(dst, src []byte) {
	for i, in := range src {
		c.block.Encrypt(c.keyByte[:], c.iv[:])
		out := in ^ c.keyByte[0]
		copy(c.iv[:aes.BlockSize-1], c.iv[1:])
		if c.decrypt {
			c.iv[aes.BlockSize-1] = in
		} else {
			c.iv[aes.BlockSize-1] = out
		}
		dst[i] = out
	}
}
