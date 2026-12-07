package server

import (
	"cmp"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const airBlockState uint16 = 0

func (c *client) blockRange() float64 {
	var r float64
	c.player.Attributes(func(a *player.Attributes) {
		r = a.Value(registry.AttributeBlockInteractionRange)
	})
	return r
}

func (c *client) entityRange() float64 {
	var r float64
	c.player.Attributes(func(a *player.Attributes) {
		r = a.Value(registry.AttributeEntityInteractionRange)
	})
	return r
}

func (c *client) withinAttackRange(minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	pos := c.player.Position()
	return rules.WithinAttackRange(c.heldItem(protocol.HandMain), c.player.GameMode() == protocol.GameModeCreative, c.entityRange(),
		pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z, minX, minY, minZ, maxX, maxY, maxZ)
}

func blockUpdate(x, y, z int32, state uint16) []byte {
	var b protocol.Buffer
	putBlockUpdate(&b, x, y, z, state)
	return b.Bytes()
}

func putBlockUpdate(b *protocol.Buffer, x, y, z int32, state uint16) {
	b.PutPosition(x, y, z)
	b.PutVarInt(int32(state))
}

func putSectionBlocks(b *protocol.Buffer, key [3]int32, entries []int64) {
	b.PutI64(world.PackSectionPos(key[0], key[2], key[1]))
	b.PutVarInt(int32(len(entries)))
	for _, entry := range entries {
		b.PutVarLong(entry)
	}
}

type sectionBlockGroup struct {
	key     [3]int32
	changes []world.BlockChange
}

type sectionBlockScratch struct {
	sections map[[3]int32]int
	groups   []sectionBlockGroup
	entries  []int64
	viewers  []*client
	packet   protocol.Buffer
}

var sectionBlockScratches = sync.Pool{New: func() any {
	return &sectionBlockScratch{sections: make(map[[3]int32]int)}
}}

func (s *Server) tellSectionBlocks(w *world.World, changes []world.BlockChange) {
	if len(changes) == 0 {
		return
	}
	scratch := sectionBlockScratches.Get().(*sectionBlockScratch)
	for _, ch := range changes {
		key := [3]int32{ch.X >> 4, ch.Z >> 4, ch.Y >> 4}
		i, ok := scratch.sections[key]
		if !ok {
			i = len(scratch.sections)
			scratch.sections[key] = i
			if i == len(scratch.groups) {
				scratch.groups = append(scratch.groups, sectionBlockGroup{})
			}
			group := &scratch.groups[i]
			group.key = key
			group.changes = group.changes[:0]
		}
		group := &scratch.groups[i]
		group.changes = append(group.changes, ch)
	}
	groups := scratch.groups[:len(scratch.sections)]
	slices.SortFunc(groups, func(left, right sectionBlockGroup) int {
		a, b := left.key, right.key
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]), cmp.Compare(a[2], b[2]))
	})
	var chunk world.ChunkPos
	for i, group := range groups {
		key, changed := group.key, group.changes
		if pos := (world.ChunkPos{X: key[0], Z: key[1]}); i == 0 || pos != chunk {
			chunk = pos
			scratch.viewers = s.appendChunkRecipients(scratch.viewers[:0], w, nil, chunk)
		}
		if len(scratch.viewers) == 0 {
			continue
		}
		scratch.packet.Reset()
		packetID := int32(protocol.IDPlayBlockUpdate)
		if len(changed) == 1 {
			ch := changed[0]
			putBlockUpdate(&scratch.packet, ch.X, ch.Y, ch.Z, ch.State)
		} else {
			packetID = protocol.IDPlaySectionBlocks
			scratch.entries = slices.Grow(scratch.entries[:0], len(changed))[:len(changed)]
			for i, ch := range changed {
				scratch.entries[i] = int64(ch.State)<<12 | int64(ch.X&15)<<8 | int64(ch.Z&15)<<4 | int64(ch.Y&15)
			}
			putSectionBlocks(&scratch.packet, key, scratch.entries)
		}
		data := slices.Clone(scratch.packet.Bytes())
		sendToAll(w, scratch.viewers, outbound{id: packetID, data: data})
		for _, ch := range changed {
			s.broadcastBlockEntityIfNeeded(w, ch.X, ch.Y, ch.Z, ch.State)
		}
	}
	clear(scratch.sections)
	clear(scratch.viewers[:cap(scratch.viewers)])
	scratch.viewers = scratch.viewers[:0]
	sectionBlockScratches.Put(scratch)
}

var hasBlockEntityBlock = registry.BlocksOf(func(b registry.Block) bool {
	_, ok := registry.BlockEntityTypes[b.Name()]
	return ok
})

var blockEntitySendsUpdate = func() (types [1 << 8]bool) {
	for name, sends := range registry.UpdatePacketBlockEntityTypes {
		if kind, ok := world.BlockEntityKindByName(name); ok {
			types[kind] = sends
		}
	}
	return types
}()

