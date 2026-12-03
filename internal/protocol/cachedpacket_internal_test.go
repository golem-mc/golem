package protocol

import (
	"bytes"
	"errors"
	"sync"
	"testing"
)

func TestCachedPacketReusesConcurrentFrames(t *testing.T) {
	t.Parallel()
	packet := NewCachedPacket(300, bytes.Repeat([]byte("shared broadcast"), 1600))
	var got [50][]byte
	var wg sync.WaitGroup
	for i := range got {
		wg.Go(func() {
			conn := NewConn(&sinkConn{})
			conn.EnableCompression(256)
			var err error
			got[i], err = packet.frame(conn)
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for _, frame := range got {
		if len(frame) == 0 || &frame[0] != &got[0][0] {
			t.Fatal("recipients did not reuse one frame")
		}
	}
}

type batchWriteConn struct {
	sinkConn
	write func([]byte) (int, error)
}

func (c *batchWriteConn) Write(p []byte) (int, error) { return c.write(p) }

func TestCachedPacketBatchWriteBoundaries(t *testing.T) {
	// These packet IDs take one byte and the large frames have a three-byte
	// length prefix, so their framed size is exactly the flush threshold.
	large := func(b byte) []byte { return bytes.Repeat([]byte{b}, batchFlushSize-4) }
	packets := []struct {
		packet *CachedPacket
		cached bool
	}{
		{NewCachedPacket(1, []byte("start")), false},
		{NewCachedPacket(2, large(2)), true},
		{NewCachedPacket(3, large(3)), true},
		{NewCachedPacket(4, []byte("middle")), true},
		{NewCachedPacket(5, large(5)), false},
		{NewCachedPacket(6, []byte("end")), true},
	}
	ends := []int{2, 3, 5, 6}
	direct := []*CachedPacket{nil, packets[2].packet, nil, packets[5].packet}
	writeErr := errors.New("injected write failure")
	for _, tc := range []struct {
		name      string
		encrypted bool
		failWrite int
	}{
		{name: "plaintext"},
		{name: "encrypted", encrypted: true},
		{name: "write_error", failWrite: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reference := &sinkConn{}
			wantConn := NewConn(reference)
			wire := &batchWriteConn{}
			conn := NewConn(wire)
			if tc.encrypted {
				for _, c := range []*Conn{conn, wantConn} {
					if err := c.EnableEncryption([]byte("0123456789abcdef")); err != nil {
						t.Fatal(err)
					}
				}
			}
			offsets := []int{0}
			start := 0
			for _, end := range ends {
				for _, entry := range packets[start:end] {
					p := entry.packet
					if err := wantConn.WritePacket(p.id, p.data); err != nil {
						t.Fatal(err)
					}
				}
				offsets = append(offsets, reference.buf.Len())
				start = end
			}

			writes, visited := 0, 0
			wire.write = func(frame []byte) (int, error) {
				if writes >= len(ends) {
					t.Fatal("unexpected extra write")
				}
				want := reference.buf.Bytes()[offsets[writes]:offsets[writes+1]]
				if !bytes.Equal(frame, want) {
					t.Fatalf("write %d differs from reference: got %d bytes, want %d", writes+1, len(frame), len(want))
				}
				if p := direct[writes]; !tc.encrypted && p != nil && &frame[0] != &p.framed.Load().bytes[0] {
					t.Fatalf("write %d copied the shared frame", writes+1)
				}
				writes++
				if writes == tc.failWrite {
					return 0, writeErr
				}
				return len(frame), nil
			}
			err := conn.WritePacketsRaw(len(packets), func(i int) (int32, []byte, *CachedPacket, bool) {
				visited++
				entry := packets[i]
				if entry.cached {
					return 0, nil, entry.packet, false
				}
				return entry.packet.id, entry.packet.data, nil, false
			})
			wantWrites := len(ends)
			var wantErr error
			if tc.failWrite != 0 {
				wantWrites, wantErr = tc.failWrite, writeErr
			}
			if !errors.Is(err, wantErr) {
				t.Fatalf("write error = %v, want %v", err, wantErr)
			}
			if wantVisited := ends[wantWrites-1]; writes != wantWrites || visited != wantVisited {
				t.Fatalf("got %d writes and %d packets visited, want %d writes and %d packets visited",
					writes, visited, wantWrites, wantVisited)
			}
		})
	}
}
