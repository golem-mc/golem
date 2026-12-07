package server

import (
	"fmt"
	"github.com/golem-mc/golem/internal/server/command"
	"iter"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/google/uuid"
)

// Take s.mu before the kind's lock. Gather packets under the kind's lock and send after releasing it.

type bodyPose struct {
	x, y, z float64

	vx, vy, vz float64
	yaw, pitch float32
	onGround   bool
}

func (p bodyPose) tracked() trackedPosition {
	return trackedPosition{
		x: encodeStep(p.x), y: encodeStep(p.y), z: encodeStep(p.z),
		yaw: encodeAngle(p.yaw), pitch: encodeAngle(p.pitch),
		onGround: p.onGround, known: true,
	}
}

type toldBody[S any] struct {
	trackedPosition
	own S
}

type entityOrigin struct {
	set     bool
	loaded  bool // loaded from saved NBT: leave unset when Paper.Origin was absent
	dim     string
	x, y, z float64
}

type originHolder interface {
	entityOrigin() entityOrigin
}

type bodyTrack[S any] struct {
	tracked watcherSet[toldBody[S]]

	movementSchedule
	needsSync    bool
	motionQueued bool

	held bool

	sentFrozen             int // the frozen count the watchers were last told
	sentVX, sentVY, sentVZ float64
	origin                 entityOrigin

	settled settledBody
}

type settledBody struct {
	tick  uint64
	w     *world.World
	x, z  float64
	reach int
}

func (t *bodyTrack[S]) frozenDelta(id int32, ticks int) []byte {
	if ticks == t.sentFrozen {
		return nil
	}
	t.sentFrozen = ticks
	var b protocol.Buffer
	b.PutVarInt(id)
	b.PutMetadata(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt)
	b.PutVarInt(int32(ticks))
	b.EndMetadata()
	return b.Bytes()
}

func (t *bodyTrack[S]) entityOrigin() entityOrigin { return t.origin }

func (t *bodyTrack[S]) heldBack() bool { return t.held }

type movementSchedule struct {
	tickCount     int
	teleportDelay int

	teleported bool

	wasRiding bool

	sinceStep int32
}

func (t *bodyTrack[S]) takeSync() bool {
	n := t.needsSync
	t.needsSync = false
	return n
}

func (t *bodyTrack[S]) motionDue(vx, vy, vz float64, stopping bool) bool {
	dx, dy, dz := vx-t.sentVX, vy-t.sentVY, vz-t.sentVZ
	diff := dx*dx + dy*dy + dz*dz
	if diff > motionThreshold || (stopping && diff > 0 && vx == 0 && vy == 0 && vz == 0) {
		t.sentVX, t.sentVY, t.sentVZ = vx, vy, vz
		return true
	}
	return false
}

type trackedKind[B any, S any] struct {
	admitsType  func(typ string) bool
	rangeChunks int

	steppedPath bool

	rangeOf func(B) int

	passengerRange func(B) int

	interval   int
	intervalOf func(B) int

	alwaysPosition bool
	frozenSchedule bool

	motion func(B) (vx, vy, vz float64)
	// vanilla: Entity.getRequiresPrecisePosition
	precise func(B) bool

	lock  func(*Server) *sync.Mutex
	list  func(*Server) *[]B
	track func(B) *bodyTrack[S]
	world func(B) *world.World
	id    func(B) int32
	dead  func(B) bool

	twinAt  func(*Server, B, *dimension, command.Move) B
	crossed func(s *Server, twin B, at player.Position)

	pose func(B) bodyPose
	box  func(B) [6]float64

	readBody func(B) (*bodyTrack[S], *world.World, int32, bodyPose)

	portalDimensions func(B) (width, height float64)

	portalCentered bool
	portalLift     float64
	portalYaw      func(B) *float32
	portal         func(B) *rules.EntityPortal
	gatewaySet     func(*Server, B, player.Position)
	reappend       func(*Server, B)
	// Invalidate the piston cache under the kind's lock whenever the pose changes.
	invalidatePiston func(*dimension)

	pistonBit uint32

	tellPose func(B) bodyPose
	pairing  func(B) []outbound
	seat     func(B) *bodySeat
	// Read delta before the movement gate and send metadata after movement.
	delta func(B) []byte

	dirtyAttributes func(B) []byte

	own func(B) S

	all func(*Server) iter.Seq[B]

	chunks func(*Server) *entity.ChunkIndex[B]
	filing func(B) *entity.Filing
	uuid   func(B) uuid.UUID

	trackWorldChunks bool

	anchor   func(B) (x, z float64)
	listed   func(*Server, B)
	unlisted func(*Server, B)

	setDead      func(B)
	hasDead      func(*Server) *bool
	isHeld       func(B) bool
	unlistOnKill bool
	before       func(*Server, B)
	leave        func(*Server, B) func()

	setPos func(*Server, B, player.Position)
	vel    func(B) (vx, vy, vz *float64)
	ground func(B) *bool
	label  string
}