func (s *Server) broadcastBlockEntityIfNeeded(w *world.World, x, y, z int32, state uint16) {
	if !hasBlockEntityBlock[registry.BlockOf(state)] {
		return
	}
	if be := w.BlockEntity(x, y, z); be != nil {
		if blockEntitySendsUpdate[be.Kind] {
			var compound nbt.Compound
			be.Use(func(b *world.BlockEntity) { compound = b.UpdateTag() })
			s.broadcastBlockEntityData(w, x, y, z, be.Kind.Name(), compound)
		}
		return
	}
	if tag, ok := w.BlockEntityTag(x, y, z); ok {
		id, _ := nbt.Get[nbt.String](tag, "id")
		if registry.UpdatePacketBlockEntityTypes[string(id)] {
			s.broadcastCarriedBlockEntity(w, x, y, z, string(id), tag)
		}
	}
}

func (s *Server) tellCarriedBlockEntity(w *world.World, x, y, z int32, entityType string) {
	if !registry.UpdatePacketBlockEntityTypes[entityType] {
		return
	}
	if tag, ok := w.BlockEntityTag(x, y, z); ok {
		s.broadcastCarriedBlockEntity(w, x, y, z, entityType, tag)
	}
}

func (s *Server) broadcastCarriedBlockEntity(w *world.World, x, y, z int32, entityType string, tag nbt.Compound) {
	compound := world.CarriedUpdateTag(entityType, tag, world.TrialSpawnerActive(w.BlockAt(x, y, z)))
	s.broadcastBlockEntityData(w, x, y, z, entityType, compound)
}

func (s *Server) broadcastBlockEntityData(w *world.World, x, y, z int32, entityType string, compound nbt.Compound) {
	data, err := nbt.EncodeNetwork(compound)
	if err != nil {
		return
	}
	var out protocol.Buffer
	out.PutPosition(x, y, z)
	out.PutVarInt(world.BlockEntityTypeID(entityType))
	out.PutRaw(data)
	s.broadcastBlockChunkExcept(w, nil, x, z, protocol.IDPlayBlockEntityData, out.Bytes())
}

func worldEvent(event int32, x, y, z int32, data int32) []byte {
	var b protocol.Buffer
	b.PutI32(event)
	b.PutPosition(x, y, z)
	b.PutI32(data)
	b.PutBool(false) // do not disable relative volume
	return b.Bytes()
}

func blockOf(x, y, z float64) (bx, by, bz int32) {
	return int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))
}

func worldEventGlobal(event int32, x, y, z int32, data int32) []byte {
	var b protocol.Buffer
	b.PutI32(event)
	b.PutPosition(x, y, z)
	b.PutI32(data)
	b.PutBool(true) // disable relative volume
	return b.Bytes()
}

func putSoundSeed(b *protocol.Buffer) {
	b.PutI64(rand.Int64())
}

func ackBlockChange(seq int32) []byte {
	var b protocol.Buffer
	b.PutVarInt(seq)
	return b.Bytes()
}

func (c *client) changeBlock(x, y, z int32, state uint16) error {
	c.setUsedBlock(c.theWorld(), x, y, z, state)
	return nil
}

func (c *client) ackBlock(seq int32) {
	for {
		pending := c.pendingAck.Load()
		if seq <= pending || c.pendingAck.CompareAndSwap(pending, seq) {
			return
		}
	}
}

// The dig lock guards the connection reader and tick's shared dig state.
type digState struct {
	mu sync.Mutex

	begun     bool
	x, y, z   int32
	startTick int64

	digging bool

	delayed    bool
	dx, dy, dz int32
	dstart     int64

	lastStage int32

	face int32
}

type destroyStage struct {
	x, y, z, stage int32
}

func (c *client) sendDestroyStages(stages []destroyStage) {
	w := c.theWorld()
	for _, s := range stages {
		var b protocol.Buffer
		b.PutVarInt(c.player.EntityID)
		b.PutPosition(s.x, s.y, s.z)
		b.PutU8(uint8(s.stage))
		c.srv.broadcastNearExcept(w, c, float64(s.x), float64(s.y), float64(s.z),
			rules.DestroyStageRange, protocol.IDPlayBlockDestruction, b.Bytes())
	}
}

// The caller holds the dig lock.
func (c *client) incrementDestroyProgress(state uint16, x, y, z int32, startTick int64, out *[]destroyStage) float32 {
	progress := c.destroyProgress(state) * (float32(c.digTicksInTick()-startTick) + 1)
	if stage := rules.DestroyStage(progress); stage != c.dig.lastStage {
		*out = append(*out, destroyStage{x, y, z, stage})
		c.dig.lastStage = stage
	}
	return progress
}

func (c *client) digTicksInTick() int64 {
	return int64(c.srv.ticksRun.Load()) + 1
}

func (c *client) startDig(x, y, z int32, progress float32) {
	d := &c.dig
	var out []destroyStage
	defer func() { c.sendDestroyStages(out) }()
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.digging {
		w := c.theWorld()
		c.send(protocol.IDPlayBlockUpdate, blockUpdate(d.x, d.y, d.z, w.BlockAt(d.x, d.y, d.z)))
	}
	d.begun = true
	d.digging = true
	d.x, d.y, d.z = x, y, z
	d.startTick = int64(c.srv.ticksRun.Load())
	d.lastStage = rules.DestroyStage(progress)
	out = append(out, destroyStage{x, y, z, d.lastStage})
}

