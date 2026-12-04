package server

func withDims(s *Server, dims []*dimension) *Server {
	s.dimsList.Store(&dims)
	return s
}
