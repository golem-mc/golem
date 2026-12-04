package registry

var blockMapColors = func() []byte {
	d := make([]byte, int(mapColorRuns[len(mapColorRuns)-1].to)+1)
	from := 0
	for _, r := range mapColorRuns {
		for s := from; s <= int(r.to); s++ {
			d[s] = r.color
		}
		from = int(r.to) + 1
	}
	return d
}()

// BlockMapColor returns the MapColor palette id of a block state; 0 is the palette's NONE.
func BlockMapColor(state uint16) byte {
	if int(state) < len(blockMapColors) {
		return blockMapColors[state]
	}
	return 0
}
