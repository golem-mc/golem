package entity

import (
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/rules"
)

const (
	CloudStartRadius     = float32(3.0)
	CloudDuration        = 600
	CloudWaitTime        = 10
	CloudReapplication   = 20
	CloudRadiusOnUse     = float32(-0.5)
	CloudApplicationFlip = 5
	cloudMinRadius       = float32(0.5)
)

const CloudTracking = 10

type Cloud struct {
	ID int32
	Place

	TickCount int

	Dead bool

	Duration      int
	WaitTime      int
	Reapplication int
	DurationOnUse int
	RadiusOnUse   float32

	radius        float32
	radiusPerTick float32

	Effects []effect.Instance

	victims map[int32]int

	waiting bool
}

func NewCloud(id int32, x, y, z float64, effects []effect.Instance) *Cloud {
	c := &Cloud{
		ID: id, X: x, Y: y, Z: z,
		radius:   CloudStartRadius,
		Effects:  effects,
		Duration: CloudDuration, WaitTime: CloudWaitTime, Reapplication: CloudReapplication,
		RadiusOnUse: CloudRadiusOnUse,
		victims:     make(map[int32]int),
	}
	c.radiusPerTick = -c.radius / float32(CloudDuration)
	return c
}

func (c *Cloud) Restore(age int, radius, radiusPerTick float32) {
	c.Reload(age, radius, radiusPerTick)
	c.waiting = age < c.WaitTime
}

func (c *Cloud) Reload(age int, radius, radiusPerTick float32) {
	c.TickCount = age
	c.SetRadius(radius)
	c.radiusPerTick = radiusPerTick
}

func (c *Cloud) Waiting() bool { return c.waiting }

func (c *Cloud) Radius() float32 { return c.radius }

func (c *Cloud) SetRadius(radius float32) {
	if radius < 0 {
		radius = 0
	} else if radius > 32 {
		radius = 32
	}
	c.radius = radius
}

func (c *Cloud) Box() AABB {
	r := float64(c.radius)
	return NewAABB(c.X-r, c.Y, c.Z-r, c.X+r, c.Y+0.5, c.Z+r)
}

func (c *Cloud) RadiusPerTick() float32 { return c.radiusPerTick }

type CloudTarget struct {
	ArrowTarget
	FeetX, FeetZ float64
}

func (c *Cloud) Step(targets []CloudTarget) []CloudTarget {
	radius, apply := c.Advance()
	if !apply {
		return nil
	}
	return c.Apply(radius, targets)
}

func (c *Cloud) Advance() (radius float32, apply bool) {
	c.TickCount++
	if c.Duration != -1 && c.TickCount-c.WaitTime >= c.Duration {
		c.Dead = true
		return 0, false
	}
	if waiting := c.TickCount < c.WaitTime; waiting != c.waiting {
		c.waiting = waiting
	}
	if c.waiting {
		return 0, false
	}
	radius = c.radius
	if c.radiusPerTick != 0 {
		radius += c.radiusPerTick
		if radius < cloudMinRadius {
			c.Dead = true
			return 0, false
		}
		c.SetRadius(radius)
	}
	if c.TickCount%CloudApplicationFlip != 0 {
		return 0, false
	}
	if len(c.Effects) == 0 {
		clear(c.victims)
		return 0, false
	}
	return radius, true
}

func (c *Cloud) Apply(radius float32, targets []CloudTarget) []CloudTarget {
	for id, until := range c.victims {
		if c.TickCount >= until {
			delete(c.victims, id)
		}
	}
	box := c.Box()
	var reached []CloudTarget
	for i := range targets {
		target := &targets[i]
		if target.Unhittable {
			continue
		}
		if _, held := c.victims[target.EntityID]; held {
			continue
		}
		if !box.Crosses(NewAABB(target.MinX, target.MinY, target.MinZ, target.MaxX, target.MaxY, target.MaxZ)) {
			continue
		}
		if !cloudTakesEffect(c, target) {
			continue
		}
		dx, dz := target.FeetX-c.X, target.FeetZ-c.Z
		if dx*dx+dz*dz > float64(radius)*float64(radius) {
			continue
		}
		c.victims[target.EntityID] = c.TickCount + c.Reapplication
		reached = append(reached, *target)
		if c.RadiusOnUse != 0 {
			radius += c.RadiusOnUse
			if radius < cloudMinRadius {
				c.Dead = true
				break
			}
			c.SetRadius(radius)
		}
		if c.DurationOnUse != 0 && c.Duration != -1 {
			c.Duration += c.DurationOnUse
			if c.Duration <= 0 {
				c.Dead = true
				break
			}
		}
	}
	return reached
}

func cloudTakesEffect(c *Cloud, target *CloudTarget) bool {
	for _, in := range c.Effects {
		if rules.CanBeAffected(target.Type, in.ID) {
			return true
		}
	}
	return false
}
