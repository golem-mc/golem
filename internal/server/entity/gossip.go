package entity

import (
	"bytes"
	"slices"
	"sort"

	"github.com/google/uuid"
)

type GossipType uint8

const (
	GossipMajorNegative GossipType = iota
	GossipMinorNegative
	GossipMinorPositive
	GossipMajorPositive
	GossipTrading
)

type gossipTypeInfo struct {
	id                                         string
	weight, max, decayPerDay, decayPerTransfer int32
}

var gossipTypes = [...]gossipTypeInfo{
	{"major_negative", -5, 100, 10, 10}, {"minor_negative", -1, 200, 20, 20},
	{"minor_positive", 1, 25, 1, 5}, {"major_positive", 5, 20, 0, 20}, {"trading", 1, 25, 2, 20},
}

type Gossips map[uuid.UUID][len(gossipTypes)]int32

func (g Gossips) add(target uuid.UUID, typ GossipType, amount int32) {
	vals := g[target]
	t := gossipTypes[typ]
	if old := vals[typ]; old == 0 {
		vals[typ] = amount
	} else if sum := old + amount; sum > t.max {
		vals[typ] = max(t.max, old)
	} else {
		vals[typ] = sum
	}
	vals[typ] = min(vals[typ], t.max)
	if vals[typ] < 2 {
		vals[typ] = 0
	}
	g.store(target, vals)
}

func (g Gossips) store(target uuid.UUID, vals [len(gossipTypes)]int32) {
	if vals == [len(gossipTypes)]int32{} {
		delete(g, target)
		return
	}
	g[target] = vals
}

func (g Gossips) Reputation(target uuid.UUID) int32 {
	var sum int32
	for i, v := range g[target] {
		sum += v * gossipTypes[i].weight
	}
	return sum
}

func (g Gossips) decay() {
	for target, vals := range g {
		for i, v := range vals {
			if v -= gossipTypes[i].decayPerDay; v < 2 {
				v = 0
			}
			vals[i] = v
		}
		g.store(target, vals)
	}
}

type gossipEntry struct {
	target uuid.UUID
	typ    GossipType
	value  int32
}

func (g Gossips) entries() []gossipEntry {
	var out []gossipEntry
	for target, vals := range g {
		for i, v := range vals {
			if v != 0 {
				out = append(out, gossipEntry{target, GossipType(i), v})
			}
		}
	}
	slices.SortFunc(out, func(a, b gossipEntry) int {
		if c := bytes.Compare(a.target[:], b.target[:]); c != 0 {
			return c
		}
		return int(a.typ) - int(b.typ)
	})
	return out
}

func (g Gossips) transferFrom(src Gossips, intn func(int) int, maxCount int) {
	list := src.entries()
	if len(list) == 0 {
		return
	}
	ranges := make([]int, len(list))
	total := 0
	for i, e := range list {
		total += int(abs32(e.value * gossipTypes[e.typ].weight))
		ranges[i] = total
	}
	if total == 0 {
		return
	}
	drawn := map[int]bool{}
	for range maxCount {
		choice := intn(total)
		drawn[sort.Search(len(ranges), func(i int) bool { return ranges[i] > choice })] = true
	}
	for i := range drawn {
		e := list[i]
		if v := e.value - gossipTypes[e.typ].decayPerTransfer; v >= 2 {
			vals := g[e.target]
			vals[e.typ] = max(vals[e.typ], v)
			g[e.target] = vals
		}
	}
}
