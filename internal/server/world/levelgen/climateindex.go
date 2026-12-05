package levelgen

type ClimatePoint struct {
	Bounds [7][2]int64
	Biome  uint8
}

type ClimateIndex struct{ root *rtreeNode }

func NewClimateIndex(points []ClimatePoint, fanout int) *ClimateIndex {
	if len(points) == 0 || fanout < 2 {
		panic("climate index needs points and at least two children per node")
	}
	leaves := make([]*rtreeNode, len(points))
	for i, p := range points {
		n := &rtreeNode{biome: p.Biome}
		for d, bounds := range p.Bounds {
			if bounds[0] > bounds[1] {
				panic("climate parameter has reversed bounds")
			}
			n.space[d] = climateParam{bounds[0], bounds[1]}
		}
		leaves[i] = n
	}
	return &ClimateIndex{buildRTree(leaves, fanout)}
}

type ClimateSearch struct {
	index *ClimateIndex
	last  *rtreeNode
}

func (i *ClimateIndex) NewSearch() *ClimateSearch { return &ClimateSearch{index: i} }

func (s *ClimateSearch) Find(target [6]int64) uint8 {
	t := climateTarget{target[0], target[1], target[2], target[3], target[4], target[5], 0}
	s.last = s.index.root.search(&t, s.last)
	return uint8(s.last.biome)
}
