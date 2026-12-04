package server

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/golem-mc/golem/internal/server/datapack"
)

type packErrors struct {
	elems []string
}

func (p *packErrors) add(kind, id string, err error) {
	if errors.Is(err, datapack.ErrUnsupported) {
		slog.Warn("Skipping data pack file " + kind + "/" + id + ": " + err.Error())
		return
	}
	slog.Error(fmt.Sprintf(">> Errors in element %s: %s", id, err))
	p.elems = append(p.elems, kind+" "+id+": "+err.Error())
}

func (p *packErrors) err() error {
	if len(p.elems) == 0 {
		return nil
	}
	return errors.New("Failed to load registries due to errors in elements: " + strings.Join(p.elems, "; "))
}
