package lifecycle

import (
	"sync"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestShutdownTwice(t *testing.T) {
	cfg := config.Default()
	cfg.OnlineMode = false
	srv := servertest.NewTestServer(t, cfg)

	var wg sync.WaitGroup
	for range 2 {
		wg.Go(srv.Shutdown)
	}
	wg.Wait()
	srv.Shutdown()
}