func eachLive[B, S any](s *Server, k *trackedKind[B, S], w *world.World, fn func(B)) {
	mu := k.lock(s)
	mu.Lock()
	defer mu.Unlock()
	walkLive(k, *k.list(s), w, fn)
}

func walkLive[B, S any](k *trackedKind[B, S], list []B, w *world.World, fn func(B)) {
	for _, b := range list {
		if !k.dead(b) && k.world(b) == w {
			fn(b)
		}
	}
}

func (k *trackedKind[B, S]) chunkOf(b B) world.ChunkPos {
	if k.anchor != nil {
		return entity.ChunkAt(k.anchor(b))
	}
	p := k.pose(b)
	return entity.ChunkAt(p.x, p.z)
}

func (k *trackedKind[B, S]) file(s *Server, b B) {
	if k.pistonBit != 0 {
		s.pistonPopulated.Or(k.pistonBit)
	}
	if k.chunks == nil {
		return
	}
	ix, filing, pos, id := k.chunks(s), k.filing(b), k.chunkOf(b), k.uuid(b)
	if k.trackWorldChunks {
		ix.AddInWorld(b, filing, pos, id, k.world)
	} else {
		ix.Add(b, filing, pos, id)
	}
}

func (k *trackedKind[B, S]) unfile(b B) {
	if k.chunks != nil {
		k.filing(b).Unfile()
	}
}

func (k *trackedKind[B, S]) byIDLocked(s *Server, w *world.World, id int32) B {
	for _, b := range *k.list(s) {
		if k.id(b) == id && k.world(b) == w && !k.dead(b) {
			return b
		}
	}
	var none B
	return none
}

func (k *trackedKind[B, S]) byID(s *Server, w *world.World, id int32) B {
	mu := k.lock(s)
	mu.Lock()
	defer mu.Unlock()
	return k.byIDLocked(s, w, id)
}

func (k *trackedKind[B, S]) unlistLocked(s *Server, b B) {
	k.unfile(b)
	l := k.list(s)
	for i := range slices.Backward(*l) {
		if any((*l)[i]) == any(b) {
			*l = slices.Delete(*l, i, i+1)
			break
		}
	}
	if k.unlisted != nil {
		k.unlisted(s, b)
	}
}

func (k *trackedKind[B, S]) removeLocked(s *Server, b B) {
	k.unlistLocked(s, b)
	s.entityDestroyed(k.uuid(b))
}

func (k *trackedKind[B, S]) kill(s *Server, b B) {
	if k.before != nil {
		k.before(s, b)
	}
	mu := k.lock(s)
	mu.Lock()
	if k.setDead != nil {
		k.setDead(b)
	}
	if k.hasDead != nil {
		*k.hasDead(s) = true
	}
	if k.unlistOnKill {
		k.unlistLocked(s, b)
	}
	held := k.isHeld != nil && k.isHeld(b)
	var after func()
	if k.leave != nil {
		after = k.leave(s, b)
	}
	mu.Unlock()
	s.entityDestroyed(k.uuid(b))
	if after != nil {
		after()
	}
	if !held {
		s.broadcastWorld(k.world(b), protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{k.id(b)}))
	}
}

func (k *trackedKind[B, S]) teleportTo(s *Server, b B, to player.Position, by string) {
	k.teleportMove(s, b, command.Move{Pos: to}, by)
}

func (k *trackedKind[B, S]) teleportMove(s *Server, b B, m command.Move, by string) {
	k.teleport(s, b, func() {
		var px, py, pz *float64
		var vx, vy, vz float64
		if k.vel != nil {
			px, py, pz = k.vel(b)
			vx, vy, vz = m.Carry(*px, *py, *pz)
		}
		k.setPos(s, b, m.Pos)
		if k.vel != nil {
			*px, *py, *pz = vx, vy, vz
		}
		if m.Command && k.ground != nil {
			*k.ground(b) = true
		}
	})
	if k.label != "" {
		logTeleported(k.label, m.Pos, by)
	}
}

