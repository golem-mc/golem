package server

import (
	"log/slog"

	"github.com/golem-mc/golem/internal/protocol"
)

const rateLimitTicks = 20

func packetRateAverage(average float64, received int64) float64 {
	return float64(received) + 0.75*(average-float64(received))
}

func (c *client) tickRateLimit() {
	limit := c.srv.Config.RateLimit
	if limit <= 0 || c.rateKicked {
		return
	}
	if !c.rateStarted {
		c.rateStarted = true
		c.conn.TakeReceived()
		return
	}
	c.rateTicks++
	if c.rateTicks < rateLimitTicks {
		return
	}
	c.rateTicks = 0
	c.rateAverage = packetRateAverage(c.rateAverage, c.conn.TakeReceived())
	if c.rateAverage > float64(limit) {
		slog.Warn("Player exceeded rate-limit", "packets_per_second", c.rateAverage, "player", c.profile.Name)
		c.rateKicked = true
		c.disconnectAfterDrain(protocol.Text{Translate: "disconnect.exceeded_packet_rate"})
	}
}
