package server

import (
	"bufio"
	"bytes"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
)

const (
	rconTypeAuth       = 3 // SERVERDATA_AUTH
	rconTypeCommand    = 2 // SERVERDATA_EXECCOMMAND
	rconTypeOutput     = 0 // SERVERDATA_RESPONSE_VALUE
	rconTypeAuthResult = 2 // SERVERDATA_AUTH_RESPONSE; the id -1 means refused
)

const rconMinRequest = 6

const rconMaxRequest = 1460 - 4

const rconMaxOutput = 4096

func (s *Server) ServeRcon(conn net.Conn) {
	log := slog.With("remote", s.loggableAddr(conn.RemoteAddr()))
	defer conn.Close()
	in := bufio.NewReader(conn)

	send := func(id, typ int32, payload string) bool {
		if err := writeRcon(conn, id, typ, payload); err != nil {
			log.Debug("rcon connection closed", "error", err)
			return false
		}
		return true
	}

	var authed bool
	for {
		req, ok := readRconRequest(in)
		if !ok {
			log.Debug("rcon connection closed")
			return
		}
		switch req.typ {
		case rconTypeAuth:
			authed = req.payload != "" &&
				subtle.ConstantTimeCompare([]byte(req.payload), []byte(s.Config.RconPassword)) == 1
			id := int32(-1)
			if authed {
				id = req.id
			}
			if !send(id, rconTypeAuthResult, "") {
				return
			}
		case rconTypeCommand:
			if !authed {
				if !send(-1, rconTypeAuthResult, "") {
					return
				}
				continue
			}
			var out strings.Builder
			for _, text := range s.runPluginLine(s.rconSource(), req.payload, conn.RemoteAddr(), pluginruntime.RemoteServerCommand) {
				out.WriteString(text.Plain())
			}
			if err := writeRconOutput(conn, req.id, out.String()); err != nil {
				log.Debug("rcon connection closed", "error", err)
				return
			}
		default:
			answer := "Unknown request " + strconv.FormatUint(uint64(uint32(req.typ)), 16)
			if !send(req.id, rconTypeOutput, answer) {
				return
			}
		}
	}
}

type rconRequest struct {
	id      int32
	typ     int32
	payload string
}

// Read requests by length. Vanilla's single read is sensitive to TCP packet boundaries.
func readRconRequest(in *bufio.Reader) (rconRequest, bool) {
	var head [4]byte
	if _, err := io.ReadFull(in, head[:]); err != nil {
		return rconRequest{}, false
	}
	length := int32(binary.LittleEndian.Uint32(head[:]))
	if length < rconMinRequest || length > rconMaxRequest {
		return rconRequest{}, false
	}
	frame := make([]byte, length)
	if _, err := io.ReadFull(in, frame); err != nil {
		return rconRequest{}, false
	}
	req := rconRequest{
		id:  rconInt32(frame),
		typ: rconInt32(frame[4:]),
	}
	payload := frame[min(8, len(frame)):]
	if end := bytes.IndexByte(payload, 0); end >= 0 {
		payload = payload[:end]
	}
	req.payload = string(payload)
	return req, true
}

func rconInt32(b []byte) int32 {
	if len(b) < 4 {
		return 0
	}
	return int32(binary.LittleEndian.Uint32(b[:4]))
}

func writeRcon(w io.Writer, id, typ int32, payload string) error {
	length := 8 + len(payload) + 2
	frame := make([]byte, 0, 4+length)
	var head [4]byte
	binary.LittleEndian.PutUint32(head[:], uint32(length))
	frame = append(frame, head[:]...)
	binary.LittleEndian.PutUint32(head[:], uint32(id))
	frame = append(frame, head[:]...)
	binary.LittleEndian.PutUint32(head[:], uint32(typ))
	frame = append(frame, head[:]...)
	frame = append(frame, payload...)
	frame = append(frame, 0, 0)
	_, err := w.Write(frame)
	return err
}

func writeRconOutput(w io.Writer, id int32, out string) error {
	runes := []rune(out)
	for {
		n := min(len(runes), rconMaxOutput)
		if err := writeRcon(w, id, rconTypeOutput, string(runes[:n])); err != nil {
			return err
		}
		runes = runes[n:]
		if len(runes) == 0 {
			return nil
		}
	}
}

func rconListenAddr(cfg *config.Config) (string, bool) {
	if !cfg.EnableRcon {
		return "", false
	}
	if cfg.RconPassword == "" {
		slog.Warn("rcon disabled: no password is set in server.properties")
		return "", false
	}
	if cfg.RconPort <= 0 || cfg.RconPort > 65535 {
		slog.Warn("rcon disabled: invalid port in server.properties", "port", cfg.RconPort)
		return "", false
	}
	withHost := *cfg
	if withHost.ServerIP == "" {
		withHost.ServerIP = "0.0.0.0"
	}
	return withHost.JoinAddr(cfg.RconPort), true
}

func (s *Server) listenRcon() {
	addr, ok := rconListenAddr(s.Config)
	if !ok {
		return
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		slog.Warn("could not start rcon", "addr", addr, "error", err)
		return
	}
	slog.Info("rcon listening", "addr", addr)

	var mu sync.Mutex
	clients := make(map[net.Conn]struct{})

	watching := make(chan struct{})
	defer close(watching)
	go func() {
		select {
		case <-watching:
		case <-s.stopReq:
			listener.Close()
			mu.Lock()
			for conn := range clients {
				conn.Close()
			}
			mu.Unlock()
		}
	}()
	for {
		conn, err := listener.Accept()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				slog.Warn("rcon accept failed", "error", err)
			}
			return
		}
		// Check stop and register under the same lock so shutdown sees every live connection.
		mu.Lock()
		select {
		case <-s.stopReq:
			mu.Unlock()
			conn.Close()
			return
		default:
		}
		clients[conn] = struct{}{}
		mu.Unlock()
		go func() {
			defer func() {
				mu.Lock()
				delete(clients, conn)
				mu.Unlock()
			}()
			s.ServeRcon(conn)
		}()
	}
}