func (k *trackedKind[B, S]) chunkDrift(s *Server) error {
	if k.chunks == nil {
		return nil
	}
	mu := k.lock(s)
	mu.Lock()
	defer mu.Unlock()
	ix, list := k.chunks(s), *k.list(s)
	if ix.Len() != len(list) {
		return fmt.Errorf("%T: %d bodies, %d filed", *new(B), len(list), ix.Len())
	}
	for _, b := range list {
		f := k.filing(b)
		if !ix.Holds(f, k.chunkOf(b)) {
			return fmt.Errorf("%T id %d not filed under its chunk", b, k.id(b))
		}
		if got, ok := ix.ByUUID(k.uuid(b)); !ok || (k.filing(got) != f && !k.dead(b)) {
			return fmt.Errorf("%T id %d not filed under its UUID", b, k.id(b))
		}
	}
	return nil
}

type trackedBody[B any, S any] struct {
	k  *trackedKind[B, S]
	b  B
	t  *bodyTrack[S]
	w  *world.World
	id int32
	p  bodyPose

	now           trackedPosition
	nowOK         bool
	rangeRead     bool
	rangeChunks   int
	broadcastRead bool
	broadcastPct  int

	movedFrom, movedTo trackedPosition
	movedMT            moveTick
	movedPkt           outbound
	movedOK, movedSet  bool
}

func (k *trackedKind[B, S]) sees(b B, p bodyPose, x, z float64, radius int32, pct int) bool {
	r := k.effectiveRange(b)
	return r >= 0 && inTrackingRange(x, z, p.x, p.z, r, pct, radius)
}

func (k *trackedKind[B, S]) effectiveRange(b B) int {
	r := k.rangeChunks
	if k.rangeOf != nil {
		if r = k.rangeOf(b); r == 0 {
			return -1
		}
	}
	if k.passengerRange != nil {
		r = max(r, k.passengerRange(b))
	}
	return r
}

func (k *trackedKind[B, S]) bodies(s *Server) iter.Seq[B] {
	if k.all != nil {
		return k.all(s)
	}
	return slices.Values(*k.list(s))
}

func (k *trackedKind[B, S]) body(b B) trackedBody[B, S] {
	if k.readBody != nil {
		t, w, id, p := k.readBody(b)
		return trackedBody[B, S]{k: k, b: b, t: t, w: w, id: id, p: p}
	}
	return trackedBody[B, S]{k: k, b: b, t: k.track(b), w: k.world(b), id: k.id(b), p: k.pose(b)}
}

func (v *trackedBody[B, S]) sees(c *client, x, z float64, radius int32) bool {
	if c.hides(v.id) {
		return false
	}
	if !v.rangeRead {
		v.rangeRead = true
		v.rangeChunks = v.k.effectiveRange(v.b)
	}
	if v.rangeChunks < 0 {
		return false
	}
	if !v.broadcastRead {
		v.broadcastPct = int(c.srv.entityBroadcastRange.Load())
		v.broadcastRead = true
	}
	return inTrackingRange(x, z, v.p.x, v.p.z, v.rangeChunks, v.broadcastPct, radius)
}

func (v *trackedBody[B, S]) position() trackedPosition {
	if !v.nowOK {
		v.now, v.nowOK = v.p.tracked(), true
	}
	return v.now
}

func (v *trackedBody[B, S]) mark(c *client) *toldBody[S] {
	r := v.record()
	v.t.tracked.set(c, &r)
	return &r
}

func (v *trackedBody[B, S]) record() toldBody[S] {
	var own S
	if v.k.own != nil {
		own = v.k.own(v.b)
	}
	return toldBody[S]{trackedPosition: v.position(), own: own}
}

type moveTick struct {
	gate, forced, resync, teleported, rotationOnly, dismounted bool

	stepTicks int32
}

func (v *trackedBody[B, S]) schedule(synced bool) moveTick {
	interval := v.k.interval
	if v.k.intervalOf != nil {
		interval = v.k.intervalOf(v.b)
	}
	mt := v.t.stepDue(interval, synced)
	if mt.gate && v.k.seat != nil {
		return v.t.ride(mt, v.k.seat(v.b).riding())
	}
	return mt
}

