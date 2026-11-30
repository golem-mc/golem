package servertest

import (
	"bytes"
	"net"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func TestReadTicksStopsAtDisconnect(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	for name, ticks := range map[string]int{"initial barrier": 1, "free loop barrier": 0} {
		t.Run(name, func(t *testing.T) {
			client, err := net.Dial("tcp", listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			peer, err := listener.Accept()
			if err != nil {
				t.Fatal(err)
			}
			defer peer.Close()
			c := &Client{T: t, Conn: protocol.NewConn(client)}
			server := protocol.NewConn(peer)
			var reason protocol.Buffer
			reason.PutText(protocol.Text{Translate: "disconnect.spam"})

			reply := make(chan error, 1)
			go func() {
				defer peer.Close()
				id, data, err := server.ReadPacket()
				if err == nil && id == protocol.IDPlayPingRequest && protocol.NewReader(data).ReadI64() == TickBarrierPing {
					err = server.WritePacket(protocol.IDPlayDisconnect, reason.Bytes())
				}
				reply <- err
			}()

			// The peer sends the kick and closes before answering the ping.
			if !c.ReadTicks(nil, ticks, func(id int32, data []byte) bool {
				return id == protocol.IDPlayDisconnect && bytes.Equal(data, reason.Bytes())
			}) {
				t.Fatal("missing disconnect.spam")
			}
			if err := <-reply; err != nil {
				t.Fatalf("send disconnect: %v", err)
			}
		})
	}
}