func (c *client) stopDigging(x, y, z int32) {
	d := &c.dig
	var out []destroyStage
	breakNow := false
	defer func() { c.sendDestroyStages(out) }()
	// Release the dig lock before listeners can wait on the tick.
	defer func() {
		if breakNow {
			c.destroyBlock(x, y, z, false)
		}
	}()
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.begun || d.x != x || d.y != y || d.z != z {
		return
	}
	w := c.theWorld()
	state := w.BlockAt(x, y, z)
	if state == airBlockState {
		return
	}
	p := c.destroyProgress(state)
	if p*(float32(int64(c.srv.ticksRun.Load())-d.startTick)+1) >= 0.7 {
		d.digging = false
		out = append(out, destroyStage{x, y, z, -1})
		breakNow = true
		return
	}
	if !d.delayed {
		d.digging = false
		d.delayed = true
		d.dx, d.dy, d.dz = x, y, z
		d.dstart = d.startTick
	}
}

func (c *client) isDigging() bool {
	c.dig.mu.Lock()
	defer c.dig.mu.Unlock()
	return c.dig.digging
}

func (c *client) abortDig(x, y, z int32) {
	c.pluginBlockDamageAbort(x, y, z)
	d := &c.dig
	var out []destroyStage
	defer func() { c.sendDestroyStages(out) }()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.digging = false
	if d.begun && (d.x != x || d.y != y || d.z != z) {
		out = append(out, destroyStage{d.x, d.y, d.z, -1})
	}
	out = append(out, destroyStage{x, y, z, -1})
}

func (c *client) clearDigStage() {
	d := &c.dig
	d.mu.Lock()
	var out []destroyStage
	if d.delayed {
		out = append(out, destroyStage{d.dx, d.dy, d.dz, -1})
	} else if d.digging {
		out = append(out, destroyStage{d.x, d.y, d.z, -1})
	}
	d.mu.Unlock()
	c.sendDestroyStages(out)
}

func (c *client) resetDig() {
	d := &c.dig
	d.mu.Lock()
	defer d.mu.Unlock()
	// Keep the deferred unlock paired with the mutex instance it acquired.
	d.begun, d.x, d.y, d.z, d.startTick = false, 0, 0, 0, 0
	d.digging = false
	d.delayed, d.dx, d.dy, d.dz, d.dstart = false, 0, 0, 0, 0
	d.lastStage = -1
	d.face = 0
}

func (c *client) tickDig() {
	d := &c.dig
	var out []destroyStage
	var ev struct {
		x, y, z, event, data int32
		send                 bool
	}
	defer func() {
		c.sendDestroyStages(out)
		if ev.send {
			c.srv.broadcastLevelEvent(c.theWorld(), ev.event, ev.x, ev.y, ev.z, ev.data)
		}
	}()
	var breakAt *[3]int32
	defer func() {
		if breakAt != nil {
			c.destroyBlock(breakAt[0], breakAt[1], breakAt[2], true)
		}
	}()
	d.mu.Lock()
	defer d.mu.Unlock()
	w := c.theWorld()
	if d.delayed {
		state := w.BlockAt(d.dx, d.dy, d.dz)
		if state == airBlockState {
			d.delayed = false
			return
		}
		if c.incrementDestroyProgress(state, d.dx, d.dy, d.dz, d.dstart, &out) >= 1 {
			d.delayed = false
			breakAt = &[3]int32{d.dx, d.dy, d.dz}
		}
		return
	}
	if d.digging {
		state := w.BlockAt(d.x, d.y, d.z)
		if state == airBlockState {
			out = append(out, destroyStage{d.x, d.y, d.z, -1})
			d.lastStage = -1
			d.digging = false
		} else {
			c.incrementDestroyProgress(state, d.x, d.y, d.z, d.startTick, &out)
			ev.event = protocol.WorldEventDestroyProgress
			if (c.digTicksInTick()-d.startTick)%4 == 0 {
				ev.event = protocol.WorldEventDestroyProgressSound
			}
			ev.x, ev.y, ev.z, ev.data, ev.send = d.x, d.y, d.z, d.face, true
		}
	}
}

func (c *client) flushBlockAck() {
	if seq := c.pendingAck.Swap(-1); seq >= 0 {
		if hook := c.srv.beforeAckHook; hook != nil {
			hook()
		}
		c.srv.flushBlockChanges(c.theWorld())
		c.send(protocol.IDPlayAckBlockChange, ackBlockChange(seq))
	}
}

// Tag the pending ack with the interaction's world so dimension changes drop it.
func (c *client) useItemOnTail(w *world.World, x, y, z int32, face int32) error {
	c.sendIn(w, protocol.IDPlayBlockUpdate, blockUpdate(x, y, z, w.BlockAt(x, y, z)))
	off := protocol.FaceOffset[face]
	c.sendIn(w, protocol.IDPlayBlockUpdate, blockUpdate(x+off[0], y+off[1], z+off[2],
		w.BlockAt(x+off[0], y+off[1], z+off[2])))
	return nil
}

