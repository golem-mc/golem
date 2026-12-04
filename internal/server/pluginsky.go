package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type playerSky struct {
	time    *playerTime
	weather *playerWeather
}

type playerTime struct {
	ticks    int64
	relative bool
}

type playerWeather struct{ raining bool }

func (c *client) updateSky(change func(*playerSky)) {
	var s playerSky
	if old := c.sky.Load(); old != nil {
		s = *old
	}
	change(&s)
	if s == (playerSky{}) {
		c.sky.Store(nil)
		return
	}
	c.sky.Store(&s)
}

func (c *client) skyFilter(id int32, data []byte) ([]byte, bool) {
	s := c.sky.Load()
	if s == nil {
		return data, true
	}
	switch {
	case id == protocol.IDPlayUpdateTime && s.time != nil:
		return c.playerTimePayload(*s.time), true
	case id == protocol.IDPlayGameEvent && s.weather != nil && len(data) > 0:
		switch data[0] {
		case protocol.GameEventBeginRaining, protocol.GameEventEndRaining,
			protocol.GameEventRainLevel, protocol.GameEventThunderLevel:
			return nil, false
		}
	}
	return data, true
}

func (c *client) playerTimePayload(t playerTime) []byte {
	age, views := c.srv.world.ClockViews(world.OverworldClock)
	var b protocol.Buffer
	b.PutI64(age)
	b.PutVarInt(int32(len(views)))
	for _, v := range views {
		if t.relative {
			v.Total += t.ticks
		} else {
			v.Total, v.Fraction, v.Rate = t.ticks, 0, 0
		}
		b.PutVarInt(registry.MustID("minecraft:world_clock", v.Name))
		b.PutVarLong(v.Total)
		b.PutF32(v.Fraction)
		b.PutF32(v.Rate)
	}
	return b.Bytes()
}

func (p pluginPlayer) PlayerTime() (ticks int64, fixed, overridden bool) {
	if !p.IsValid() {
		return 0, false, false
	}
	_, views := p.c.srv.world.ClockViews(world.OverworldClock)
	if s := p.c.sky.Load(); s != nil && s.time != nil {
		if s.time.relative {
			return views[0].Total + s.time.ticks, false, true
		}
		return s.time.ticks, true, true
	}
	return views[0].Total, false, false
}

func (p pluginPlayer) SetPlayerTime(ticks int64, relative bool) {
	if p.IsValid() {
		p.c.updateSky(func(s *playerSky) { s.time = &playerTime{ticks: ticks, relative: relative} })
		p.c.sendSkyTime()
	}
}

func (p pluginPlayer) ResetPlayerTime() {
	if p.IsValid() {
		p.c.updateSky(func(s *playerSky) { s.time = nil })
		if err := p.c.sendUpdateTime(); err != nil {
			p.c.log.Debug("could not send time", "error", err)
		}
	}
}

func (p pluginPlayer) PlayerWeather() (raining, overridden bool) {
	if !p.IsValid() {
		return false, false
	}
	if s := p.c.sky.Load(); s != nil && s.weather != nil {
		return s.weather.raining, true
	}
	return false, false
}

func (p pluginPlayer) SetPlayerWeather(raining bool) {
	if !p.IsValid() {
		return
	}
	p.c.updateSky(func(s *playerSky) { s.weather = &playerWeather{raining: raining} })
	event, level := uint8(protocol.GameEventEndRaining), float32(0)
	if raining {
		event, level = protocol.GameEventBeginRaining, 1
	}
	for _, e := range [...]struct {
		event uint8
		value float32
	}{{event, 0}, {protocol.GameEventRainLevel, level}, {protocol.GameEventThunderLevel, 0}} {
		p.c.writeSky(protocol.IDPlayGameEvent, gameEventPayload(e.event, e.value))
	}
}

func (p pluginPlayer) ResetPlayerWeather() {
	if !p.IsValid() {
		return
	}
	p.c.updateSky(func(s *playerSky) { s.weather = nil })
	w := p.c.theWorld()
	raining, rain, thunder := w.Sky()
	event := uint8(protocol.GameEventEndRaining)
	if raining {
		event = protocol.GameEventBeginRaining
	}
	for _, e := range [...]struct {
		event uint8
		value float32
	}{{event, 0}, {protocol.GameEventRainLevel, rain}, {protocol.GameEventThunderLevel, thunder}} {
		p.c.writeSky(protocol.IDPlayGameEvent, gameEventPayload(e.event, e.value))
	}
}

func (c *client) sendSkyTime() {
	c.writeSky(protocol.IDPlayUpdateTime, c.playerTimePayload(*c.sky.Load().time))
}

func (c *client) writeSky(id int32, data []byte) { c.sendUnfiltered(id, data) }