func (v *trackedBody[B, S]) teleportTick() moveTick {
	if v.t.teleported || v.t.wasRiding {
		return v.teleportOrDismount()
	}
	return moveTick{}
}

func (v *trackedBody[B, S]) teleportOrDismount() moveTick {
	mt := v.t.takeTeleport()
	if v.k.seat == nil {
		return mt
	}
	riding := v.k.seat(v.b).riding()
	mt.gate = riding || v.t.wasRiding
	return v.t.ride(mt, riding)
}

func (m *movementSchedule) stepDue(interval int, synced bool) moveTick {
	return m.advance(m.tickCount%interval == 0 || synced)
}

func (m *movementSchedule) advance(due bool) moveTick {
	mt := moveTick{
		gate:   due,
		forced: m.tickCount%forcedPosPeriod == 0,
	}
	m.tickCount++
	m.sinceStep++
	mt.teleported = m.teleported
	if mt.gate {
		mt.stepTicks = m.sinceStep - 1
		m.sinceStep = 1
		m.teleported = false
		m.teleportDelay++
		if m.teleportDelay > teleportResyncAfter {
			m.teleportDelay = 0
			mt.resync = true
		}
	}
	return mt
}

func (m *movementSchedule) ride(mt moveTick, seated bool) moveTick {
	if !mt.gate {
		return mt
	}
	switch {
	case seated:
		mt.rotationOnly = true
		m.wasRiding = true
	case m.wasRiding:
		mt.dismounted = true
		m.wasRiding = false
		m.teleportDelay = 0
	}
	return mt
}

func (m *movementSchedule) takeTeleport() moveTick {
	mt := moveTick{teleported: m.teleported}
	m.teleported = false
	return mt
}

type trackSends struct {
	shows   []outbound
	showTos []showTo
	moves   sendList
}

func (o *trackSends) send() {
	sendShows(o.shows, o.showTos)
	o.moves.send()
}

// Send a list once and never copy it: send returns the shared buckets to the pool.
type sendList struct{ b *sendBuckets }

type sendEntry struct {
	to *client

	w *world.World
	p outbound
}

type sendBuckets struct {
	by      [][]sendEntry
	touched []int
}

var sendBucketPool = sync.Pool{New: func() any { return new(sendBuckets) }}

func (l *sendList) add(c *client, p outbound) { l.addIn(c, nil, p) }

func (l *sendList) fastBucket(slot int) *[]sendEntry {
	if b := l.b; b != nil && slot < len(b.by) {
		if bp := &b.by[slot]; len(*bp) > 0 {
			return bp
		}
	}
	return nil
}

func (l *sendList) bucketSlow(slot int) *[]sendEntry {
	b := l.b
	if b == nil {
		b = sendBucketPool.Get().(*sendBuckets)
		l.b = b
	}
	if slot >= len(b.by) {
		b.by = append(b.by, make([][]sendEntry, slot+1-len(b.by))...)
	}
	bp := &b.by[slot]
	if len(*bp) == 0 {
		b.touched = append(b.touched, slot)
	}
	return bp
}

func (l *sendList) addIn(c *client, w *world.World, p outbound) {
	bp := l.fastBucket(c.slot)
	if bp == nil {
		bp = l.bucketSlow(c.slot)
	}
	*bp = append(*bp, sendEntry{to: c, w: w, p: p})
}

func (l *sendList) addAll(c *client, w *world.World, packets []outbound) {
	if len(packets) == 0 {
		return
	}
	bp := l.fastBucket(c.slot)
	if bp == nil {
		bp = l.bucketSlow(c.slot)
	}
	dst := *bp
	for _, p := range packets {
		dst = append(dst, sendEntry{to: c, w: w, p: p})
	}
	*bp = dst
}

func (l *sendList) send() {
	b := l.b
	if b == nil {
		return
	}
	for _, slot := range b.touched {
		entries := b.by[slot]
		for i := 0; i < len(entries); {
			j := i + 1
			for j < len(entries) && entries[j].to == entries[i].to {
				j++
			}
			entries[i].to.sendOutboundsIn(entries[i:j])
			i = j
		}
		clear(entries)
		b.by[slot] = entries[:0]
	}
	b.touched = b.touched[:0]
	sendBucketPool.Put(b)
	l.b = nil
}

