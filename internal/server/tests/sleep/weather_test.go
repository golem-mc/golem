package sleep

import (
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

func expectWeatherEvent(srv *server.Server, t *testing.T, c *servertest.Client, n int, event uint8) servertest.WeatherEvent {
	t.Helper()
	var found servertest.WeatherEvent
	if c.ReadTicks(srv, n, func(packetID int32, data []byte) bool {
		if packetID == protocol.IDPlayGameEvent {
			r := protocol.NewReader(data)
			got := servertest.WeatherEvent{Event: r.ReadU8(), Value: r.ReadF32()}
			if got.Event == event {
				found = got
				return true
			}
		}
		return false
	}) {
		return found
	}
	t.Fatalf("no game event %d arrived within %d ticks", event, n)
	return servertest.WeatherEvent{}
}

func readWeather(srv *server.Server, t *testing.T, c *servertest.Client, n int) []servertest.WeatherEvent {
	t.Helper()
	var events []servertest.WeatherEvent
	if c.ReadTicks(srv, 100, func(packetID int32, data []byte) bool {
		if packetID != protocol.IDPlayGameEvent {
			return false
		}
		r := protocol.NewReader(data)
		e := servertest.WeatherEvent{Event: r.ReadU8(), Value: r.ReadF32()}
		switch e.Event {
		case protocol.GameEventBeginRaining, protocol.GameEventEndRaining,
			protocol.GameEventRainLevel, protocol.GameEventThunderLevel:
			events = append(events, e)
		}
		return len(events) == n
	}) {
		return events
	}
	t.Fatalf("got %d weather events, want %d: %v", len(events), n, events)
	return nil
}

func fadeLevels(from float32, up bool) []float32 {
	var levels []float32
	for l := from; ; {
		if up {
			l += 0.01
		} else {
			l -= 0.01
		}
		l = min(max(l, 0), 1)
		levels = append(levels, l)
		if l == 0 || l == 1 {
			return levels
		}
	}
}

func fadeEvents(rain []float32, thunder []float32, up bool) []servertest.WeatherEvent {
	var events []servertest.WeatherEvent
	was := !up
	for i, r := range rain {
		events = append(events, servertest.WeatherEvent{Event: protocol.GameEventRainLevel, Value: r})
		var th float32
		if thunder != nil {
			th = thunder[i]
			events = append(events, servertest.WeatherEvent{Event: protocol.GameEventThunderLevel, Value: th})
		}
		if now := float64(r) > 0.2; now != was {
			flip := uint8(protocol.GameEventEndRaining)
			if now {
				flip = protocol.GameEventBeginRaining
			}
			events = append(events, servertest.WeatherEvent{Event: flip, Value: 0},
				servertest.WeatherEvent{Event: protocol.GameEventRainLevel, Value: r},
				servertest.WeatherEvent{Event: protocol.GameEventThunderLevel, Value: th})
			was = now
		}
	}
	return events
}

func tickWeather(srv *server.Server, n int) {
	for range n {
		srv.TickWeather()
	}
}

func compareWeather(t *testing.T, got, want []servertest.WeatherEvent) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d weather events, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("weather event %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestRainFadesInAndOut(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	srv.StopTick()

	c.ChatCommand("weather rain 6000")
	c.ExpectCommandFeedback("commands.weather.set.rain")
	if !srv.Raining() {
		t.Fatal("the world is not raining after /weather rain")
	}
	up := fadeLevels(0, true)
	for i, want := range map[int]float32{0: 0.01, 4: 0.049999997, 19: 0.20000002, 99: 0.99999934, 100: 1} {
		if up[i] != want {
			t.Fatalf("fade step %d = %v, vanilla sent %v", i, up[i], want)
		}
	}
	tickWeather(srv, len(up)+5)
	compareWeather(t, readWeather(srv, t, c, len(up)+3), fadeEvents(up, nil, true))
	if extra := servertest.DrainWeather(c, srv, 0); len(extra) != 0 {
		t.Errorf("a settled rain sent %v", extra)
	}

	c.ChatCommand("weather clear 6000")
	c.ExpectCommandFeedback("commands.weather.set.clear")
	down := fadeLevels(1, false)
	if down[80] != 0.19000068 || down[99] != 6.7055225e-07 {
		t.Fatalf("fade down steps 80, 99 = %v, %v; vanilla sent 0.19000068, 6.7055225e-07", down[80], down[99])
	}
	tickWeather(srv, len(down)+5)
	compareWeather(t, readWeather(srv, t, c, len(down)+3), fadeEvents(down, nil, false))
	if srv.Raining() {
		t.Error("the world is still raining after /weather clear")
	}
	c.Disconnect()
}

func TestWeatherCycleEndsTheRain(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	c.ChatCommand("weather rain 40")
	c.ExpectCommandFeedback("commands.weather.set.rain")
	expectWeatherEvent(srv, t, c, 100, protocol.GameEventBeginRaining)
	expectWeatherEvent(srv, t, c, 100, protocol.GameEventRainLevel)

	if !srv.Raining() {
		t.Fatal("the world is not raining after /weather rain")
	}
	expectWeatherEvent(srv, t, c, 160, protocol.GameEventEndRaining)
	if srv.Raining() {
		t.Error("the world is still raining after the rain ran out")
	}
	c.Disconnect()
}

func TestWeatherSurvivesARestart(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	c.ChatCommand("weather rain 12345")
	c.ExpectCommandFeedback("commands.weather.set.rain")
	expectWeatherEvent(srv, t, c, 100, protocol.GameEventBeginRaining)
	expectWeatherEvent(srv, t, c, 100, protocol.GameEventRainLevel)

	srv.Shutdown()
	root := servertest.ReadSavedFile(t, filepath.Join(cfg.LevelName, "data", "minecraft", "weather.dat"), "data")
	if got, ok := nbt.Get[nbt.Byte](root, "raining"); !ok || got != 1 {
		t.Errorf("weather.dat raining = %v, %v; want 1", got, ok)
	}
	rainTime, ok := nbt.Get[nbt.Int](root, "rain_time")
	if !ok || rainTime < 1 || rainTime > 12345 {
		t.Errorf("weather.dat rain_time = %v, %v; want the countdown the command set", rainTime, ok)
	}
	if _, ok := nbt.Get[nbt.Byte](servertest.ReadSavedFile(t, filepath.Join(cfg.LevelName, "level.dat"), "Data"), "raining"); ok {
		t.Error("level.dat carries a raining byte, want the weather out of it")
	}

	restarted := *cfg
	srv2, connect2 := servertest.Start(t, &restarted)
	if !srv2.Raining() {
		t.Error("the restarted world is not raining")
	}
	again := connect2()
	again.Login("Testificate")
	again.Configure()
	sawBegin := false
	rainLevel := float32(-1)
	again.ReadJoin(func(packetID int32, data []byte) {
		if packetID != protocol.IDPlayGameEvent {
			return
		}
		r := protocol.NewReader(data)
		switch r.ReadU8() {
		case protocol.GameEventBeginRaining:
			sawBegin = true
		case protocol.GameEventRainLevel:
			rainLevel = r.ReadF32()
		}
	})
	if !sawBegin {
		t.Error("the restarted world never told the joining client it was raining")
	}
	if rainLevel != 1 {
		t.Errorf("the restarted world rejoined the rain at level %v, want 1", rainLevel)
	}
	again.Disconnect()
}