func (c *client) sendBuildLimit(tooHigh bool, limit int32) {
	key := "build.tooLow"
	if tooHigh {
		key = "build.tooHigh"
	}
	c.send(protocol.IDPlaySystemChat, systemChatPayload(protocol.Text{
		Translate: key,
		With:      []protocol.Text{{Text: strconv.Itoa(int(limit))}},
		Color:     protocol.ColorRed,
	}, true))
}

var facingDelta = map[string][2]int32{
	"north": {0, -1}, "south": {0, 1}, "west": {-1, 0}, "east": {1, 0},
}

var facingDelta3 = map[string][3]int32{
	"down": {0, -1, 0}, "up": {0, 1, 0},
	"north": {0, 0, -1}, "south": {0, 0, 1}, "west": {-1, 0, 0}, "east": {1, 0, 0},
}

func pairPartner(w *world.World, state uint16, x, y, z int32) (px, py, pz int32, ok bool) {
	if registry.BlockOf(state) == registry.BlockPistonHead {
		facing := registry.StateValue(state, registry.PropFacing)
		d, known := facingDelta3[facing]
		if !known {
			return 0, 0, 0, false
		}
		bx, by, bz := x-d[0], y-d[1], z-d[2]
		baseState := w.BlockAt(bx, by, bz)
		want := registry.BlockPiston
		if registry.StateValue(state, registry.PropType) == "sticky" {
			want = registry.BlockStickyPiston
		}
		if registry.BlockOf(baseState) != want || !registry.StateBool(baseState, registry.PropExtended) ||
			registry.StateValue(baseState, registry.PropFacing) != facing {
			return 0, 0, 0, false
		}
		return bx, by, bz, true
	}
	if int(state) >= registry.StateCount {
		return 0, 0, 0, false
	}
	if registry.StateValue(state, registry.PropHalf) == "upper" && (registry.BlockOf(state).InGroup(registry.GroupDoor) || registry.BlockOf(state).IsDoublePlant()) {
		if !world.IsLowerHalfBelow(w, registry.BlockOf(state), x, y, z) {
			return 0, 0, 0, false
		}
		return x, y - 1, z, true
	}
	if registry.StateValue(state, registry.PropPart) == "foot" {
		d, known := facingDelta[registry.StateValue(state, registry.PropFacing)]
		if !known {
			return 0, 0, 0, false
		}
		return x + d[0], y, z + d[1], true
	}
	return 0, 0, 0, false
}

func (c *client) breaksPartnerDropless(state uint16) bool {
	if c.player.GameMode() == protocol.GameModeCreative {
		return true
	}
	b := registry.BlockOf(state)
	return b.InGroup(registry.GroupDoor) && registry.RequiresCorrectTool(b) &&
		!rules.StackCorrectForDrops(c.heldItem(protocol.HandMain), b)
}

func (c *client) cracksDecoratedPot() bool {
	held := c.heldItem(protocol.HandMain)
	if held.Empty() || !registry.Item(held.ItemID).InTag(registry.ItemTagIDBreaksDecoratedPots) {
		return false
	}
	for id := range held.Enchantments {
		if registry.EnchantmentInTag(id, "minecraft:prevents_decorated_pot_shattering") {
			return false
		}
	}
	return true
}

func (c *client) cutsTripwireWithShears() bool {
	held := c.heldItem(protocol.HandMain)
	return !held.Empty() && held.ItemID == int32(registry.ItemShears)
}

func (c *client) destroyProgress(state uint16) float32 {
	if _, _, ok := registry.BlockStateName(state); !ok {
		return 0
	}
	pos := c.player.Position()
	dims := c.dims(c.player.Appearance().Pose)
	_, eyesInWater, _ := entity.BoxInWater(c.theWorld(), pos.X, pos.Y, pos.Z,
		dims.Width, dims.Height, pos.Y+dims.EyeHeight)
	haste, fatigue := rules.DigEffects(c.player.Effects())
	d := rules.Digger{
		EyesInWater: eyesInWater, OnGround: pos.OnGround,
		Haste: haste, MiningFatigue: fatigue,
	}
	c.player.Inventory(func(inv *player.Inventory) {
		d.Held = inv.Slots[player.HotbarSlot+int(inv.Selected)]
	})
	c.player.Attributes(func(a *player.Attributes) {
		d.MiningEfficiency = a.Value(registry.AttributeMiningEfficiency)
		d.BlockBreakSpeed = a.Value(registry.AttributeBlockBreakSpeed)
		d.SubmergedMiningSpeed = a.Value(registry.AttributeSubmergedMiningSpeed)
	})
	return rules.DestroyProgress(registry.BlockOf(state), d)
}