func (v *trackedBody[B, S]) stillSince(tick uint64) (still bool, prevTick uint64) {
	now := settledBody{tick: tick, w: v.w, x: v.p.x, z: v.p.z, reach: v.k.effectiveRange(v.b)}
	prev := v.t.settled
	v.t.settled = now
	return prev.tick+1 == tick && prev.w == now.w && prev.x == now.x && prev.z == now.z && prev.reach == now.reach, prev.tick
}

func unchanged(still bool, changedAt, prevTick uint64) bool { return still && changedAt < prevTick }

func (v *trackedBody[B, S]) settleOrTold(wt trackingWatcher, still bool, prevTick uint64, out *trackSends) (*toldBody[S], bool) {
	if unchanged(still, wt.changedAt, prevTick) {
		return v.t.tracked.get(wt.c)
	}
	return v.settle(wt.c, wt.x, wt.z, wt.chunkRadius, out)
}

func (v *trackedBody[B, S]) settle(c *client, x, z float64, radius int32, out *trackSends) (*toldBody[S], bool) {
	was, seen, packets := v.settlePackets(c, x, z, radius)
	for _, p := range packets {
		out.shows = append(out.shows, p)
		out.showTos = append(out.showTos, showTo{c, v.w})
	}
	return was, seen
}

func (v *trackedBody[B, S]) settlePackets(c *client, x, z float64, radius int32) (*toldBody[S], bool, []outbound) {
	seen := v.sees(c, x, z, radius)
	was, told := v.t.tracked.get(c)
	var packets []outbound
	switch {
	case seen && !told:
		was = v.mark(c)
		packets = v.k.pairing(v.b)
	case !seen && told:
		v.t.tracked.delete(c)
		packets = []outbound{{id: protocol.IDPlayRemoveEntities, data: removeEntitiesPayload([]int32{v.id})}}
		was = nil
	}
	return was, seen, packets
}

func (v *trackedBody[B, S]) moveTold(was *toldBody[S], c *client, mt moveTick, out *trackSends) {
	if packet, ok := v.movePacket(was, mt); ok {
		out.moves.add(c, packet)
	}
}

func (v *trackedBody[B, S]) movePacket(was *toldBody[S], mt moveTick) (outbound, bool) {
	mt.forced = mt.forced || v.k.alwaysPosition
	if !v.k.steppedPath {
		mt.stepTicks = 0
	}
	position := v.position()
	if !mt.forced && !mt.resync && !mt.dismounted && !mt.teleported && !mt.rotationOnly && position == was.trackedPosition {
		return outbound{}, false
	}
	if v.movedSet && was.trackedPosition == v.movedFrom && mt == v.movedMT {
		was.trackedPosition = v.movedTo
		return v.movedPkt, v.movedOK
	}
	from := was.trackedPosition
	packet, ok := v.moveFrom(was, mt, position)
	v.movedFrom, v.movedTo, v.movedMT, v.movedPkt, v.movedOK, v.movedSet = from, was.trackedPosition, mt, packet, ok, true
	return packet, ok
}

func (v *trackedBody[B, S]) moveFrom(was *toldBody[S], mt moveTick, position trackedPosition) (outbound, bool) {
	p := v.p
	if v.k.tellPose != nil {
		p = v.k.tellPose(v.b)
	}
	now, packet, ok := moveDiff(v.id, was.trackedPosition, position, p, mt, mt.stepTicks)
	if !ok && !mt.rotationOnly {
		return outbound{}, false
	}
	was.trackedPosition = now
	return packet, ok
}

func putAbsolute(buf *protocol.Buffer, id int32, abs bodyPose, stepTicks int32, onGround bool) {
	if stepTicks > 0 {
		protocol.PutEntityPositionSyncStepped(buf, id, abs.x, abs.y, abs.z, stepTicks, abs.yaw, abs.pitch, onGround)
	} else {
		protocol.PutEntityPositionSync(buf, id, abs.x, abs.y, abs.z, abs.yaw, abs.pitch, onGround)
	}
}

