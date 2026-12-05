package levelgen

import (
	"math"
	"sort"
)

const climateDimensions = 7

type climateParam struct{ min, max int64 }

func (p climateParam) distance(target int64) int64 {
	above := target - p.max
	if above > 0 {
		return above
	}
	return max(p.min-target, 0)
}

func (p climateParam) span(o climateParam) climateParam {
	return climateParam{min(p.min, o.min), max(p.max, o.max)}
}

type climatePoint [climateDimensions]climateParam

type climateTarget [climateDimensions]int64

type rtreeNode struct {
	space    climatePoint
	children []*rtreeNode
	biome    uint8
}

func (n *rtreeNode) distance(target *climateTarget) int64 {
	var d int64
	for i := range climateDimensions {
		v := n.space[i].distance(target[i])
		d += v * v
	}
	return d
}

func (n *rtreeNode) distanceBelow(target *climateTarget, limit int64) int64 {
	var d int64
	for i := range climateDimensions {
		v := n.space[i].distance(target[i])
		d += v * v
		if d >= limit {
			return limit
		}
	}
	return d
}

func (n *rtreeNode) search(target *climateTarget, candidate *rtreeNode) *rtreeNode {
	if n.children == nil {
		return n
	}
	minDistance := int64(math.MaxInt64)
	if candidate != nil {
		minDistance = candidate.distance(target)
	}
	closest, _ := n.searchSubtree(target, candidate, minDistance, n.distance(target))
	return closest
}

func (n *rtreeNode) searchSubtree(target *climateTarget, closest *rtreeNode, minDistance, lowerBound int64) (*rtreeNode, int64) {
	for _, child := range n.children {
		if minDistance <= lowerBound {
			break
		}
		childDistance := child.distanceBelow(target, minDistance)
		if minDistance <= childDistance {
			continue
		}
		if child.children == nil {
			closest, minDistance = child, childDistance
		} else {
			closest, minDistance = child.searchSubtree(target, closest, minDistance, childDistance)
		}
	}
	return closest, minDistance
}

func newSubTree(children []*rtreeNode) *rtreeNode {
	n := &rtreeNode{children: children}
	n.space = children[0].space
	for _, c := range children[1:] {
		for d := range climateDimensions {
			n.space[d] = c.space[d].span(n.space[d])
		}
	}
	return n
}

func (p climateParam) centre() int64 { return (p.min + p.max) / 2 }

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func sortNodes(nodes []*rtreeNode, dimension int, absolute bool) {
	sort.SliceStable(nodes, func(i, j int) bool {
		for d := range climateDimensions {
			k := (dimension + d) % climateDimensions
			a, b := nodes[i].space[k].centre(), nodes[j].space[k].centre()
			if absolute {
				a, b = absInt64(a), absInt64(b)
			}
			if a != b {
				return a < b
			}
		}
		return false
	})
}

func bucketize(nodes []*rtreeNode, fanout int) []*rtreeNode {
	f := float64(fanout)
	expected := int(math.Pow(f, math.Floor(math.Log(float64(len(nodes))-0.01)/math.Log(f))))
	var buckets []*rtreeNode
	var run []*rtreeNode
	for _, n := range nodes {
		run = append(run, n)
		if len(run) < expected {
			continue
		}
		buckets = append(buckets, newSubTree(run))
		run = nil
	}
	if len(run) > 0 {
		buckets = append(buckets, newSubTree(run))
	}
	return buckets
}

func (n *rtreeNode) cost() int64 {
	var c int64
	for _, p := range n.space {
		c += absInt64(p.max - p.min)
	}
	return c
}

func buildRTree(children []*rtreeNode, fanout int) *rtreeNode {
	if len(children) == 1 {
		return children[0]
	}
	if len(children) <= fanout {
		sort.SliceStable(children, func(i, j int) bool {
			var a, b int64
			for d := range climateDimensions {
				a += absInt64(children[i].space[d].centre())
				b += absInt64(children[j].space[d].centre())
			}
			return a < b
		})
		return newSubTree(children)
	}
	minCost := int64(math.MaxInt64)
	minDimension := -1
	var minBuckets []*rtreeNode
	for d := range climateDimensions {
		sortNodes(children, d, false)
		buckets := bucketize(children, fanout)
		var total int64
		for _, b := range buckets {
			total += b.cost()
		}
		if minCost <= total {
			continue
		}
		minCost, minDimension, minBuckets = total, d, buckets
	}
	sortNodes(minBuckets, minDimension, true)
	built := make([]*rtreeNode, len(minBuckets))
	for i, b := range minBuckets {
		built[i] = buildRTree(b.children, fanout)
	}
	return newSubTree(built)
}