func (c *client) destroyBlock(x, y, z int32, onTick bool) {
	w := c.theWorld()
	if c.holdsDebugStick(protocol.HandMain) {
		c.debugStick(protocol.HandMain, x, y, z, false)
		c.sendIn(w, protocol.IDPlayBlockUpdate, blockUpdate(x, y, z, w.BlockAt(x, y, z)))
		return
	}
	if c.player.GameMode() == protocol.GameModeCreative &&
		!rules.StackCanDestroyInCreative(c.heldItem(protocol.HandMain)) {
		c.sendIn(w, protocol.IDPlayBlockUpdate, blockUpdate(x, y, z, w.BlockAt(x, y, z)))
		return
	}
	state := w.BlockAt(x, y, z)
	if rules.IsGameMasterBlock(registry.BlockOf(state)) && !c.canUseGameMasterBlocks() {
		c.srv.markChanged(w, x, y, z)
		return
	}
	if rules.BlockActionRestricted(c.player.GameMode(), c.heldItem(protocol.HandMain), adventureTarget(w, x, y, z, state)) {
		c.sendIn(w, protocol.IDPlayBlockUpdate, blockUpdate(x, y, z, state))
		return
	}
	held := c.heldItem(protocol.HandMain)
	cancelled, loot := c.pluginBlockBreak(w, x, y, z, state, held, onTick)
	if cancelled {
		c.srv.markChanged(w, x, y, z)
		return
	}
	var spawns []func()
	if state != airBlockState {
		if c.breaksPartnerDropless(state) {
			if px, py, pz, ok := pairPartner(w, state, x, y, z); ok {
				partner := w.BlockAt(px, py, pz)
				if partner != airBlockState {
					c.srv.broadcastLevelEventExcept(w, c,
						protocol.WorldEventBlockBreak, px, py, pz, int32(partner))

					replacement := world.RemovalLeaves(partner)
					if w.SetBlock(px, py, pz, replacement) {
						c.srv.markChanged(w, px, py, pz)
						c.srv.blockChanged(w, px, py, pz, partner)
					}
				}
			}
		}
		name, _, known := registry.BlockStateName(state)
		block := registry.BlockOf(state)
		if known && block.InTag(registry.TagIDGuardedByPiglins) {
			c.angerNearbyPiglins(false)
		}
		if known && block == registry.BlockTnt && registry.StateBool(state, registry.PropUnstable) &&
			c.player.GameMode() != protocol.GameModeCreative {
			c.srv.primeTNT(w, world.TNTPrime{X: x, Y: y, Z: z})
		}
		if be := w.BlockEntity(x, y, z); be != nil && be.Kind == world.KindShulkerBox {
			if c.player.GameMode() == protocol.GameModeCreative {
				be.Use(w.UnpackLoot)
			} else {
				c.unpackLootFor(w, be)
			}
		}
		if known && c.player.GameMode() == protocol.GameModeCreative {
			c.dropCreativeShulkerBox(x, y, z, state)
			c.dropCreativeHive(x, y, z, state)
		}
		if known && block == registry.BlockTripwire && c.cutsTripwireWithShears() {
			if disarmed, ok := registry.WithBool(state, registry.PropDisarmed, true); ok {
				w.SetBlock(x, y, z, disarmed)
				state = disarmed
			}
		}
		if known && block == registry.BlockCreakingHeart {
			c.srv.creakingHeartBroken(w, x, y, z, state, c.player.GameMode())
		}
		if known && block == registry.BlockDecoratedPot && c.cracksDecoratedPot() {
			if cracked, ok := registry.WithBool(state, registry.PropCracked, true); ok {
				w.SetBlock(x, y, z, cracked)
				state = cracked
			}
		}
		if rules.IsFire(state) {
			c.srv.broadcastLevelEvent(w,
				protocol.WorldEventFireExtinguish, x, y, z, 0)

		} else {
			c.srv.broadcastLevelEventExcept(w, c,
				protocol.WorldEventBlockBreak, x, y, z, int32(state))

		}
		c.srv.gameEvent(w, rules.GameEventBlockDestroy, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5,
			c.gameEventContext(state))
		release := c.collectHive(x, y, z, state)
		if c.player.GameMode() != protocol.GameModeCreative && rules.StackIsTool(held) {
			c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
		}
		h, ok := registry.Hardness(registry.BlockOf(state))
		if (!rules.IsFire(state) && held.ItemID == int32(registry.ItemShears)) || (ok && h != 0) {
			c.wearHeld(protocol.HandMain, rules.StackDamagePerBlock(held))
		}
		drops := c.dropBrokenBlock(x, y, z, state, held, loot)
		if drops == nil && loot != nil && loot.experience > 0 {
			drops = func() { c.srv.spawnOrbs(w, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, loot.experience) }
		}
		spawns = append(spawns, c.breakContainer(x, y, z, state), drops, release)
		harvests := rules.HasCorrectToolForDrops(held, registry.BlockOf(state))
		if known && c.player.GameMode() != protocol.GameModeCreative && harvests {
			c.awardStat(player.Stat{Type: registry.StatTypeMined, Key: registry.BlockIDs[name]}, 1)
		}
		if c.player.GameMode() != protocol.GameModeCreative && harvests {
			c.exhaust(rules.MineExhaustion)
		}
	}
	_ = c.changeBlock(x, y, z, world.RemovalLeaves(state))
	if registry.BlockOf(state) == registry.BlockTurtleEgg && c.player.GameMode() != protocol.GameModeCreative {
		broke := c.srv.physicsFor(w).DecreaseTurtleEgg(x, y, z, state)
		c.srv.announceTurtleEggBreak(w, x, y, z, broke)
	}
	if registry.BlockOf(state) == registry.BlockIce && c.player.GameMode() != protocol.GameModeCreative &&
		rules.ToolOf(held).Enchantments["minecraft:silk_touch"] == 0 && !w.WaterEvaporates(x, y, z) {
		below := w.BlockAt(x, y-1, z)
		if registry.BlockOf(below).InTag(registry.TagIDIceMeltsWhenDestroyedAbove) || registry.BlockOf(below) == registry.BlockWater || registry.BlockOf(below) == registry.BlockLava {
			_ = c.changeBlock(x, y, z, registry.BlockWater.DefaultState())
		}
	}
	if slices.ContainsFunc(spawns, func(f func()) bool { return f != nil }) {
		c.srv.flushBlockChanges(w)
	}
	for _, spawn := range spawns {
		if spawn != nil {
			spawn()
		}
	}
}

