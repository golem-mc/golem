package world

import (
	"container/list"
	"errors"
	"fmt"
	"log/slog"
)

var errWorldClosed = errors.New("world is closed")

const maxRegionCache = 256

// regionCache is a bounded LRU set of open region files, guarded by the world's
type regionCache struct {
	entries map[[2]int32]*list.Element
	lru     *list.List
	open    func(rx, rz int32) (*regionFile, error)
	refs    map[*regionFile]int
}

type regionEntry struct {
	key [2]int32
	rf  *regionFile
}

func newRegionCache(open func(rx, rz int32) (*regionFile, error)) *regionCache {
	return &regionCache{
		entries: make(map[[2]int32]*list.Element),
		lru:     list.New(),
		open:    open,
		refs:    make(map[*regionFile]int),
	}
}

func (c *regionCache) get(rx, rz int32) (*regionFile, error) {
	if c == nil {
		return nil, errWorldClosed
	}
	return c.getWith(rx, rz, c.open)
}

func (c *regionCache) getWith(rx, rz int32, open func(rx, rz int32) (*regionFile, error)) (*regionFile, error) {
	if c == nil {
		return nil, errWorldClosed
	}
	key := [2]int32{rx, rz}
	if el, ok := c.entries[key]; ok {
		c.lru.MoveToFront(el)
		rf := el.Value.(*regionEntry).rf
		c.refs[rf]++
		return rf, nil
	}
	rf, err := open(rx, rz)
	if err != nil {
		return nil, err
	}
	c.entries[key] = c.lru.PushFront(&regionEntry{key: key, rf: rf})
	c.refs[rf] = 1
	c.evict()
	return rf, nil
}

func (c *regionCache) release(rf *regionFile) {
	if c == nil {
		return
	}
	if n := c.refs[rf] - 1; n > 0 {
		c.refs[rf] = n
	} else {
		delete(c.refs, rf)
	}
	c.evict()
}

func (c *regionCache) evict() {
	for el := c.lru.Back(); c.lru.Len() > maxRegionCache && el != nil; {
		prev := el.Prev()
		entry := el.Value.(*regionEntry)
		if c.refs[entry.rf] == 0 && !entry.rf.hasUnreadable() {
			c.lru.Remove(el)
			delete(c.entries, entry.key)
			if err := entry.rf.close(); err != nil {
				slog.Error("closing region file", "path", entry.rf.path, "err", err)
			}
		}
		el = prev
	}
}

func (c *regionCache) close() error {
	if c == nil {
		return nil
	}
	var errs []error
	for el := c.lru.Front(); el != nil; el = el.Next() {
		rf := el.Value.(*regionEntry).rf
		if err := rf.close(); err != nil {
			errs = append(errs, fmt.Errorf("closing region file %s: %w", rf.path, err))
		}
	}
	c.entries = make(map[[2]int32]*list.Element)
	c.lru.Init()
	c.refs = make(map[*regionFile]int)
	return errors.Join(errs...)
}

func (c *regionCache) len() int {
	if c == nil {
		return 0
	}
	return c.lru.Len()
}
