package server

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
)

// Expire query tokens after 30 seconds. Vanilla's clock mismatch prevents expiry.
const queryChallengeLife = 30 * time.Second

const maxQueryChallenges = 1 << 16

type queryChallenge struct {
	ident  [4]byte
	token  int32
	minted time.Time
	seq    uint64
}

type queryMint struct {
	addr   netip.AddrPort
	minted time.Time
	seq    uint64
}

type queryChallengeBook struct {
	byAddr map[netip.AddrPort]queryChallenge
	order  []queryMint
	mints  uint64

	now func() time.Time
}

func newQueryChallengeBook() *queryChallengeBook {
	return &queryChallengeBook{byAddr: make(map[netip.AddrPort]queryChallenge)}
}

func (b *queryChallengeBook) clock() time.Time {
	if b.now != nil {
		return b.now()
	}
	return time.Now()
}

func (b *queryChallengeBook) mint(addr netip.AddrPort, ident [4]byte, token int32) {
	now := b.clock()
	b.expire(now)
	if _, ok := b.byAddr[addr]; !ok && len(b.byAddr) >= maxQueryChallenges {
		b.dropOldest()
	}
	b.mints++
	b.byAddr[addr] = queryChallenge{ident: ident, token: token, minted: now, seq: b.mints}
	b.order = append(b.order, queryMint{addr: addr, minted: now, seq: b.mints})
	if len(b.order) >= 2*maxQueryChallenges {
		live := make([]queryMint, 0, len(b.byAddr))
		for _, m := range b.order {
			if b.current(m) {
				live = append(live, m)
			}
		}
		b.order = live
	}
}

func (b *queryChallengeBook) lookup(addr netip.AddrPort) (queryChallenge, bool) {
	challenge, ok := b.byAddr[addr]
	if !ok || b.clock().Sub(challenge.minted) >= queryChallengeLife {
		return queryChallenge{}, false
	}
	return challenge, true
}

func (b *queryChallengeBook) current(m queryMint) bool {
	challenge, ok := b.byAddr[m.addr]
	return ok && challenge.seq == m.seq
}

func (b *queryChallengeBook) expire(now time.Time) {
	for len(b.order) > 0 && now.Sub(b.order[0].minted) >= queryChallengeLife {
		if m := b.order[0]; b.current(m) {
			delete(b.byAddr, m.addr)
		}
		b.order = b.order[1:]
	}
}

func (b *queryChallengeBook) dropOldest() {
	for len(b.order) > 0 {
		m := b.order[0]
		b.order = b.order[1:]
		if b.current(m) {
			delete(b.byAddr, m.addr)
			return
		}
	}
}

func (s *Server) startQuery() {
	if !s.Config.EnableQuery {
		return
	}
	port := s.Config.QueryPort
	if port < 1 || port > 65535 { // vanilla: QueryThreadGs4.create
		slog.Warn("invalid query port, queries disabled", "port", port)
		return
	}
	addr, err := net.ResolveUDPAddr("udp", s.Config.JoinAddr(port))
	if err != nil {
		slog.Warn("could not start the query listener", "error", err)
		return
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		slog.Warn("could not start the query listener", "error", err)
		return
	}
	s.queryConn = conn
	slog.Info("query running", "addr", conn.LocalAddr())
	go s.ServeQuery(conn)
}

func (s *Server) stopQuery() {
	if s.queryConn != nil {
		_ = s.queryConn.Close()
	}
}

func (s *Server) ServeQuery(conn *net.UDPConn) {
	hostIP := s.queryHostIP()
	buf := make([]byte, 1460)
	for {
		n, addr, err := conn.ReadFromUDP(buf)
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				slog.Warn("query listener read failed", "error", err)
			}
			return
		}
		s.answerQuery(conn, addr, buf[:n], hostIP)
	}
}

func (s *Server) queryHostIP() string {
	if ip := s.Config.ServerIP; ip != "" && ip != "0.0.0.0" {
		return ip
	}
	hostname, err := os.Hostname()
	if err != nil {
		return "0.0.0.0"
	}
	addrs, err := net.LookupHost(hostname)
	if err != nil || len(addrs) == 0 {
		return "0.0.0.0"
	}
	return addrs[0]
}

func (s *Server) answerQuery(conn *net.UDPConn, addr *net.UDPAddr, data []byte, hostIP string) {
	req, ok := protocol.ParseQueryRequest(data)
	if !ok {
		return
	}
	switch req.Type {
	case protocol.QueryHandshake:
		token := queryToken()
		s.queryMu.Lock()
		s.queryChallenges.mint(addr.AddrPort(), req.Session, token)
		s.queryMu.Unlock()
		_, _ = conn.WriteToUDP(protocol.QueryHandshakeReply(req.Session, token), addr)
	case protocol.QueryStat:
		s.queryMu.Lock()
		challenge, ok := s.queryChallenges.lookup(addr.AddrPort())
		s.queryMu.Unlock()
		if !ok || challenge.token != req.Challenge {
			return
		}
		profiles := s.onlineProfiles()
		names := make([]string, len(profiles))
		for i, profile := range profiles {
			names[i] = profile.Name
		}
		status := protocol.QueryStatus{
			MOTD:    s.motd.Load().Plain(),
			Map:     s.Config.LevelName,
			Online:  len(profiles),
			Max:     int(s.maxPlayers.Load()),
			Port:    s.Config.ServerPort,
			HostIP:  hostIP,
			Players: names,
		}
		var reply []byte
		if req.Full {
			reply = protocol.QueryFullStatReply(challenge.ident, status)
		} else {
			reply = protocol.QueryBasicStatReply(challenge.ident, status)
		}
		_, _ = conn.WriteToUDP(reply, addr)
	}
}

func queryToken() int32 {
	var b [4]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never returns an error
	return int32(binary.BigEndian.Uint32(b[:]) & 0xFFFFFF)
}
