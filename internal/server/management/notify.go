package management

import (
	"time"

	"github.com/golem-mc/golem/internal/server/player"
)

const activityInterval = 30 * time.Second

func (s *Server) notify(method string, param any) {
	n := map[string]any{"jsonrpc": "2.0", "method": "minecraft:notification/" + method}
	if param != nil {
		n["params"] = []any{param}
	}
	msg := encode(n)
	s.mu.Lock()
	conns := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		c.send(msg)
	}
}

func (s *Server) ServerStarted() {
	if s != nil {
		s.notify("server/started", nil)
	}
}

func (s *Server) ServerStopping() {
	if s != nil {
		s.notify("server/stopping", nil)
	}
}

func (s *Server) SaveStarted() {
	if s != nil {
		s.notify("server/saving", nil)
	}
}

func (s *Server) SaveCompleted() {
	if s != nil {
		s.notify("server/saved", nil)
	}
}

func (s *Server) LoginActivity() {
	if s == nil {
		return
	}
	now := s.now()
	s.mu.Lock()
	due := s.lastActivity.IsZero() || now.Sub(s.lastActivity) >= activityInterval
	if due {
		s.lastActivity = now
	}
	s.mu.Unlock()
	if due {
		s.notify("server/activity", nil)
	}
}

func (s *Server) PlayerJoined(p player.Profile) {
	if s != nil {
		s.notify("players/joined", playerOut{p.UUID, p.Name})
	}
}

func (s *Server) PlayerLeft(p player.Profile) {
	if s != nil {
		s.notify("players/left", playerOut{p.UUID, p.Name})
	}
}

func (s *Server) Heartbeat() {
	if s != nil {
		s.notify("server/status", s.state())
	}
}

func (s *Server) SetHeartbeat(seconds int) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.heartbeatLocked(seconds)
}

func (s *Server) heartbeatLocked(seconds int) {
	if s.stopBeat != nil {
		close(s.stopBeat)
		s.stopBeat = nil
	}
	if seconds <= 0 || s.closed {
		return
	}
	stop := make(chan struct{})
	s.stopBeat = stop
	go func() {
		t := time.NewTicker(time.Duration(seconds) * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				s.Heartbeat()
			case <-stop:
				return
			}
		}
	}()
}

func (s *Server) AllowlistAdded(p player.Profile) {
	if s != nil {
		s.notify("allowlist/added", playerOut{p.UUID, p.Name})
	}
}

func (s *Server) AllowlistRemoved(p player.Profile) {
	if s != nil {
		s.notify("allowlist/removed", playerOut{p.UUID, p.Name})
	}
}

func (s *Server) OperatorAdded(op Operator) {
	if s != nil {
		s.notify("operators/added", operatorOutOf(op))
	}
}

func (s *Server) OperatorRemoved(op Operator) {
	if s != nil {
		s.notify("operators/removed", operatorOutOf(op))
	}
}

func (s *Server) PlayerBanned(b UserBan) {
	if s != nil {
		s.notify("bans/added", userBanOutOf(b))
	}
}

func (s *Server) PlayerUnbanned(p player.Profile) {
	if s != nil {
		s.notify("bans/removed", playerOut{p.UUID, p.Name})
	}
}

func (s *Server) IPBanned(b IPBan) {
	if s != nil {
		s.notify("ip_bans/added", ipBanOutOf(b))
	}
}

func (s *Server) IPUnbanned(ip string) {
	if s != nil {
		s.notify("ip_bans/removed", ip)
	}
}
