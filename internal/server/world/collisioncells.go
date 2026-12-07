package world

type CollisionCell struct {
	X, Y, Z int32
	State   uint16
	Plain   bool
}

type collisionSection struct {
	loZ, hiZ int32
	fill     uint16
	words    *blockWords
}

type collisionBand struct {
	loY, hiY   int32
	start, end int
}

func (w *World) CollisionCellsIn(x0, y0, z0, x1, y1, z1 int32, buf []CollisionCell) []CollisionCell {
	buf = buf[:0]
	y0, y1 = max(y0, worldMinY), min(y1, worldMinY+worldHeight-1)
	if x1 < x0 || y1 < y0 || z1 < z0 {
		return buf
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	if x0>>4 == x1>>4 && z0>>4 == z1>>4 {
		loaded, _ := w.loadedAt(ChunkPos{X: x0 >> 4, Z: z0 >> 4})
		if loaded == nil {
			return buf
		}
		var only *section
		var onlyY int32
		multiple := false
		for sy := (y0 - worldMinY) >> 4; sy <= (y1-worldMinY)>>4; sy++ {
			s := &loaded.chunk.sections[sy]
			if s.colliding == 0 {
				continue
			}
			if only != nil {
				multiple = true
				break
			}
			only, onlyY = s, worldMinY+sy*16
		}
		if !multiple {
			if only != nil {
				s := collisionSection{loZ: z0, hiZ: z1, fill: only.fill, words: only.blocks.Load()}
				for dx := range int(x1 - x0 + 1) {
					buf = appendCollisionColumn(buf, x0+int32(dx), max(y0, onlyY), min(y1, onlyY+15), s)
				}
			}
			return buf
		}
	}
	return w.collisionCellsAcrossSections(x0, y0, z0, x1, y1, z1, buf)
}

// The caller holds w.mu for reading.
func (w *World) collisionCellsAcrossSections(x0, y0, z0, x1, y1, z1 int32, buf []CollisionCell) []CollisionCell {
	for cx := x0 >> 4; cx <= x1>>4; cx++ {
		loX, hiX := max(x0, cx<<4), min(x1, cx<<4|15)
		var smallSections [4]collisionSection
		var smallBands [2]collisionBand
		sections, bands := smallSections[:0], smallBands[:0]
		for sy := (y0 - worldMinY) >> 4; sy <= (y1-worldMinY)>>4; sy++ {
			start := len(sections)
			for cz := z0 >> 4; cz <= z1>>4; cz++ {
				loaded, _ := w.loadedAt(ChunkPos{X: cx, Z: cz})
				if loaded == nil {
					continue
				}
				s := &loaded.chunk.sections[sy]
				if s.colliding != 0 {
					sections = append(sections, collisionSection{
						loZ: max(z0, cz<<4), hiZ: min(z1, cz<<4|15),
						fill: s.fill, words: s.blocks.Load(),
					})
				}
			}
			if len(sections) != start {
				bands = append(bands, collisionBand{
					loY: max(y0, worldMinY+sy*16), hiY: min(y1, worldMinY+sy*16+15),
					start: start, end: len(sections),
				})
			}
		}
		for dx := range int(hiX - loX + 1) {
			x := loX + int32(dx)
			for _, band := range bands {
				for y := band.loY; y <= band.hiY; y++ {
					for _, s := range sections[band.start:band.end] {
						buf = appendCollisionColumn(buf, x, y, y, s)
					}
				}
			}
		}
	}
	return buf
}

func appendCollisionColumn(buf []CollisionCell, x, y0, y1 int32, s collisionSection) []CollisionCell {
	if s.words == nil {
		plain := collisionPlain[s.fill]
		for y := y0; y <= y1; y++ {
			for dz := range int(s.hiZ - s.loZ + 1) {
				buf = append(buf, CollisionCell{x, y, s.loZ + int32(dz), s.fill, plain})
			}
		}
		return buf
	}
	for y := y0; y <= y1; y++ {
		cell := int((y&15)<<8 | (s.loZ&15)<<4 | x&15)
		for dz := range int(s.hiZ - s.loZ + 1) {
			state := s.words.get(cell + dz*16)
			if collisionPossible[state] {
				buf = append(buf, CollisionCell{x, y, s.loZ + int32(dz), state, collisionPlain[state]})
			}
		}
	}
	return buf
}
