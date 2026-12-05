package world

import (
	"math/bits"
	"sync"
	"time"
)

type relightBox struct{ minX, minZ, maxX, maxZ int32 }

type RelightCompletion struct {
	sync.WaitGroup
	Handle func(*World, []LightChange)
}

type relightAnswer struct {
	then       func([]LightChange)
	completion *RelightCompletion
	bookings   int
}

func (a relightAnswer) answer(w *World, changed []LightChange) {
	if a.completion != nil {
		defer a.completion.Add(-a.bookings)
		if len(changed) != 0 {
			a.completion.Handle(w, changed)
		}
	} else {
		a.then(changed)
	}
}

type relightReq struct {
	relightBox
	first relightAnswer
	more  []relightAnswer
	next  int
}

func (r *relightReq) append(answer relightAnswer) {
	last := &r.first
	if len(r.more) != 0 {
		last = &r.more[len(r.more)-1]
	}
	if answer.completion != nil && answer.completion == last.completion {
		last.bookings += answer.bookings
		return
	}
	r.more = append(r.more, answer)
}

func (r *relightReq) answer(w *World, changed []LightChange) {
	runPoolTask(func() { r.first.answer(w, changed) })
	for _, answer := range r.more {
		runPoolTask(func() { answer.answer(w, nil) })
	}
	r.first, r.more = relightAnswer{}, nil
}

// lock, holding one pool slot (which chunk generation would wait behind) rather
type relightLane struct {
	mu      sync.Mutex
	queue   []relightReq
	queued  map[relightBox]int
	running bool
	booked  uint64
	collect bool
}

const relightQuiet = 2 * time.Millisecond
const relightBatchLimit = 150 * time.Millisecond

type relightGroup struct {
	relightBox
	first, last int
}

// scattered burst cannot chain into a box whose relight holds the write lock
const maxRelightWipe = 4 * (2*lightRadius + 1) * (2*lightRadius + 1)

func (b relightBox) wipeArea() int64 {
	return int64(b.maxX-b.minX+1+2*lightRadius) * int64(b.maxZ-b.minZ+1+2*lightRadius)
}

func (b relightBox) union(o relightBox) relightBox {
	return relightBox{
		minX: min(b.minX, o.minX), minZ: min(b.minZ, o.minZ),
		maxX: max(b.maxX, o.maxX), maxZ: max(b.maxZ, o.maxZ),
	}
}

func mergeRelights(batch []relightReq) []relightGroup {
	groups := make([]relightGroup, 0, len(batch))
	for j := range batch {
		batch[j].next = -1
		g := relightGroup{relightBox: batch[j].relightBox, first: j, last: j}
		at := len(groups)
		for i := 0; i < len(groups); i++ {
			o := groups[i]
			u := o.union(g.relightBox)
			area, a, b := u.wipeArea(), o.wipeArea(), g.wipeArea()
			if area > a+b || area > maxRelightWipe && area > max(a, b) {
				continue
			}
			batch[o.last].next = g.first
			g.relightBox, g.first = u, o.first
			at = min(at, i)
			groups = append(groups[:i], groups[i+1:]...)
			i = -1
		}
		groups = append(groups, relightGroup{})
		copy(groups[at+1:], groups[at:])
		groups[at] = g
	}
	return groups
}

func (w *World) RelightAreaAsync(minX, minZ, maxX, maxZ int32) <-chan []LightChange {
	done := make(chan []LightChange, 1)
	w.RelightAreaThen(minX, minZ, maxX, maxZ, func(changed []LightChange) { done <- changed })
	return done
}

// nil. The callback runs without world or lane locks and must not wait on the lane.
func (w *World) RelightAreaThen(minX, minZ, maxX, maxZ int32, then func([]LightChange)) {
	w.queueRelight(relightBox{minX, minZ, maxX, maxZ}, relightAnswer{then: then})
}

func (w *World) RelightAreaTracked(minX, minZ, maxX, maxZ int32, completion *RelightCompletion) {
	completion.Add(1)
	w.queueRelight(relightBox{minX, minZ, maxX, maxZ}, relightAnswer{completion: completion, bookings: 1})
}

