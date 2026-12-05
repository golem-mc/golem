// Package plugin is the API a plugin is written against, modelled on Bukkit's.
package plugin

import (
	"fmt"
	"log/slog"
	"slices"
	"sync"
)

// Plugin is code built into the server.
type Plugin interface {
	// Enable starts the plugin once the worlds are loaded and before any player can join.
	Enable(Server) error
	// Disable stops the plugin before the server saves and exits.
	Disable()
}

// Loader is a Plugin that also runs before the worlds load.
type Loader interface {
	Plugin
	Load(Server) error
}

// GeneratorProvider is a Plugin that publishes world generators under ids.
type GeneratorProvider interface {
	Plugin
	// Generator answers the generator id names for the world key.
	Generator(world Key, id string) (Generator, error)
}

// Registration is a registered plugin, its name and its ordering options.
type Registration struct {
	Name   string
	Plugin Plugin
	// Depends are plugins that must be enabled first; without them this one is not enabled.
	Depends, SoftDepends, LoadBefore []string
}

// Option sets an ordering option of a Registration.
type Option func(*Registration)

// Depends names plugins this one needs, enabled before it.
func Depends(names ...string) Option {
	return func(r *Registration) { r.Depends = append(r.Depends, names...) }
}

// SoftDepends names plugins enabled before this one when they are present.
func SoftDepends(names ...string) Option {
	return func(r *Registration) { r.SoftDepends = append(r.SoftDepends, names...) }
}

// LoadBefore names plugins enabled after this one when they are present.
func LoadBefore(names ...string) Option {
	return func(r *Registration) { r.LoadBefore = append(r.LoadBefore, names...) }
}

var (
	mu         sync.Mutex
	registered []Registration
)

// Register adds p under name.
func Register(name string, p Plugin, opts ...Option) {
	mu.Lock()
	defer mu.Unlock()
	if name == "" || p == nil {
		panic("plugin: Register needs a name and a plugin")
	}
	if slices.ContainsFunc(registered, func(r Registration) bool { return r.Name == name }) {
		panic(fmt.Sprintf("plugin: %q is registered twice", name))
	}
	r := Registration{Name: name, Plugin: p}
	for _, o := range opts {
		o(&r)
	}
	registered = append(registered, r)
}

// Registered answers the plugins in the order they registered.
func Registered() []Registration {
	mu.Lock()
	defer mu.Unlock()
	return slices.Clone(registered)
}

// Info describes a plugin built into the server.
type Info struct {
	Name string
	// Module and Version are the plugin's Go module and its version.
	Module, Version string
	Enabled         bool
	// Generators reports whether the plugin is a GeneratorProvider.
	Generators bool
}

// Logger is what Server.Logger answers.
type Logger = slog.Logger
