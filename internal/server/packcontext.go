package server

import "github.com/golem-mc/golem/internal/server/datapack"

func loadPackContextProviders(dirs []string, skip func(file string, err error)) (ints, floats map[string][]byte, err error) {
	if ints, err = datapack.LoadResources(dirs, "context_int_provider", skip); err != nil {
		return nil, nil, err
	}
	floats, err = datapack.LoadResources(dirs, "context_float_provider", skip)
	return ints, floats, err
}
