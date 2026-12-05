package console

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
)

type loggingHost struct {
	session *Session
	stopped chan struct{}
}

func (h *loggingHost) log(line string) {
	_, _ = h.session.LogWriter().Write([]byte(line + "\n"))
}

func (h *loggingHost) RunLine(line string) []protocol.Text {
	h.log("ran " + line)
	return []protocol.Text{{Text: "done"}}
}

func (h *loggingHost) Suggest(text string) (int, []string) {
	h.log("suggested " + text)
	return 1, []string{"stop"}
}

func (h *loggingHost) Stop() {
	h.log("shutting down")
	close(h.stopped)
}

func servedWithin(t *testing.T, input string) (*loggingHost, string) {
	t.Helper()
	var out bytes.Buffer
	host := &loggingHost{stopped: make(chan struct{})}
	s := newSession(strings.NewReader(input), &out, io.Discard, host, true)
	host.session = s
	done := make(chan struct{})
	go func() {
		s.serveEditing()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("the console hung on input %q", input)
	}
	return host, out.String()
}

func TestACommandThatLogsDoesNotHangTheConsole(t *testing.T) {
	_, out := servedWithin(t, "stop\r")
	if !strings.Contains(out, "ran stop") || !strings.Contains(out, "done") {
		t.Errorf("the console printed %q, want the command's log line and its answer", out)
	}
}

func TestCtrlCStopsTheServerFromATerminal(t *testing.T) {
	host, _ := servedWithin(t, "\x03")
	select {
	case <-host.stopped:
	default:
		t.Error("Ctrl-C did not stop the server")
	}
}

func TestTabCompletionThatLogsDoesNotHang(t *testing.T) {
	servedWithin(t, "st\t")
}