func (s *Server) blockDestroyed(w *world.World, x, y, z int32, old uint16) {
	s.gameEvent(w, rules.GameEventBlockDestroy, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5,
		rules.GameEventContext{Affected: old})
}

func (s *Server) destroyBlockContents(w *world.World, x, y, z int32, old uint16) bool {
	return s.destroyBlockContentsBy(w, x, y, z, old, "")
}

func (s *Server) destroyBlockContentsBy(w *world.World, x, y, z int32, old uint16, entityType string) bool {
	return s.destroyBlockContentsLoot(w, x, y, z, old, entityType, true)
}

func (s *Server) destroyBlockContentsLoot(w *world.World, x, y, z int32, old uint16, entityType string, drops bool) bool {
	if old == airBlockState {
		return false
	}
	if world.IsAirState(old) {
		return false
	}
	if !rules.IsFire(old) {
		s.tellEffect(w, world.Effect{LevelEvent: 2001, LevelEventData: int32(old), X: x, Y: y, Z: z})
	}
	ctx := s.brokenBlockLootContext(w, x, y, z, old, nil)
	ctx.This.Type = entityType
	container, customName := s.breakBlockEntity(w, x, y, z, old, true, func(_ *world.BlockEntity, spills []protocol.ItemStack) {
		s.spillContainer(w, x, y, z, spills)
	})
	ctx.Container = container
	if customName != nil {
		ctx.CustomName = customName
	}
	if !drops {
		return world.RemovalLeaves(old) != old
	}
	s.rollBlockLoot(w, x, y, z, old, &ctx)
	if rules.IsInfestedBlock(registry.BlockOf(old)) {
		s.spawnInfestation(w, x, y, z)
	}
	return world.RemovalLeaves(old) != old
}

func (c *client) placeBlock(hand, x, y, z int32, ctx rules.PlacementContext) error {
	c.blockUseConsumed = false
	c.defaultBlockUsed = false
	c.itemUsedOn = false
	if c.player.GameMode() == protocol.GameModeSpectator {
		opened, err := c.spectatorUseBlock(x, y, z)
		if err != nil {
			return err
		}
		c.blockUseConsumed = opened
		return c.useItemOnTail(c.theWorld(), x, y, z, ctx.Face)
	}
	face := ctx.Face
	if face < 0 || int(face) >= len(protocol.FaceOffset) {
		return c.useItemOnTail(c.theWorld(), x, y, z, ctx.Face)
	}
	w := c.theWorld()
	if !c.suppressUsingBlock() && !c.denyBlockUse {
		if use := c.useItemOnBlock(hand, x, y, z, ctx); use != rules.BlockUsePass {
			c.blockUseConsumed = true
			c.defaultBlockUsed = use == rules.BlockUseDefault
			c.itemUsedOn = use == rules.BlockUseItem
			return c.useItemOnTail(w, x, y, z, ctx.Face)
		}
		if used, err := c.primeTntWithSteel(hand, x, y, z); used {
			c.useSwing = swingPredicted
			c.blockUseConsumed = true
			if err == nil {
				err = c.useItemOnTail(w, x, y, z, ctx.Face)
			}
			return err
		}
		if handled, err := c.useLeadOnFence(hand, x, y, z); handled {
			c.blockUseConsumed = true
			c.defaultBlockUsed = hand == protocol.HandMain
			if err != nil {
				return err
			}
			return c.useItemOnTail(w, x, y, z, ctx.Face)
		}
		if !rules.ModeMayBuild(c.player.GameMode()) && blockUseNeedsMayBuild(w.BlockAt(x, y, z)) {
			return c.useItemOnTail(w, x, y, z, ctx.Face)
		}
		if used, err := c.useBlock(hand, x, y, z, ctx); used {
			c.blockUseConsumed = true
			c.defaultBlockUsed = hand == protocol.HandMain
			if err == nil {
				err = c.useItemOnTail(w, x, y, z, ctx.Face)
			}
			return err
		}
	}
	if c.denyItemUse {
		return c.useItemOnTail(w, x, y, z, ctx.Face)
	}
	if !rules.ModeMayBuild(c.player.GameMode()) &&
		!rules.CanPlaceOnInAdventureMode(c.heldItem(hand), adventureTarget(w, x, y, z, w.BlockAt(x, y, z))) {
		return c.useItemOnTail(w, x, y, z, ctx.Face)
	}
	u := useOnClick{hand: hand, x: x, y: y, z: z, ctx: ctx}
	if used, err := c.useHeldItemOn(u); used {
		if err != nil {
			return err
		}
		return c.useItemOnTail(w, x, y, z, ctx.Face)
	}
	item := registry.Item(c.heldItem(hand).ItemID)
	consumed, err := c.placeHeldBlock(w, hand, x, y, z, ctx)
	if err != nil {
		return err
	}
	if _, block := item.Block(); !consumed && block {
		c.useSwing = swingPredicted
		consumed, err = c.useBlockTransformer(hand, x, y, z, face)
		if err != nil {
			return err
		}
		c.itemUsedOn = consumed
		if !consumed {
			c.useSwing = swingNone
		}
	}
	if consumed && item == registry.ItemPowderSnowBucket && c.player.GameMode() != protocol.GameModeCreative {
		c.filledResult(hand, protocol.ItemStack{ItemID: int32(registry.ItemBucket), Count: 1}, false)
	}
	return c.useItemOnTail(w, x, y, z, ctx.Face)
}

