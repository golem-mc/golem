package pluginruntime

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/plugin"
)

type Host struct {
	api          plugin.Server
	runtime      *Runtime
	registration plugin.Registration
	enabled      atomic.Bool
	closed       atomic.Bool
	done         chan struct{}
	events       pluginEvents
	scheduler    pluginScheduler
	services     pluginServices
	permissions  pluginPermissions
	ownedMu      sync.Mutex
	owned        []func()
}

type Runtime struct {
	current       atomic.Int64
	tickGoroutine atomic.Uintptr
	hosts         []*Host
	order         []*Host
	bus           pluginBus
	tasks         pluginTasks
	services      pluginServiceRegistry
	channels      pluginChannels
	permissions   permissionRegistry
	callsMu       sync.Mutex
	calls         []tickCall
	callsPending  atomic.Bool
	callsQueued   chan struct{}
	stopped       chan struct{}
	disableOnce   sync.Once
	connections   connectionTasks
	bindEvent     func(plugin.Event, plugin.Server) func()
}

func New(registrations []plugin.Registration, adapter func(*Host) plugin.Server) *Runtime {
	r := &Runtime{stopped: make(chan struct{}), callsQueued: make(chan struct{}, 1)}
	byName := make(map[string]*Host)
	for _, reg := range registrations {
		if reg.Plugin == nil || reg.Name == "" || reg.Name == "." || reg.Name == ".." || strings.ContainsAny(reg.Name, `/\\`) || byName[reg.Name] != nil {
			slog.Error("Invalid plugin registration", "plugin", reg.Name)
			continue
		}
		h := &Host{runtime: r, registration: reg, done: make(chan struct{})}
		h.api = adapter(h)
		h.events.host, h.scheduler.host, h.services.host = h, h, h
		h.permissions.host = h
		byName[reg.Name] = h
		r.hosts = append(r.hosts, h)
	}
	return r
}

func (r *Runtime) Any() bool { return r != nil && len(r.hosts) != 0 }

func (r *Runtime) Load() {
	byName := make(map[string]*Host, len(r.hosts))
	for _, h := range r.hosts {
		byName[h.Name()] = h
	}
	pending := slices.Clone(r.hosts)
ordering:
	for len(pending) > 0 {
		for _, h := range pending {
			reg := h.registration
			missing, waiting := "", false
			for _, name := range reg.Depends {
				d := byName[name]
				if d == nil || d.closed.Load() {
					missing = name
					break
				}
				waiting = waiting || slices.Contains(pending, d)
			}
			if missing == "" {
				for _, name := range reg.SoftDepends {
					waiting = waiting || slices.Contains(pending, byName[name])
				}
				for _, other := range pending {
					waiting = waiting || slices.Contains(other.registration.LoadBefore, reg.Name)
				}
				if waiting {
					continue
				}
			}
			pending = slices.DeleteFunc(pending, func(p *Host) bool { return p == h })
			if missing != "" {
				h.Logger().Error("Missing plugin dependency", "dependency", missing)
				h.cleanup()
				continue ordering
			}
			if loader, ok := reg.Plugin.(plugin.Loader); ok {
				if err := h.guard(func() error { return loader.Load(h.api) }); err != nil {
					h.Logger().Error("Error loading plugin", "error", err)
					h.cleanup()
					continue ordering
				}
			}
			r.order = append(r.order, h)
			continue ordering
		}
		for _, h := range pending {
			h.Logger().Error("Plugin dependency cycle")
			h.cleanup()
		}
		break
	}
}

func (r *Runtime) Enable() {
	for _, h := range r.order {
		missing := false
		for _, name := range h.registration.Depends {
			for _, d := range r.hosts {
				if d.Name() == name && !d.enabled.Load() {
					missing = true
				}
			}
		}
		if missing {
			h.Logger().Error("Plugin dependency failed to enable")
			h.cleanup()
			continue
		}
		if err := h.guard(func() error { return h.registration.Plugin.Enable(h.api) }); err != nil {
			if errors.Is(err, plugin.ErrNameTaken) {
				h.Logger().Warn("Command name taken; registered under plugin prefix", "error", err)
			} else {
				h.Logger().Error("Error enabling plugin", "error", err)
				h.cleanup()
				continue
			}
		}
		h.enabled.Store(true)
		if r.bus.has(PluginEnable) {
			r.bus.fire(&plugin.PluginEnableEvent{Plugin: h.info()})
		}
	}
	if r.bus.has(ServerLoad) {
		r.bus.fire(&plugin.ServerLoadEvent{})
	}
}

func (r *Runtime) Disable() {
	r.disableOnce.Do(func() {
		defer r.stopCalls()
		for _, h := range slices.Backward(r.order) {
			if h.enabled.Load() {
				if r.bus.has(PluginDisable) {
					r.bus.fire(&plugin.PluginDisableEvent{Plugin: h.info()})
				}
				if err := h.guard(func() error { h.registration.Plugin.Disable(); return nil }); err != nil {
					h.Logger().Error("Error disabling plugin", "error", err)
				}
			}
			h.cleanup()
		}
		r.tasks.stop()
	})
}

