package command

import (
	"errors"
	"os"
	"path/filepath"
	"runtime/trace"
	"sync"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
)

// Deliberate difference from vanilla, the recording is a runtime execution trace, not a JFR file.
var JfrCommand = Command{
	Name:  "jfr",
	Level: PermLevelOwners,
	Build: jfrNode,
	Run:   runJfr,
}

const (
	jfrStartedKey     = "commands.jfr.started"
	jfrStartFailedKey = "commands.jfr.start.failed"
	jfrStoppedKey     = "commands.jfr.stopped"
	jfrDumpFailedKey  = "commands.jfr.dump.failed"
	jfrTimeLayout     = "2006-01-02-150405"
)

var errJfrNotRunning = errors.New("Not currently profiling") //nolint:staticcheck // vanilla text

var jfrRun struct {
	sync.Mutex
	file *os.File
	dir  string
}

func jfrNode() *Node {
	return &Node{Type: NodeLiteral, Name: "jfr", Required: PermLevelOwners, Children: []*Node{
		{Type: NodeLiteral, Name: "start", Executable: true},
		{Type: NodeLiteral, Name: "stop", Executable: true},
	}}
}

func runJfr(src Source, input string, args []string) error {
	if len(args) == 0 {
		return nil
	}
	switch args[0] {
	case "start":
		if err := startJfr(src.ServerDir()); err != nil {
			src.Debug("jfr start failed", "error", err)
			return refuse(src, jfrStartFailedKey)
		}
		return src.Feedback(jfrStartedKey)
	case "stop":
		path, err := stopJfr()
		if err != nil {
			return refuse(src, jfrDumpFailedKey, protocol.Text{Text: err.Error()})
		}
		rel := path
		if base, err := filepath.Abs(src.ServerDir()); err == nil {
			if r, err := filepath.Rel(base, path); err == nil {
				rel = r
			}
		}
		return src.Feedback(jfrStoppedKey, protocol.Text{
			Text:      rel,
			Underline: true,
			ClickCopy: path,
			HoverText: &protocol.Text{Translate: "chat.copy.click"},
		})
	}
	return nil
}

func startJfr(dir string) error {
	jfrRun.Lock()
	defer jfrRun.Unlock()
	if jfrRun.file != nil {
		return os.ErrExist
	}
	debug := filepath.Join(dir, "debug")
	if err := os.MkdirAll(debug, 0o755); err != nil {
		return err
	}
	abs, err := filepath.Abs(filepath.Join(debug, "server-"+time.Now().Format(jfrTimeLayout)+".trace"))
	if err != nil {
		return err
	}
	f, err := os.Create(abs)
	if err != nil {
		return err
	}
	if err := trace.Start(f); err != nil {
		_ = f.Close()
		_ = os.Remove(abs)
		return err
	}
	jfrRun.file, jfrRun.dir = f, dir
	return nil
}

func stopJfr() (string, error) {
	jfrRun.Lock()
	defer jfrRun.Unlock()
	f := jfrRun.file
	if f == nil {
		return "", errJfrNotRunning
	}
	jfrRun.file, jfrRun.dir = nil, ""
	trace.Stop()
	return f.Name(), f.Close()
}

func StopJfrOnExit(dir string) {
	jfrRun.Lock()
	mine := jfrRun.file != nil && jfrRun.dir == dir
	jfrRun.Unlock()
	if mine {
		_, _ = stopJfr()
	}
}