func moveDiff(id int32, was, now trackedPosition, abs bodyPose, mt moveTick, deltaTicks int32) (told trackedPosition, packet outbound, ok bool) {
	dx, dy, dz := now.x-was.x, now.y-was.y, now.z-was.z
	moved := dx*dx+dy*dy+dz*dz >= movedThresholdSq
	turned := now.yaw != was.yaw || now.pitch != was.pitch

	var buf protocol.Buffer
	var packetID int32
	toldPosition := true
	switch {
	case mt.rotationOnly:
		told = was
		told.x, told.y, told.z = now.x, now.y, now.z
		if !turned {
			return told, outbound{}, false
		}
		packetID = protocol.IDPlayEntityRotation
		buf.Grow(entityPositionRotLen)
		protocol.PutMoveEntityRot(&buf, id, now.yaw, now.pitch, now.onGround)
	case mt.resync || mt.dismounted || mt.teleported && (dx != 0 || dy != 0 || dz != 0 || turned) ||
		now.onGround != was.onGround || !inOneStep(dx, dy, dz):
		packetID = protocol.IDPlayTeleportEntity
		buf.Grow(teleportEntityLen)
		putAbsolute(&buf, id, abs, mt.stepTicks, now.onGround)
	case moved || mt.forced:
		buf.Grow(entityPositionRotLen)
		if turned {
			packetID = protocol.IDPlayEntityPositionRot
			protocol.PutMoveEntityPosRot(&buf, id, int16(dx), int16(dy), int16(dz), now.yaw, now.pitch, deltaTicks, now.onGround)
		} else {
			packetID = protocol.IDPlayEntityPosition
			protocol.PutMoveEntityPos(&buf, id, int16(dx), int16(dy), int16(dz), deltaTicks, now.onGround)
		}
	case turned:
		packetID = protocol.IDPlayEntityRotation
		buf.Grow(entityPositionRotLen)
		protocol.PutMoveEntityRot(&buf, id, now.yaw, now.pitch, now.onGround)
		toldPosition = false
	default:
		return was, outbound{}, false
	}

	if !mt.rotationOnly {
		told = was
		if toldPosition {
			told.x, told.y, told.z, told.onGround = now.x, now.y, now.z, now.onGround
		}
	}
	told.yaw, told.pitch = now.yaw, now.pitch
	return told, outbound{id: packetID, data: buf.Bytes()}, true
}

func (k *trackedKind[B, S]) register(s *Server, b B) { k.enroll(s, b, false) }

func (k *trackedKind[B, S]) hold(s *Server, b B) {
	mu := k.lock(s)
	mu.Lock()
	k.file(s, b)
	v := k.body(b)
	v.t.held = true
	v.t.origin.stamp(v.w, v.p.x, v.p.y, v.p.z)
	mu.Unlock()
}

func (k *trackedKind[B, S]) relocateHeld(s *Server, b B, move func()) bool {
	mu := k.lock(s)
	mu.Lock()
	defer mu.Unlock()
	if !k.track(b).held || k.dead(b) {
		return false
	}
	k.unfile(b)
	move()
	k.file(s, b)
	return true
}

func (k *trackedKind[B, S]) stillHeld(s *Server, b B) bool {
	mu := k.lock(s)
	mu.Lock()
	defer mu.Unlock()
	return !k.dead(b) && k.chunks(s).Contains(k.filing(b))
}

func (k *trackedKind[B, S]) discard(s *Server, b B) {
	mu := k.lock(s)
	mu.Lock()
	k.unfile(b)
	k.track(b).held = false
	mu.Unlock()
	s.forgetEntity(k.uuid(b))
}

func (k *trackedKind[B, S]) publish(s *Server, b B) bool { return k.enroll(s, b, true) }

func (k *trackedKind[B, S]) appendLocked(s *Server, b B) {
	list := k.list(s)
	*list = append(*list, b)
	if k.listed != nil {
		k.listed(s, b)
	}
}

func (k *trackedKind[B, S]) enlistLocked(s *Server, b B) {
	k.appendLocked(s, b)
	k.file(s, b)
}