func (h *Host) cleanup() {
	if !h.closed.CompareAndSwap(false, true) {
		return
	}
	close(h.done)
	h.enabled.Store(false)
	steps := []func(){h.events.remove, h.scheduler.cancelAll, h.services.remove, h.removeChannels, h.permissions.remove}
	h.ownedMu.Lock()
	owned := h.owned
	h.owned = nil
	h.ownedMu.Unlock()
	slices.Reverse(owned)
	steps = append(steps, owned...)
	for _, step := range steps {
		if err := h.guard(func() error { step(); return nil }); err != nil {
			h.Logger().Error("Error releasing plugin resources", "error", err)
		}
	}
}

func (h *Host) Own(release func()) {
	h.ownedMu.Lock()
	if h.closed.Load() {
		h.ownedMu.Unlock()
		release()
		return
	}
	h.owned = append(h.owned, release)
	h.ownedMu.Unlock()
}

func (h *Host) Done() <-chan struct{} { return h.done }

func (h *Host) guard(fn func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = Recovered(p)
		}
	}()
	return fn()
}

type PanicError struct {
	Value any
	stack []byte
}

func Recovered(p any) *PanicError { return &PanicError{Value: p, stack: debug.Stack()} }

func (e *PanicError) Error() string { return fmt.Sprintf("panic: %v", e.Value) }

func (e *PanicError) Stack() string { return string(e.stack) }

func (h *Host) Logger() *slog.Logger { return slog.Default().With("plugin", h.Name()) }

func (h *Host) Name() string { return h.registration.Name }

func (h *Host) DataDir() string {
	dir := filepath.Join("plugins", h.Name())
	if err := os.MkdirAll(dir, 0755); err != nil {
		h.Logger().Error("Create plugin data directory", "error", err)
	}
	return dir
}
func (h *Host) info() plugin.Info {
	info := plugin.Info{Name: h.Name(), Enabled: h.enabled.Load()}
	_, info.Generators = h.registration.Plugin.(plugin.GeneratorProvider)
	t := reflect.TypeOf(h.registration.Plugin)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if build, ok := debug.ReadBuildInfo(); ok {
		modules := append([]*debug.Module{&build.Main}, build.Deps...)
		for _, m := range modules {
			if (t.PkgPath() == m.Path || strings.HasPrefix(t.PkgPath(), m.Path+"/")) && len(m.Path) > len(info.Module) {
				info.Module, info.Version = m.Path, m.Version
			}
		}
	}
	return info
}

func (h *Host) Plugins() []plugin.Info { return h.runtime.Plugins() }

func (r *Runtime) Plugins() []plugin.Info {
	if r == nil {
		return nil
	}
	infos := make([]plugin.Info, 0, len(r.hosts))
	for _, p := range r.hosts {
		infos = append(infos, p.info())
	}
	return infos
}

func (h *Host) Generator(world plugin.Key, spec string) (plugin.Generator, error) {
	name, id, _ := strings.Cut(spec, ":")
	for _, p := range h.runtime.hosts {
		if !strings.EqualFold(p.Name(), name) {
			continue
		}
		gp, ok := p.registration.Plugin.(plugin.GeneratorProvider)
		if !ok {
			return nil, fmt.Errorf("plugin %s provides no generators", p.Name())
		}
		if !p.enabled.Load() {
			return nil, fmt.Errorf("plugin %s is not enabled", p.Name())
		}
		g, err := gp.Generator(world, id)
		if err == nil && g == nil {
			return nil, fmt.Errorf("plugin %s has no generator %q", p.Name(), id)
		}
		return g, err
	}
	return nil, fmt.Errorf("no plugin named %q", name)
}

func (h *Host) Events() plugin.Events { return &h.events }

func (h *Host) Scheduler() plugin.Scheduler { return &h.scheduler }

func (h *Host) Services() plugin.Services { return &h.services }

func (r *Runtime) Current() int64 { return r.current.Load() }

func (r *Runtime) StartTick() {
	r.tickGoroutine.Store(getg())
	r.current.Add(1)
	r.runConnections()
	r.runTasks()
	if r.Has(ServerTickStart) {
		r.Fire(&plugin.ServerTickStartEvent{Tick: r.Current()})
	}
	r.drainCalls()
}

func (r *Runtime) BindTick() { r.tickGoroutine.Store(getg()) }

func (r *Runtime) OnTick() bool { return r.tickGoroutine.Load() == getg() }

func (r *Runtime) Has(id int) bool { return r.bus.has(id) }

func (r *Runtime) Fire(event plugin.Event) { r.bus.fire(event) }

func (r *Runtime) BindEvents(bind func(plugin.Event, plugin.Server) func()) { r.bindEvent = bind }
