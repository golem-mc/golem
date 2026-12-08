package blocks

import (
	"slices"
	"sync"
	"testing"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

type jukeboxEventRecorder struct {
	mu     sync.Mutex
	events []plugin.Key
	pos    plugin.Vec3
}

func (r *jukeboxEventRecorder) Enable(s plugin.Server) error {
	playKey := plugin.MinecraftKey("jukebox_play")
	stopKey := plugin.MinecraftKey("jukebox_stop_play")
	plugin.Listen(s, func(e *plugin.GenericGameEvent) {
		if e.Pos != r.pos || (e.Event != playKey && e.Event != stopKey) {
			return
		}
		r.mu.Lock()
		r.events = append(r.events, e.Event)
		r.mu.Unlock()
	})
	return nil
}

func (*jukeboxEventRecorder) Disable() {}

func (r *jukeboxEventRecorder) drain() []plugin.Key {
	r.mu.Lock()
	defer r.mu.Unlock()
	got := slices.Clone(r.events)
	r.events = r.events[:0]
	return got
}

func TestJukeboxEmitsPlayAndStopGameEvents(t *testing.T) {
	t.Parallel()
	const (
		name    = "Listener"
		x, y, z = 3, 64, 0
	)
	rec := &jukeboxEventRecorder{pos: plugin.Vec3{X: x + 0.5, Y: y + 0.5, Z: z + 0.5}}
	srv := servertest.NewTestServerWithPlugins(t, servertest.BlockTestConfig(), []plugin.Registration{
		{Name: "jukebox_events", Plugin: rec},
	}, servertest.OpsListing(t, name))
	c := servertest.DialServer(t, srv)
	c.JoinAs(name)
	c.Settle()
	servertest.HoldTicks(t, srv)

	whileFrozen := func(fn func()) {
		srv.SetTickFrozen(true)
		servertest.ReleaseTicks(t, srv)
		fn()
		c.Settle()
		servertest.HoldTicks(t, srv)
		srv.SetTickFrozen(false)
	}

	playKey := plugin.MinecraftKey("jukebox_play")
	stopKey := plugin.MinecraftKey("jukebox_stop_play")

	srv.SetBlock(x, y, z, registry.BlockStates["minecraft:jukebox"])
	srv.GiveSlot(name, player.HotbarSlot, servertest.ItemStack(t, "minecraft:music_disc_cat", 1))
	whileFrozen(func() { c.UseBlock(x, y, z) })
	servertest.RunTicks(t, srv, 21)
	if got := rec.drain(); !slices.Equal(got, []plugin.Key{playKey, playKey}) {
		t.Fatalf("after 21 ticks of playback: events = %v, want [%s %s]", got, playKey, playKey)
	}

	whileFrozen(func() { c.UseBlock(x, y, z) })
	if got := rec.drain(); !slices.Equal(got, []plugin.Key{stopKey}) {
		t.Fatalf("after ejecting disc: events = %v, want [%s]", got, stopKey)
	}

	whileFrozen(func() { c.UseBlock(x, y, z) })
	whileFrozen(func() { c.BreakBlock(x, y, z) })
	if got := rec.drain(); !slices.Equal(got, []plugin.Key{stopKey}) {
		t.Fatalf("after breaking playing jukebox: events = %v, want [%s]", got, stopKey)
	}

	song, ok := registry.JukeboxSongOf("minecraft:11")
	if !ok {
		t.Fatal("the registry has no 11 song")
	}
	whileFrozen(func() {
		servertest.Setblock(t, c, x, y, z, servertest.JukeboxCommand("11", song.LengthTicks+19))
	})
	rec.drain()
	servertest.RunTicks(t, srv, 2)
	if got := rec.drain(); !slices.Equal(got, []plugin.Key{stopKey}) {
		t.Fatalf("after song finished: events = %v, want [%s]", got, stopKey)
	}
}