func (k *trackedKind[B, S]) enroll(s *Server, b B, filed bool) bool {
	w := k.world(b)
	type spot struct {
		c           *client
		x, z        float64
		chunkRadius int32
	}
	s.mu.RLock()
	var spots []spot
	for _, c := range s.clients {
		if c.theWorld() != w {
			continue
		}
		pos := c.player.Position()
		spots = append(spots, spot{c: c, x: pos.X, z: pos.Z, chunkRadius: c.chunkRadius()})
	}

	mu := k.lock(s)
	mu.Lock()
	if filed && (k.dead(b) || !k.chunks(s).Contains(k.filing(b))) {
		k.track(b).held = false
		mu.Unlock()
		s.mu.RUnlock()
		return false
	}
	k.appendLocked(s, b)
	if !filed {
		k.file(s, b)
	}
	v := k.body(b)
	v.t.held = false
	v.t.origin.stamp(w, v.p.x, v.p.y, v.p.z)
	var recipients []*client
	for _, sp := range spots {
		if !k.sees(b, v.p, sp.x, sp.z, sp.chunkRadius, int(s.entityBroadcastRange.Load())) {
			continue
		}
		recipients = append(recipients, sp.c)
		v.mark(sp.c)
	}
	var shown []outbound
	if len(recipients) > 0 {
		shown = k.pairing(b)
	}
	mu.Unlock()
	s.mu.RUnlock()

	sendPacketsToAll(w, recipients, shown)
	return true
}

func (o *entityOrigin) stamp(w *world.World, x, y, z float64) {
	if !o.set && !o.loaded {
		*o = entityOrigin{set: true, dim: w.DimensionName(), x: x, y: y, z: z}
	}
}

func (b *bodyTrack[S]) markOriginLoaded() { b.origin.loaded = true }

func markOriginsLoaded[T interface{ markOriginLoaded() }](ents []T) {
	for _, e := range ents {
		e.markOriginLoaded()
	}
}

// Hold the kind's lock while recording watchers and send the pairing after release.
func (k *trackedKind[B, S]) showLocked(b B, watchers []trackingWatcher) []*client {
	v := k.body(b)
	v.t.origin.stamp(v.w, v.p.x, v.p.y, v.p.z)
	var shown []*client
	for _, wh := range watchers {
		if wh.c.theWorld() != v.w || !k.sees(b, v.p, wh.x, wh.z, wh.chunkRadius, int(wh.c.srv.entityBroadcastRange.Load())) {
			continue
		}
		v.mark(wh.c)
		shown = append(shown, wh.c)
	}
	return shown
}

func (k *trackedKind[B, S]) sendJoin(c *client) error {
	w := c.theWorld()
	here := c.player.Position()
	radius := c.chunkRadius()
	var shown []outbound
	mu := k.lock(c.srv)
	mu.Lock()
	for b := range k.bodies(c.srv) {
		if k.dead(b) || k.world(b) != w {
			continue
		}
		v := k.body(b)
		if !k.sees(b, v.p, here.X, here.Z, radius, int(c.srv.entityBroadcastRange.Load())) {
			v.t.tracked.delete(c)
			continue
		}
		if _, told := v.t.tracked.get(c); told {
			continue
		}
		v.mark(c)
		shown = append(shown, k.pairing(b)...)
	}
	mu.Unlock()
	c.tracking.invalidate()
	return c.writeAll(shown)
}

func (k *trackedKind[B, S]) forget(s *Server, c *client) {
	mu := k.lock(s)
	mu.Lock()
	defer mu.Unlock()
	defer c.tracking.invalidate()
	for b := range k.bodies(s) {
		k.track(b).tracked.delete(c)
	}
}

func (k *trackedKind[B, S]) held(s *Server, c *client, ids []int32) []int32 {
	mu := k.lock(s)
	mu.Lock()
	defer mu.Unlock()
	for b := range k.bodies(s) {
		if _, told := k.track(b).tracked.get(c); told {
			ids = append(ids, k.id(b))
		}
	}
	return ids
}

type observerTracker interface {
	forget(s *Server, c *client)
	held(s *Server, c *client, ids []int32) []int32
}

func observerTrackers() []observerTracker {
	return []observerTracker{
		&itemTracker, &mobTracker, &arrowTracker, &thrownTracker, &bobberTracker,
		&cloudTracker, &orbTracker, &tntTracker, &fireworkTracker, &boatTracker,
		&minecartTracker, &fallingTracker, &paintingTracker, &frameTracker,
		&knotTracker, &standTracker, &endCrystalTracker, &mannequinTracker, &eyeTracker, &fangsTracker, &boltTracker, &fixtureTracker,
	}
}

func (k *trackedKind[B, S]) frozenPass(s *Server, watchers []trackingWatcher) {
	k.pass(s, watchers, false)
}