func (c *client) placeHeldBlock(w *world.World, hand, x, y, z int32, ctx rules.PlacementContext) (placed bool, err error) {
	stack := c.heldItem(hand)
	if stack.Empty() {
		return false, nil
	}
	block, ok := registry.Item(stack.ItemID).Block()
	if !ok {
		return false, nil
	}
	defaultState := block.DefaultState()
	if rules.IsGameMasterBlock(registry.BlockOf(defaultState)) && !c.canUseGameMasterBlocks() {
		return false, nil
	}
	plan, fits := rules.PlanBlockPlacement(w, c.srv.physicsFor(w), block, defaultState, ctx, x, y, z, rand.IntN)
	if plan.TooHigh {
		c.sendBuildLimit(true, w.MinY()+w.Height()-1)
	}
	if !fits {
		return false, nil
	}
	placedBlock, state := plan.Block, plan.State
	nx, ny, nz := plan.X, plan.Y, plan.Z
	upper, triggered := plan.Upper, plan.Triggered
	if c.srv.obstructed(w, nx, ny, nz, state) {
		return false, nil
	}
	if registry.BlockOf(state) == registry.BlockCreakingHeart {
		state = world.CreakingHeartPlacedState(w, state, nx, ny, nz)
	}
	if registry.BlockOf(state) == registry.BlockPotentSulfur {
		state, _ = world.PotentSulfurState(w.BlockAt, state, nx, ny, nz)
	}
	if registry.BlockOf(state) == registry.BlockLectern && c.canUseGameMasterBlocks() {
		if _, tag, ok := stack.BlockEntityDataOf(); ok {
			if _, has := tag["Book"]; has {
				if next, ok := registry.WithBool(state, registry.PropHasBook, true); ok {
					state = next
				}
			}
		}
	}
	if props, ok := stack.BlockStatePropertiesOf(); ok {
		state = rules.BlockStateFromItemComponent(state, props)
		if registry.BlockOf(state).IsDoublePlant() {
			upper = rules.DoublePlantUpper(w, state, nx, ny, nz)
		}
	}
	old := w.BlockAt(nx, ny, nz)
	if c.pluginBlockPlace(hand, nx, ny, nz, state, [3]int32{x, y, z}, stack, upper) {
		return false, nil
	}
	policy := writeLight | writeLightAfter
	if triggered {
		policy |= writeCrafter
	}
	if c.srv.writeBlock(w, nx, ny, nz, state, nil, policy) {
		placed = true
		if registry.BlockOf(state).InGroup(registry.GroupDoor) {
			if upper, ok := registry.WithProp(state, registry.PropHalf, "upper"); ok {
				c.srv.placePartner(w, nx, ny+1, nz, upper, airBlockState)
			}
		}
		if upper != 0 {
			c.srv.placePartner(w, nx, ny+1, nz, upper, w.BlockAt(nx, ny+1, nz))
		}
		if registry.BlockOf(state).InGroup(registry.GroupBed) {
			if hd, known := facingDelta[registry.StateValue(state, registry.PropFacing)]; known {
				if head, ok := registry.WithProp(state, registry.PropPart, "head"); ok {
					hx, hy, hz := nx+hd[0], ny, nz+hd[1]
					c.srv.placePartner(w, hx, hy, hz, head, airBlockState)
				}
			}
		}
		if registry.BlockOf(state) == registry.BlockPaleMossCarpet {
			if topper, ok := world.MossyCarpetTopper(w, nx, ny, nz, func() bool { return c.srv.levelRng.Intn(2) == 1 }); ok {
				c.srv.placePartner(w, nx, ny+1, nz, topper, w.BlockAt(nx, ny+1, nz))
				c.srv.updateNeighborShapes(w, nx, ny+1, nz)
			}
		}
		c.containerPlaced(state, nx, ny, nz, stack)
		c.structureBlockPlaced(w, placedBlock, nx, ny, nz)
		c.commandBlockPlaced(w, placedBlock, nx, ny, nz, stack)
		c.signPlaced(placedBlock, nx, ny, nz, stack)
		w.EnsureBlockEntityForBlock(nx, ny, nz)
		c.carriedComponentsPlaced(w, placedBlock, nx, ny, nz, stack)
		if be := w.BlockEntity(nx, ny, nz); be != nil {
			be.Use(func(b *world.BlockEntity) { b.ApplyLeftoverComponents(stack) })
		}
		solidBucket := c.finishBlockPlacement(w, stack, state, nx, ny, nz, old)
		c.awardItemStat(registry.StatTypeUsed, stack.ItemID, 1)
		if !solidBucket && c.player.GameMode() != protocol.GameModeCreative {
			if err := c.consumeHeld(hand); err != nil {
				return true, err
			}
		}
	}
	return placed, nil
}