func (w *World) queueRelight(box relightBox, answer relightAnswer) {
	l := &w.relights
	l.mu.Lock()
	l.booked++
	if i, ok := l.queued[box]; ok {
		r := &l.queue[i]
		r.append(answer)
		l.mu.Unlock()
		return
	}
	if l.queued == nil {
		l.queued = make(map[relightBox]int)
	}
	l.queued[box] = len(l.queue)
	l.queue = append(l.queue, relightReq{relightBox: box, first: answer})
	l.collect = l.collect || box.minX&15 == 0 && box.minZ&15 == 0 && box.maxX == box.minX|15 && box.maxZ == box.minZ|15
	start := !l.running
	l.running = true
	l.mu.Unlock()
	if start {
		w.exec.submitChunk(w.drainRelights)
	}
}

func (w *World) drainRelights() {
	l := &w.relights
	var batch []relightReq
	defer func() {
		if p := recover(); p != nil {
			l.mu.Lock()
			queued := l.queue
			l.queue = nil
			clear(l.queued)
			l.running = false
			l.collect = false
			l.mu.Unlock()
			for _, requests := range [...][]relightReq{batch, queued} {
				for i := range requests {
					r := &requests[i]
					if r.first.then != nil || r.first.completion != nil {
						r.answer(w, nil)
					}
				}
			}
			panic(p)
		}
	}()
	for {
		l.mu.Lock()
		if len(l.queue) == 0 {
			l.running = false
			l.mu.Unlock()
			return
		}
		collect := l.collect
		if collect {
			deadline := time.Now().Add(relightBatchLimit)
			for {
				booked := l.booked
				l.mu.Unlock()
				time.Sleep(relightQuiet)
				l.mu.Lock()
				if booked == l.booked || !time.Now().Before(deadline) {
					break
				}
			}
		}
		batch = l.queue
		l.queue = nil
		clear(l.queued)
		l.collect = false
		l.mu.Unlock()
		for _, g := range mergeRelights(batch) {
			var changed []LightChange
			if !collect || !w.settleDarkRelight(g.relightBox) {
				changed = w.relightArea(g.minX, g.minZ, g.maxX, g.maxZ)
			}
			for i := g.first; i != -1; i = batch[i].next {
				batch[i].answer(w, changed)
				changed = nil
			}
		}
	}
}

func (w *World) settleDarkRelight(box relightBox) bool {
	minX, minZ := addClamped(box.minX, -lightRadius), addClamped(box.minZ, -lightRadius)
	maxX, maxZ := addClamped(box.maxX, lightRadius), addClamped(box.maxZ, lightRadius)
	w.mu.Lock()
	defer w.mu.Unlock()

	var bands uint32
	for x := minX >> 4; x <= maxX>>4; x++ {
		for z := minZ >> 4; z <= maxZ>>4; z++ {
			if loaded := w.chunks[ChunkPos{x, z}]; loaded != nil &&
				loaded.chunk.lightDirty != ([sectionSize]uint16{}) {
				bands |= loaded.chunk.lightBands
			}
		}
	}
	if bands == 0 || bands&(1<<(lightSections-2)) != 0 {
		return false
	}
	bands = (bands | bands<<1 | bands>>1) &^ 1
	for x := addClamped(minX, -1) >> 4; x <= addClamped(maxX, 1)>>4; x++ {
		for z := addClamped(minZ, -1) >> 4; z <= addClamped(maxZ, 1)>>4; z++ {
			loaded := w.chunks[ChunkPos{x, z}]
			if loaded == nil {
				continue
			}
			c := loaded.chunk
			if !c.lightCorrect {
				return false
			}
			for check := bands; check != 0; check &= check - 1 {
				i := bits.TrailingZeros32(check)
				if c.sections[i-1].emitting != 0 || !lightArrayEmpty(c.skyLight[i]) || !lightArrayEmpty(c.blockLight[i]) {
					return false
				}
			}
		}
	}
	w.lightDirtyIn(minX, minZ, maxX, maxZ, true)
	return true
}
