package server

func (s *Server) TickEnded() <-chan struct{} {
	s.backstopMu.RLock()
	running := s.tickRunning
	s.backstopMu.RUnlock()
	ended := s.tickEnded.Load()
	if !running || ended == nil {
		return nil
	}
	return *ended
}
