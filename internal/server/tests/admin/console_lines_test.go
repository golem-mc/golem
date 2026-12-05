package admin

import (
	"bytes"
	"github.com/golem-mc/golem/internal/server/servertest"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/console"
)

func captureConsole(t *testing.T) *logBuffer {
	t.Helper()
	logs := &logBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(console.NewLogHandler(logs, slog.LevelDebug, false)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return logs
}

func TestConsoleJoinAndLeaveLines(t *testing.T) {
	logs := captureConsole(t)

	cfg := config.Default()
	cfg.OnlineMode = false
	_, c := servertest.Join(t, cfg, "Tester")
	c.Disconnect()

	got := logs.String()
	joined := regexp.MustCompile(`\[Server thread/INFO\]: Tester\[/127\.0\.0\.1:\d+\] logged in with entity id 1 at \(0\.5, 64\.0, 0\.5\)`)
	if !joined.MatchString(got) {
		t.Errorf("the log lacks the vanilla join line:\n%s", got)
	}
	for _, want := range []string{
		"[Server thread/INFO]: System chat: Tester joined the game",
		"[Server thread/INFO]: Tester lost connection: Disconnected",
		"[Server thread/INFO]: System chat: Tester left the game",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the log lacks %q:\n%s", want, got)
		}
	}
}

func TestConsoleStartupLines(t *testing.T) {
	logs := captureConsole(t)

	cfg := config.Default()
	servertest.Start(t, cfg)

	got := logs.String()
	for _, want := range []string{
		"[Server thread/INFO]: Starting minecraft server version 26.3",
		`[Server thread/INFO]: Preparing level "` + cfg.LevelName + `"`,
		"[Server thread/INFO]: Selecting global world spawn...",
		"[Server thread/INFO]: Loading 0 persistent chunks...",
		"[Server thread/INFO]: Preparing spawn area: 100%",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the log lacks %q:\n%s", want, got)
		}
	}
	elapsed := regexp.MustCompile(`\[Server thread/INFO\]: Time elapsed: \d+ ms`)
	if !elapsed.MatchString(got) {
		t.Errorf("the log lacks the vanilla time elapsed line:\n%s", got)
	}
	done := regexp.MustCompile(`\[Server thread/INFO\]: Done \(\d+\.\d{3}s\)! For help, type "help"`)
	if !done.MatchString(got) {
		t.Errorf("the log lacks the vanilla done line:\n%s", got)
	}
}

func TestConsoleSaveAllLines(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	srv, _ := servertest.Start(t, cfg)

	var out bytes.Buffer
	con := console.New(strings.NewReader("save-all\n"), &out, io.Discard, srv)
	con.Serve()

	got := out.String()
	for _, want := range []string{
		"[Server thread/INFO]: Saving the game (this may take a moment!)",
		"[Server thread/INFO]: Saved the game",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the console wrote %q, want it to carry %q", got, want)
		}
	}
}
