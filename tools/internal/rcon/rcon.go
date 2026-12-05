// Package rcon is a Source RCON client and the helpers the tools use to start a server that speaks it.
package rcon

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

type Client struct {
	mu   sync.Mutex
	conn net.Conn
	r    *bufio.Reader
	id   int32
}

const (
	typeCommand = 2
	typeLogin   = 3
)

func Dial(addr, password string) (*Client, error) {
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return nil, err
	}
	c := &Client{conn: conn, r: bufio.NewReader(conn)}
	id, _, err := c.roundTrip(typeLogin, password)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if id == -1 {
		conn.Close()
		return nil, errors.New("rcon: wrong password")
	}
	return c, nil
}

// Run runs one command and returns the console's reply.
func (c *Client) Run(cmd string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, body, err := c.roundTrip(typeCommand, cmd)
	return body, err
}

func (c *Client) Close() error { return c.conn.Close() }

func (c *Client) roundTrip(kind int32, body string) (int32, string, error) {
	c.id++
	pkt := make([]byte, 0, 14+len(body))
	pkt = binary.LittleEndian.AppendUint32(pkt, uint32(10+len(body)))
	pkt = binary.LittleEndian.AppendUint32(pkt, uint32(c.id))
	pkt = binary.LittleEndian.AppendUint32(pkt, uint32(kind))
	pkt = append(pkt, body...)
	pkt = append(pkt, 0, 0)
	// Generating a chunk on a loaded machine can hold a command for a while.
	if err := c.conn.SetDeadline(time.Now().Add(5 * time.Minute)); err != nil {
		return 0, "", err
	}
	if _, err := c.conn.Write(pkt); err != nil {
		return 0, "", err
	}
	var head [12]byte
	if _, err := io.ReadFull(c.r, head[:]); err != nil {
		return 0, "", err
	}
	n := int(binary.LittleEndian.Uint32(head[:4]))
	if n < 10 || n > 1<<20 {
		return 0, "", fmt.Errorf("rcon: bad length %d", n)
	}
	rest := make([]byte, n-8)
	if _, err := io.ReadFull(c.r, rest); err != nil {
		return 0, "", err
	}
	return int32(binary.LittleEndian.Uint32(head[4:8])), string(rest[:len(rest)-2]), nil
}

// Wait dials until the server has opened its rcon port, which both servers do once the world is loaded.
func Wait(addr, password string, timeout time.Duration, exited <-chan error) (*Client, error) {
	deadline := time.Now().Add(timeout)
	for {
		select {
		case err := <-exited:
			return nil, fmt.Errorf("the server exited during startup (%v)", err)
		default:
		}
		c, err := Dial(addr, password)
		if err == nil {
			return c, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("no rcon at %s within %s: %w", addr, timeout, err)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// FreePorts returns n distinct TCP ports nothing listens on at the moment. All
// listeners stay open until every port is read, so none repeats; another
// process may still take one before the server binds it.
func FreePorts(n int) ([]int, error) {
	ports := make([]int, 0, n)
	for len(ports) < n {
		ls := make([]net.Listener, 0, n)
		var err error
		for range n {
			var l net.Listener
			if l, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
				break
			}
			ls = append(ls, l)
		}
		for _, l := range ls {
			ports = append(ports, l.Addr().(*net.TCPAddr).Port)
			l.Close()
		}
		if err != nil {
			return nil, err
		}
	}
	return ports[:n], nil
}
