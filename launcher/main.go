// Command golem-launcher runs the server with the plugins launcher.json names.
package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"runtime/debug"
)

const serverModule = "github.com/golem-mc/golem"

var version string

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := execute(ctx, os.Args[1:], os.Stdout, os.Stderr, stop)
	var ue usageError
	switch {
	case errors.As(err, &ue):
		os.Exit(2)
	case err != nil:
		os.Exit(1)
	}
}

func ownVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && isPinned(info.Main.Version) {
		return info.Main.Version
	}
	return ""
}