func blockUseNeedsMayBuild(state uint16) bool {
	switch registry.BlockOf(state) {
	case registry.BlockRepeater, registry.BlockComparator, registry.BlockRedstoneWire, registry.BlockDaylightDetector:
		return true
	}
	return false
}

func (c *client) suppressUsingBlock() bool {
	if !c.player.Appearance().Sneaking {
		return false
	}
	return !c.heldItem(protocol.HandMain).Empty() || !c.heldItem(protocol.HandOff).Empty()
}

func (c *client) heldItem(hand int32) protocol.ItemStack {
	var stack protocol.ItemStack
	c.player.Inventory(func(inv *player.Inventory) {
		switch hand {
		case protocol.HandMain:
			stack = inv.Slots[player.HotbarSlot+int(inv.Selected)]
		case protocol.HandOff:
			stack = inv.Slots[player.OffHandSlot]
		}
	})
	return stack
}

func (c *client) wornArmour() [4]protocol.ItemStack {
	var worn [4]protocol.ItemStack
	c.player.Inventory(func(inv *player.Inventory) {
		eq := inv.Equipment()
		copy(worn[:], eq[len(eq)-player.ArmorSlots:])
	})
	return worn
}

func (c *client) placedBlockTail(w *world.World, tool protocol.ItemStack, sound registry.Sound, volume, pitch float32, x, y, z int32, old uint16) {
	c.srv.broadcastSoundIDExcept(w, c,
		sound, protocol.SoundCategoryBlock,
		float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, volume, pitch)

	c.srv.updateNeighborShapes(w, x, y, z)
	c.srv.blockChanged(w, x, y, z, old)
	c.itemUsedOn = true
	c.useSwing = swingPredicted
	c.placedBlockAdvancements(w, x, y, z, tool)
	c.srv.gameEvent(w, rules.GameEventBlockPlace, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5,
		c.gameEventContext(w.BlockAt(x, y, z)))
}

func (s *Server) placePartner(w *world.World, x, y, z int32, state, old uint16) {
	if s.writeBlock(w, x, y, z, state, nil, 0) {
		s.blockChanged(w, x, y, z, old)
	}
}

func (c *client) finishBlockPlacement(w *world.World, stack protocol.ItemStack, state uint16, nx, ny, nz int32, old uint16) bool {
	if registry.BlockOf(state) == registry.BlockDriedGhast {
		event := registry.SoundBlockDriedGhastPlace
		if registry.StateBool(state, registry.PropWaterlogged) {
			event = registry.SoundBlockDriedGhastPlaceInWater
		}
		c.srv.broadcastSoundID(w,
			event, protocol.SoundCategoryBlock,
			float64(nx)+0.5, float64(ny)+0.5, float64(nz)+0.5, 1.0, 1.0)

	}
	placeSound := rules.BlockPlaceSound(registry.BlockOf(state))
	bucketSound, solidBucket := rules.SolidBucketPlaceSound(registry.Item(stack.ItemID))
	if solidBucket {
		placeSound = bucketSound
	}
	volume, pitch := rules.BlockPlaceSoundLevels(registry.BlockOf(state))
	c.placedBlockTail(w, stack, placeSound, volume, pitch, nx, ny, nz, old)
	if block := registry.BlockOf(state); block == registry.BlockRepeater || block == registry.BlockComparator {
		c.srv.physicsFor(w).DiodePlaced(nx, ny, nz)
	}
	if registry.BlockOf(state) == registry.BlockTripwireHook {
		changes, effects, primes := c.srv.physicsFor(w).TripwireHookPlaced(nx, ny, nz)
		c.srv.tellBlockChanges(w, changes)
		for _, e := range effects {
			c.srv.tellEffect(w, e)
		}
		for _, t := range primes {
			c.srv.primeTNT(w, t)
		}
	}
	if block := registry.BlockOf(state); block == registry.BlockWitherSkeletonSkull || block == registry.BlockWitherSkeletonWallSkull {
		c.srv.trySummonWither(w, nx, ny, nz)
	}
	return solidBucket
}