func (k *trackedKind[B, S]) dormantPass(s *Server, held []B) {
	if len(held) == 0 {
		return
	}
	watchers := s.trackingWatchers()
	near := nearbyTracking(watchers)
	defer near.release()
	var out trackSends
	mu := k.lock(s)
	s.lockTick(mu)
	for _, b := range held {
		if !k.dead(b) {
			k.settleBody(b, watchers, near, false, s.trackingTick(), &out)
		}
	}
	s.unlockTick(mu)
	out.send()
}

func (k *trackedKind[B, S]) pass(s *Server, watchers []trackingWatcher, running bool) {
	k.passUnless(s, watchers, running, nil)
}

func (k *trackedKind[B, S]) passUnless(s *Server, watchers []trackingWatcher, running bool, skip func(B) bool) {
	near := nearbyTracking(watchers)
	defer near.release()
	var out trackSends
	mu := k.lock(s)
	s.lockTick(mu)
	for _, b := range *k.list(s) {
		if !k.dead(b) && (skip == nil || !skip(b)) {
			k.settleBody(b, watchers, near, running, s.trackingTick(), &out)
		}
	}
	s.unlockTick(mu)
	out.send()
}

func (k *trackedKind[B, S]) settleBody(b B, watchers []trackingWatcher, near *nearbyPlayers, running bool, tick uint64, out *trackSends) {
	v := k.body(b)
	var metadata, attributes []byte
	if k.delta != nil {
		metadata = k.delta(b)
	}
	var mt moveTick
	if running || k.alwaysPosition || k.frozenSchedule {
		mt = v.schedule(v.t.takeSync())
	} else {
		mt = v.teleportTick()
	}
	if mt.gate && k.precise != nil && k.precise(b) {
		mt.resync = true
		v.t.teleportDelay = 0
	}
	if mt.gate && k.dirtyAttributes != nil {
		attributes = k.dirtyAttributes(b)
	}
	var motion []byte
	motionDue := false
	if k.motion != nil && mt.gate && !mt.rotationOnly {
		vx, vy, vz := k.motion(b)
		motionDue = v.t.motionDue(vx, vy, vz, true)
	}
	still, prevTick := v.stillSince(tick)
	for _, i := range v.watchers(near) {
		wt := watchers[i]
		if wt.c.theWorld() != v.w {
			continue // crossed to another dimension since the snapshot
		}
		paired := len(out.showTos)
		var was *toldBody[S]
		var seen bool
		if unchanged(still, wt.changedAt, prevTick) {
			was, seen = v.t.tracked.get(wt.c)
		} else {
			was, seen = v.settle(wt.c, wt.x, wt.z, wt.chunkRadius, out)
		}
		if !seen {
			continue
		}
		if mt.gate || mt.teleported && !v.k.steppedPath {
			if motionDue && len(out.showTos) == paired {
				if motion == nil {
					motion = entityVelocityPayload(v.id, v.t.sentVX, v.t.sentVY, v.t.sentVZ)
				}
				out.moves.add(wt.c, outbound{id: protocol.IDPlaySetEntityMotion, data: motion})
			}
			v.moveTold(was, wt.c, mt, out)
		}
		if len(out.showTos) == paired {
			if metadata != nil {
				out.moves.addIn(wt.c, v.w, outbound{id: protocol.IDPlayEntityMetadata, data: metadata})
			}
			if attributes != nil {
				out.moves.addIn(wt.c, v.w, outbound{id: protocol.IDPlayUpdateAttributes, data: attributes})
			}
		}
	}
}

func (k *trackedKind[B, S]) teleport(s *Server, b B, set func()) {
	mu := k.lock(s)
	mu.Lock()
	set()
	k.markTeleportedLocked(s, b)
	mu.Unlock()
}

func (k *trackedKind[B, S]) markTeleportedLocked(s *Server, b B) {
	k.invalidatePistonGrid(s, b)
	k.track(b).teleported = true
}

func (k *trackedKind[B, S]) rotate(s *Server, b B, set func()) {
	mu := k.lock(s)
	mu.Lock()
	set()
	k.track(b).teleported = true
	mu.Unlock()
}

func (k *trackedKind[B, S]) invalidatePistonGrid(s *Server, b B) {
	if k.invalidatePiston == nil {
		return
	}
	w := k.world(b)
	for _, dim := range s.allDims() {
		if dim.w == w {
			k.invalidatePiston(dim)
			return
		}
	}
}

func corners(minX, minY, minZ, maxX, maxY, maxZ float64) [6]float64 {
	return [6]float64{minX, minY, minZ, maxX, maxY, maxZ}
}
