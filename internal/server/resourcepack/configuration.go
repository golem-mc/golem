package resourcepack

import "github.com/google/uuid"

type Configuration struct {
	pending  map[uuid.UUID]struct{}
	started  bool
	finished bool
}

func (c *Configuration) Offer(id uuid.UUID) {
	if c.finished {
		return
	}
	if c.pending == nil {
		c.pending = make(map[uuid.UUID]struct{})
	}
	c.pending[id] = struct{}{}
}

func (c *Configuration) Start() bool {
	c.started = true
	return c.finish()
}

func (c *Configuration) Resolve(id uuid.UUID) bool {
	delete(c.pending, id)
	return c.finish()
}

func (c *Configuration) Pending() bool { return c.started && !c.finished }

func (c *Configuration) finish() bool {
	if !c.started || c.finished || len(c.pending) != 0 {
		return false
	}
	c.finished = true
	return true
}
