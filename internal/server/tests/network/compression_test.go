package network

import (
	"bytes"
	"compress/zlib"
	"io"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
)

func TestCompressionOffJoinsWithoutSetCompression(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	cfg.NetworkCompressionThreshold = -1

	_, c := servertest.Dial(t, cfg)
	c.SendLoginStart("Testificate")

	frame := c.RawFrame()
	r := protocol.NewReader(frame)
	if got := r.ReadVarInt(); got != protocol.IDLoginSuccess {
		t.Fatalf("first packet of the login = 0x%02X, want login success with no set compression in front", got)
	}
	if got, want := r.ReadUUID(), protocol.OfflineUUID("Testificate"); got != want {
		t.Errorf("login success UUID = %s, want %s", got, want)
	}
	if got := r.ReadString(16); got != "Testificate" {
		t.Errorf("login success name = %q, want %q", got, "Testificate")
	}
	r.SkipProfileProperties()
	r.ReadUUID() // session ID
	if err := r.Err(); err != nil {
		t.Fatalf("login success: %v", err)
	}
	if got := r.Remaining(); got != 0 {
		t.Errorf("login success frame has %d bytes past its fields, want none", got)
	}

	c.Send(protocol.IDLoginAcknowledged, nil)
	c.Configure()
	c.EnterWorld("Testificate")

	c.Chat("hello")
	c.ExpectChat("Testificate", "hello")
}

func TestCompressionThresholdDeflatesPacketsPastIt(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	cfg.NetworkCompressionThreshold = 64

	_, c := servertest.Dial(t, cfg)
	c.SendLoginStart("Testificate")

	r := protocol.NewReader(c.RawFrame())
	if got := r.ReadVarInt(); got != protocol.IDSetCompression {
		t.Fatalf("first packet of the login = 0x%02X, want set compression", got)
	}
	if got := r.ReadVarInt(); got != 64 {
		t.Errorf("announced threshold = %d, want the configured 64", got)
	}
	c.Conn.EnableCompression(64)

	r = protocol.NewReader(c.RawFrame())
	if got := r.ReadVarInt(); got != 0 {
		t.Fatalf("login success size prefix = %d, want 0 (below the threshold)", got)
	}
	if got := r.ReadVarInt(); got != protocol.IDLoginSuccess {
		t.Fatalf("packet = 0x%02X, want login success", got)
	}
	r.ReadUUID()
	if got := r.ReadString(16); got != "Testificate" {
		t.Errorf("login success name = %q, want %q", got, "Testificate")
	}

	c.Send(protocol.IDLoginAcknowledged, nil)

	var namespace, pack, version string
	for {
		r = protocol.NewReader(c.RawFrame())
		if got := r.ReadVarInt(); got != 0 {
			t.Fatalf("frame below the threshold arrived with size prefix %d, want 0", got)
		}
		if got := r.ReadVarInt(); got != protocol.IDKnownPacks {
			r.Rest()
			continue
		}
		packs := r.ReadVarInt()
		namespace, pack, version = r.ReadString(32767), r.ReadString(32767), r.ReadString(32767)
		if err := r.Err(); err != nil {
			t.Fatalf("known packs: %v", err)
		}
		if packs != 1 {
			t.Fatalf("known packs lists %d packs, want 1", packs)
		}
		break
	}
	c.Send(protocol.IDKnownPacksIn, func(b *protocol.Buffer) {
		b.PutVarInt(1)
		b.PutString(namespace)
		b.PutString(pack)
		b.PutString(version)
	})

	for {
		frame := c.RawFrame()
		r = protocol.NewReader(frame)
		size := r.ReadVarInt()
		if size == 0 {
			if body := len(r.Rest()); body >= 64 {
				t.Fatalf("a %d-byte packet rode below the threshold", body)
			}
			continue
		}
		if size < 100 {
			t.Fatalf("first deflated packet says it holds %d bytes, want at least a hundred", size)
		}
		zr, err := zlib.NewReader(bytes.NewReader(r.Rest()))
		if err != nil {
			t.Fatalf("read the deflated packet: %v", err)
		}
		inflated, err := io.ReadAll(zr)
		if err != nil {
			t.Fatalf("inflate the deflated packet: %v", err)
		}
		if got := int32(len(inflated)); got != size {
			t.Errorf("deflated packet inflated to %d bytes, want the %d its size prefix says", got, size)
		}
		if got := protocol.NewReader(inflated).ReadVarInt(); got != protocol.IDRegistryData {
			t.Errorf("first deflated packet = 0x%02X, want registry data", got)
		}
		break
	}
}

func sendDeflated(c *servertest.Client, size int32, body []byte) {
	c.T.Helper()
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	if _, err := zw.Write(body); err != nil {
		c.T.Fatalf("deflate: %v", err)
	}
	if err := zw.Close(); err != nil {
		c.T.Fatalf("deflate: %v", err)
	}
	var frame protocol.Buffer
	frame.PutVarInt(size)
	frame.PutRaw(z.Bytes())
	var out protocol.Buffer
	out.PutVarInt(int32(len(frame.Bytes())))
	out.PutRaw(frame.Bytes())
	if _, err := c.Raw.Write(out.Bytes()); err != nil {
		c.T.Fatalf("write frame: %v", err)
	}
}

func TestCompressedFrameBelowThresholdDisconnects(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	cfg.NetworkCompressionThreshold = 256

	srv, c := servertest.Join(t, cfg, "Testificate")

	var ping protocol.Buffer
	ping.PutVarInt(protocol.IDPlayPingRequest)
	ping.PutI64(1)
	sendDeflated(c, int32(len(ping.Bytes())), ping.Bytes())

	var want protocol.Buffer
	want.PutText(protocol.Text{
		Translate: "disconnect.genericReason",
		With: []protocol.Text{{Text: "Internal Exception: io.netty.handler.codec.DecoderException: " +
			"Badly compressed packet - size of 9 is below server threshold of 256"}},
	})
	if reason := c.ExpectPlay(protocol.IDPlayDisconnect); !bytes.Equal(reason, want.Bytes()) {
		t.Errorf("disconnect reason % X, want % X", reason, want.Bytes())
	}
	servertest.PollUntil(t, 5*time.Second, func() bool { return srv.PlayerCount() == 0 })
}
