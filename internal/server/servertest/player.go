package servertest

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func AdventuredStack(t *testing.T, item string, component int32, blocks ...string) protocol.ItemStack {
	t.Helper()
	stack := ItemStack(t, item, 1)
	stack.Raw = append(stack.Raw, AdventureComponentRaw(t, component, blocks...))
	return stack
}

func AdventureComponentRaw(t *testing.T, component int32, blocks ...string) protocol.RawComponent {
	return protocol.RawComponent{Type: component, Data: AdventureComponentValue(t, blocks...)}
}

func AdventureComponentValue(t *testing.T, blocks ...string) []byte {
	t.Helper()
	var value protocol.Buffer
	value.PutVarInt(1) // one BlockPredicate
	value.PutBool(true)
	value.PutVarInt(int32(len(blocks) + 1)) // the inline set: one past its size
	for _, block := range blocks {
		id, ok := registry.BlockIDs[block]
		if !ok {
			t.Fatalf("the block registry has no %s", block)
		}
		value.PutVarInt(id)
	}
	value.PutBool(false) // no state property matchers
	value.PutBool(false) // no block-entity NBT
	value.PutVarInt(0)   // no exact component matchers
	value.PutVarInt(0)   // no partial component matchers
	return value.Bytes()
}

type MobEffect struct {
	Entity, Effect, Amplifier, Duration int32
	Flags                               uint8
}

func (c *Client) AwaitMobEffect() MobEffect {
	c.T.Helper()
	r := protocol.NewReader(c.AwaitPlay(protocol.IDPlayUpdateMobEffect))
	got := MobEffect{r.ReadVarInt(), r.ReadVarInt(), r.ReadVarInt(), r.ReadVarInt(), r.ReadU8()}
	if err := r.Err(); err != nil || r.Remaining() != 0 {
		c.T.Fatalf("update mob effect: %v, %d bytes left", err, r.Remaining())
	}
	return got
}

func (c *Client) AwaitRemoveMobEffect() (int32, int32) {
	c.T.Helper()
	r := protocol.NewReader(c.AwaitPlay(protocol.IDPlayRemoveMobEffect))
	return r.ReadVarInt(), r.ReadVarInt()
}

func (c *Client) AwaitEffectParticles(entityID int32) [][2]int32 {
	c.T.Helper()
	deadline := time.Now().Add(ExpectTimeout)
	for time.Now().Before(deadline) {
		if m, ok := MetadataFor(c.T, c.AwaitPlay(protocol.IDPlayEntityMetadata), entityID); ok {
			if e := MetaOf(m, protocol.MetadataIndexEffectParticles); e != nil && e.Typ == protocol.MetadataParticles {
				return e.Particles
			}
		}
	}
	c.T.Fatalf("no effect particles for entity %d within %s", entityID, ExpectTimeout)
	return nil
}

func (c *Client) EnterWorldSeeingPlayerFlags() uint8 {
	c.T.Helper()
	var entityID int32
	var flags uint8
	var found bool
	c.ReadJoin(func(packetID int32, data []byte) {
		r := protocol.NewReader(data)
		switch packetID {
		case protocol.IDPlaySpawnEntity:
			id := r.ReadVarInt()
			r.ReadUUID()
			if r.ReadVarInt() == protocol.EntityTypePlayer {
				entityID = id
			}
		case protocol.IDPlayEntityMetadata:
			if r.ReadVarInt() != entityID || found {
				return
			}
			if flags, found = ReadEntityFlags(r); !found {
				c.T.Fatal("the other player's metadata carried no flags")
			}
		}
	})
	c.MarkLoaded()
	if entityID == 0 {
		c.T.Fatal("the join showed no other player")
	}
	if !found {
		c.T.Fatal("the join sent no flags for the other player")
	}
	return flags
}

func (c *Client) AwaitEntityFlags(entityID int32) uint8 {
	c.T.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		if packetID != protocol.IDPlayEntityMetadata {
			continue
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != entityID {
			continue
		}
		if flags, ok := ReadEntityFlags(r); ok {
			return flags
		}
	}
	c.T.Fatalf("no entity flags for entity %d within %s", entityID, ExpectTimeout)
	return 0
}

func ReadEntityFlags(r *protocol.Reader) (uint8, bool) {
	m, ok := ReadMetadata(r)
	e := MetaOf(m, protocol.MetadataIndexEntityFlags)
	if e == nil {
		return 0, false
	}
	return e.ByteVal, ok
}

func (c *Client) HealthReports() []float32 {
	c.T.Helper()
	var healths []float32
	c.SettleAndCollect(func(packetID int32, data []byte) {
		if packetID == protocol.IDPlaySetHealth {
			healths = append(healths, protocol.NewReader(data).ReadF32())
		}
	})
	return healths
}

func (c *Client) PerformRespawn() {
	c.T.Helper()
	c.Send(protocol.IDPlayClientCommandIn, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.ClientCommandPerformRespawn)
	})
}

func (c *Client) ExpectRespawnThroughTeleport() (player.Position, bool) {
	c.T.Helper()
	var pos player.Position
	var sawNoBlock, sawTeleport bool
	for id, data := range c.Packets(ExpectTimeout) {
		switch id {
		case protocol.IDPlayGameEvent:
			if protocol.NewReader(data).ReadU8() == protocol.GameEventNoRespawnBlockAvailable {
				sawNoBlock = true
			}
		case protocol.IDPlaySyncPosition:
			r := protocol.NewReader(data)
			r.ReadVarInt()
			pos = player.Position{X: r.ReadF64(), Y: r.ReadF64(), Z: r.ReadF64()}
			r.ReadF64() // velocity
			r.ReadF64()
			r.ReadF64()
			pos.Yaw, pos.Pitch = r.ReadF32(), r.ReadF32()
			if err := r.Err(); err != nil {
				c.T.Fatalf("synchronize player position: %v", err)
			}
			sawTeleport = true
		}
		if sawTeleport {
			break
		}
	}
	if !sawTeleport {
		c.T.Fatal("the respawn's synchronize player position never arrived")
	}
	return pos, sawNoBlock
}

func KillAndRespawn(t *testing.T, c *Client, entityID int32, name string) (player.Position, bool) {
	t.Helper()
	c.ChatCommand("kill")
	ExpectDeathSequence(t, c, entityID, protocol.Text{
		Translate: "death.attack.genericKill",
		With:      []protocol.Text{PlayerDisplayComponent(name)},
	})
	c.PerformRespawn()
	return c.ExpectRespawnThroughTeleport()
}

func StandABedAndSetTheSpawn(t *testing.T, srv *server.Server, c *Client) {
	t.Helper()
	if !srv.SetBlock(5, 64, 0, BedStateName("red", "foot", "south")) ||
		!srv.SetBlock(5, 64, 1, BedStateName("red", "head", "south")) {
		t.Fatal("could not stand the bed")
	}
	c.StandAt(2.5, 64, 0.5, 0)
	srv.SetDayTime(6000)
	c.UseBlock(5, 64, 0)
	c.ExpectSystemChat("block.minecraft.set_spawn", false)
	c.ExpectSystemChat("block.minecraft.bed.no_sleep", true)
}

const (
	TestMidnight = 18000
	TestNoon     = 1000
)

const (
	SleepBedHeadX, SleepBedHeadY, SleepBedHeadZ = 5, 64, 1
	SleepBedFootZ                               = SleepBedHeadZ - 1
)

func StandSleepBed(t *testing.T, srv *server.Server) {
	t.Helper()
	if !srv.SetBlock(SleepBedHeadX, SleepBedHeadY, SleepBedHeadZ, BedStateName("red", "head", "south")) ||
		!srv.SetBlock(SleepBedHeadX, SleepBedHeadY, SleepBedFootZ, BedStateName("red", "foot", "south")) {
		t.Fatal("could not stand the bed")
	}
}

func SetNight(t *testing.T, srv *server.Server) {
	t.Helper()
	srv.SetPaused(true)
	srv.SetDayTime(TestMidnight)
}

func NoTimeSync(s *server.Server) { s.SetTimeSync(0) }

func (c *Client) NextSleepPacket() (int32, []byte) {
	c.T.Helper()
	for id, data := range c.Packets(ExpectTimeout) {
		switch id {
		case protocol.IDPlaySystemChat, protocol.IDPlayBlockUpdate, protocol.IDPlaySectionBlocks,
			protocol.IDPlayEntityAnimation, protocol.IDPlayEntityMetadata,
			protocol.IDPlaySyncPosition, protocol.IDPlayUpdateTime:
			return id, data
		}
	}
	c.T.Fatal("a packet of the sleep's stream never arrived")
	return 0, nil
}

type SleepMetadataView struct {
	entityID  int32
	flags     uint8
	Pose      int32
	poseSet   bool
	Sleeping  bool
	sleepX    int32
	sleepY    int32
	sleepZ    int32
	skinParts uint8
}

func ReadSleepMetadata(t *testing.T, data []byte) SleepMetadataView {
	t.Helper()
	r := protocol.NewReader(data)
	m := SleepMetadataView{entityID: r.ReadVarInt()}
	fields, ok := ReadMetadata(r)
	if !ok {
		t.Fatal("entity metadata did not decode")
	}
	fields.Only(t, protocol.MetadataIndexEntityFlags, protocol.MetadataIndexAir, protocol.MetadataIndexPose,
		protocol.MetadataIndexSleepingPos, protocol.MetadataIndexHandState, protocol.MetadataIndexSkinParts, protocol.MetadataIndexMainHand)
	if e := MetaOf(fields, protocol.MetadataIndexEntityFlags); e != nil {
		m.flags = e.ByteVal
	}
	if e := MetaOf(fields, protocol.MetadataIndexPose); e != nil {
		m.Pose, m.poseSet = e.VarintVal, true
	}
	if e := MetaOf(fields, protocol.MetadataIndexSleepingPos); e != nil {
		m.Sleeping = e.FlagVal
		m.sleepX, m.sleepY, m.sleepZ = e.PosVal[0], e.PosVal[1], e.PosVal[2]
	}
	if e := MetaOf(fields, protocol.MetadataIndexSkinParts); e != nil {
		m.skinParts = e.ByteVal
	}
	return m
}

func (c *Client) NextSystemChat() []byte {
	c.T.Helper()
	for {
		id, data := c.NextSleepPacket()
		if id == protocol.IDPlaySystemChat {
			return data
		}
	}
}

func (c *Client) ExpectNextBlockUpdate(x, y, z int32, name string, want map[string]string) {
	c.T.Helper()
	var kept []PushedPacket
	defer func() { c.Unread(kept...) }()
	for {
		id, data := c.NextSleepPacket()
		switch id {
		case protocol.IDPlaySystemChat:
			continue
		case protocol.IDPlayEntityMetadata:
			kept = append(kept, PushedPacket{Id: id, Data: data})
		case protocol.IDPlayBlockUpdate, protocol.IDPlaySectionBlocks:
			var found *BlockChange
			for _, ch := range BlockChangesIn(c.T, id, data) {
				if found == nil && ch.X == x && ch.Y == y && ch.Z == z {
					found = &ch
					continue
				}
				var b protocol.Buffer
				b.PutPosition(ch.X, ch.Y, ch.Z)
				b.PutVarInt(int32(ch.State))
				kept = append(kept, PushedPacket{Id: protocol.IDPlayBlockUpdate, Data: b.Bytes()})
			}
			if found == nil {
				continue
			}
			gotName, props := StateProps(found.State)
			if gotName != name {
				c.T.Fatalf("block update is %q, want %q", gotName, name)
			}
			for k, v := range want {
				if props[k] != v {
					c.T.Errorf("block update has %s=%q, want %q", k, props[k], v)
				}
			}
			return
		default:
			c.T.Fatalf("next packet of the sleep's stream is 0x%02X, want the block update", id)
		}
	}
}

func (c *Client) ExpectNextAnimation(entityID int32, animation uint8) {
	c.T.Helper()
	id, data := c.NextSleepPacket()
	if id != protocol.IDPlayEntityAnimation {
		c.T.Fatalf("next packet of the sleep's stream is 0x%02X, want the animation", id)
	}
	r := protocol.NewReader(data)
	if got := r.ReadVarInt(); got != entityID {
		c.T.Errorf("animation entity = %d, want %d", got, entityID)
	}
	if got := r.ReadU8(); got != animation {
		c.T.Errorf("animation = %d, want %d", got, animation)
	}
}

func (c *Client) ExpectNextSleepMetadata() SleepMetadataView {
	c.T.Helper()
	for {
		id, data := c.NextSleepPacket()
		switch id {
		case protocol.IDPlaySystemChat, protocol.IDPlayBlockUpdate:
			continue
		case protocol.IDPlayEntityMetadata:
			return ReadSleepMetadata(c.T, data)
		default:
			c.T.Fatalf("next packet of the sleep's stream is 0x%02X, want the metadata", id)
		}
	}
}

type SyncPositionView struct {
	teleportID int32
	X, Y, Z    float64
	Yaw, Pitch float32
	Flags      int32 // the trailing Teleport Flags
}

func ReadSyncPosition(t *testing.T, data []byte) SyncPositionView {
	t.Helper()
	r := protocol.NewReader(data)
	v := SyncPositionView{teleportID: r.ReadVarInt()}
	v.X, v.Y, v.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
	r.ReadF64() // velocity
	r.ReadF64()
	r.ReadF64()
	v.Yaw, v.Pitch = r.ReadF32(), r.ReadF32()
	v.Flags = r.ReadI32()
	if err := r.Err(); err != nil {
		t.Fatalf("synchronize player position: %v", err)
	}
	return v
}

func (c *Client) ExpectNextSyncPosition() SyncPositionView {
	c.T.Helper()
	id, data := c.NextSleepPacket()
	if id != protocol.IDPlaySyncPosition {
		c.T.Fatalf("next packet of the sleep's stream is 0x%02X, want the position", id)
	}
	return ReadSyncPosition(c.T, data)
}

func (c *Client) LeaveBed() {
	c.T.Helper()
	c.Send(protocol.IDPlayPlayerCommand, func(b *protocol.Buffer) {
		b.PutVarInt(0) // the entity ID, which the vanilla server ignores
		b.PutVarInt(protocol.PlayerCommandLeaveBed)
		b.PutVarInt(0) // the jump boost, which only a horse jump reads
	})
}

func (c *Client) ExpectSleepStarted(srv *server.Server, x, z float64, yaw float32) {
	c.T.Helper()
	StandSleepBed(c.T, srv)
	SetNight(c.T, srv)
	c.MoveTo(x, 64, z, yaw, 0)
	c.Settle()
	c.UseBlock(SleepBedHeadX, SleepBedHeadY, SleepBedHeadZ)
	c.ExpectNextBlockUpdate(SleepBedHeadX, SleepBedHeadY, SleepBedHeadZ,
		"minecraft:red_bed", map[string]string{"occupied": "true"})
	c.ExpectNextBlockUpdate(SleepBedHeadX, SleepBedHeadY, SleepBedFootZ,
		"minecraft:red_bed", map[string]string{"occupied": "true", "part": "foot"})
	c.ExpectNextSleepMetadata()
	c.ExpectBedEchoes(SleepBedHeadX, SleepBedHeadY, SleepBedHeadZ)
}

func (c *Client) ExpectBedEchoes(x, y, z int32) {
	c.T.Helper()
	var head, above bool
	for !head || !above {
		switch got := c.ExpectBlockUpdate(); {
		case got.X == x && got.Y == y && got.Z == z:
			head = true
		case got.X == x && got.Y == y+1 && got.Z == z:
			above = true
		}
	}
}

func (c *Client) ExpectSleepMetadata() {
	c.T.Helper()
	m := c.ExpectNextSleepMetadata()
	if m.entityID != c.PlayerEntityID {
		c.T.Errorf("sleep metadata for entity %d, want %d", m.entityID, c.PlayerEntityID)
	}
	if m.Pose != protocol.PoseSleeping {
		c.T.Errorf("sleep metadata pose = %d, want %d", m.Pose, protocol.PoseSleeping)
	}
	if !m.Sleeping || m.sleepX != SleepBedHeadX || m.sleepY != SleepBedHeadY || m.sleepZ != SleepBedHeadZ {
		c.T.Errorf("sleep metadata bed = (%v,%d,%d,%d), want the head (5,64,1)",
			m.Sleeping, m.sleepX, m.sleepY, m.sleepZ)
	}
}

func (c *Client) SleepPosesBeforeSettle(entityID int32) (poses []int32) {
	c.T.Helper()
	see := func(id int32, data []byte) bool {
		if id == protocol.IDPlayEntityMetadata {
			if m := ReadSleepMetadata(c.T, data); m.entityID == entityID && m.poseSet {
				poses = append(poses, m.Pose)
			}
		}
		return id == protocol.IDPlayPingResponse
	}
	c.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(1) })
	if !c.Pump(ExpectTimeout, nil, see) {
		c.T.Fatal("the settle ping was never answered")
	}
	deadline := time.Now().Add(ExpectTimeout)
	for time.Now().Before(deadline) && c.Pump(100*time.Millisecond, nil, func(id int32, data []byte) bool {
		see(id, data)
		return true
	}) {
	}
	return poses
}

func (c *Client) ExpectNoArrowish() {
	c.T.Helper()
	c.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlaySpawnEntity {
			return
		}
		r := protocol.NewReader(data)
		r.ReadVarInt()
		r.ReadUUID()
		if r.ReadVarInt() == protocol.EntityTypeArrow {
			c.T.Fatal("an arrow was fired after the switch to spectator")
		}
	})
}

var burialNoise = Background.Or(BlockChanges).Or(ChunkStream).Or(EntityMoves).With(
	protocol.IDPlayAddTransientBlock, protocol.IDPlaySoundEffect, protocol.IDPlayWorldEvent,
	protocol.IDPlaySystemChat, protocol.IDPlayEntityMetadata, protocol.IDPlaySetEntityMotion,
	protocol.IDPlaySpawnEntity, protocol.IDPlayRemoveEntities, protocol.IDPlayEntityEquipment)

func (c *Client) ExpectBodyDamage(victimID int32, damageType any) {
	c.T.Helper()
	c.checkDamage(c.ExpectSkipping(protocol.IDPlayDamageEvent, burialNoise), victimID, damageType, 0)
}

var GameModeNames = []string{"survival", "creative", "adventure", "spectator"}

func GameModeName(mode uint8) string {
	return GameModeNames[mode]
}

func (c *Client) EnterWorldAs(name string) int32 {
	c.T.Helper()
	entityID := c.EnterWorldLoading(name)
	c.MarkLoaded()
	return entityID
}

func (c *Client) EnterWorldLoading(name string) int32 {
	c.T.Helper()
	var entityID int32
	c.ReadJoin(func(packetID int32, data []byte) {
		switch {
		case packetID == protocol.IDPlayLogin && entityID == 0:
			entityID = protocol.NewReader(data).ReadI32()
		}
	})
	if entityID == 0 {
		c.T.Fatal("login (play) never arrived")
	}
	return entityID
}

func (c *Client) MoveToGround(x, y, z float64, onGround bool) {
	c.T.Helper()
	var flags uint8
	if onGround {
		flags = 0x01 // the movement packet's on-ground bit
	}
	c.Send(protocol.IDPlayPositionAndRotation, func(b *protocol.Buffer) {
		b.PutF64(x)
		b.PutF64(y)
		b.PutF64(z)
		b.PutF32(0) // Yaw
		b.PutF32(0) // Pitch
		b.PutU8(flags)
	})
}

func (c *Client) StartDigging(x, y, z int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayPlayerAction, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.PlayerActionStartedDigging)
		b.PutPosition(x, y, z)
		b.PutI8(0)     // face, which the server does not read here
		b.PutVarInt(1) // sequence
	})
}

type HealthReport struct {
	Health     float32
	Food       int32
	Saturation float32
}

func (c *Client) ExpectHealth() HealthReport {
	c.T.Helper()
	r := protocol.NewReader(c.ExpectSurvival(protocol.IDPlaySetHealth))
	h := HealthReport{Health: r.ReadF32(), Food: r.ReadVarInt(), Saturation: r.ReadF32()}
	if err := r.Err(); err != nil {
		c.T.Fatalf("set health: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("set health has %d bytes left over", r.Remaining())
	}
	return h
}

var survivalNoise = Background.Or(ChunkStream).Or(EntityMoves).Or(BlockChanges).With(
	protocol.IDPlaySoundEffect, protocol.IDPlayWorldEvent, protocol.IDPlayCombatEnter, protocol.IDPlayCombatEnd)

func (c *Client) ExpectSurvival(packetID int32) []byte {
	c.T.Helper()
	return c.ExpectSkipping(packetID, survivalNoise)
}

func (c *Client) ExpectDamageEvent(victimID int32, damageType any, causeID int32) {
	c.T.Helper()
	c.checkDamage(c.ExpectSurvival(protocol.IDPlayDamageEvent), victimID, damageType, causeID)
}

func (c *Client) checkDamage(data []byte, victimID int32, damageType any, causeID int32) {
	c.T.Helper()
	r := protocol.NewReader(data)
	if got := r.ReadVarInt(); got != victimID {
		c.T.Errorf("damage landed on entity %d, want %d", got, victimID)
	}
	if got, want := r.ReadVarInt(), registry.MustID("minecraft:damage_type", fmt.Sprint(damageType)); got != want {
		c.T.Errorf("damage type ID = %d, want %d (%s)", got, want, damageType)
	}
	if got := r.ReadVarInt(); got != causeID {
		c.T.Errorf("damage cause ID = %d, want %d", got, causeID)
	}
	if got := r.ReadVarInt(); got != causeID {
		c.T.Errorf("damage direct ID = %d, want %d", got, causeID)
	}
	if got := r.ReadBool(); got {
		c.T.Error("damage event carries a position, which only /damage gives")
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("damage event: %v", err)
	}
}

func (c *Client) ExpectHurtAnimation(victimID int32) {
	c.T.Helper()
	r := protocol.NewReader(c.ExpectSurvival(protocol.IDPlayHurtAnimation))
	if got := r.ReadVarInt(); got != victimID {
		c.T.Errorf("hurt animation for entity %d, want %d", got, victimID)
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("hurt animation: %v", err)
	}
}

func (c *Client) ExpectDeathMessage(message protocol.Text) {
	c.T.Helper()
	var want protocol.Buffer
	want.PutText(message)
	want.PutBool(false) // Chat, not the action bar
	data := c.ExpectSurvival(protocol.IDPlaySystemChat)
	if !bytes.Equal(data, want.Bytes()) {
		c.T.Errorf("system chat = % X, want % X", data, want.Bytes())
	}
}

func (c *Client) ExpectCombatDeath(entityID int32, message protocol.Text) {
	c.T.Helper()
	var want protocol.Buffer
	want.PutVarInt(entityID)
	want.PutText(message)
	data := c.ExpectSurvival(protocol.IDPlayCombatDeath)
	if !bytes.Equal(data, want.Bytes()) {
		c.T.Errorf("combat death = % X, want % X", data, want.Bytes())
	}
}

func (c *Client) ExpectEntityEvent(entityID int32, status uint8) {
	c.T.Helper()
	r := protocol.NewReader(c.ExpectSurvival(protocol.IDPlayEntityEvent))
	if got := r.ReadI32(); got != entityID {
		c.T.Errorf("entity event for %d, want %d", got, entityID)
	}
	if got := r.ReadU8(); got != status {
		c.T.Errorf("entity status = %d, want %d", got, status)
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("entity event: %v", err)
	}
}

func (c *Client) ExpectDeathMetadata(corpseID int32) {
	c.T.Helper()
	entity, health, hasHealth := PlayerMetadataHealth(c.ExpectSurvival(protocol.IDPlayEntityMetadata))
	if entity != corpseID {
		c.T.Errorf("death metadata for entity %d, want the dead player's %d", entity, corpseID)
	}
	if !hasHealth || health != 0 {
		c.T.Errorf("death metadata health = %v (present=%v), want the bar emptied", health, hasHealth)
	}
}

func PlayerMetadataHealth(data []byte) (entity int32, health float32, hasHealth bool) {
	r := protocol.NewReader(data)
	entity = r.ReadVarInt()
	m, _ := ReadMetadata(r)
	if e := MetaOf(m, protocol.MetadataIndexLivingHealth); e != nil && e.Typ == protocol.MetadataFloat {
		return entity, e.FloatVal, true
	}
	return entity, 0, false
}

func (c *Client) ExpectEventOn(entityID int32, status uint8) []byte {
	c.T.Helper()
	for packetID, data := range c.Packets(10 * time.Second) {
		c.T.Helper()
		if packetID != protocol.IDPlayEntityEvent {
			continue
		}
		r := protocol.NewReader(data)
		if got := r.ReadI32(); got != entityID {
			continue
		}
		if got := r.ReadU8(); got != status {
			c.T.Errorf("entity status = %d, want %d", got, status)
		}
		return data
	}
	c.T.Fatalf("no entity event %d for entity %d arrived within the wait", status, entityID)
	return nil
}

func ExpectGameModeUpdateIn(t *testing.T, data []byte, playerUUID uuid.UUID, mode uint8) {
	t.Helper()
	r := protocol.NewReader(data)
	if got := r.ReadU8(); got != 0x04 { // the Update Game Mode action alone
		t.Errorf("player info actions = %#02x, want 0x04", got)
	}
	if got := r.ReadVarInt(); got != 1 {
		t.Errorf("player info entries = %d, want 1", got)
	}
	if got := r.ReadUUID(); got != playerUUID {
		t.Errorf("player info UUID = %s, want %s", got, playerUUID)
	}
	if got := r.ReadVarInt(); got != int32(mode) {
		t.Errorf("player info game mode = %d, want %d", got, mode)
	}
	if err := r.Err(); err != nil {
		t.Fatalf("player info update: %v", err)
	}
}

func AbilityFlagsFor(mode uint8) int8 {
	switch mode {
	case protocol.GameModeCreative:
		return protocol.AbilityInvulnerable | protocol.AbilityAllowFlying | protocol.AbilityCreative
	case protocol.GameModeSpectator:
		return protocol.AbilityInvulnerable | protocol.AbilityAllowFlying | protocol.AbilityFlying
	default:
		return 0
	}
}

var modeNoise = Background.Or(ChunkLoad).Or(EntityMoves).Or(BlockChanges).With(
	protocol.IDPlayAckBlockChange, protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment,
	protocol.IDPlayEntityEvent, protocol.IDPlayEntityMetadata, protocol.IDPlayRemoveEntities,
	protocol.IDPlaySoundEffect, protocol.IDPlaySpawnEntity, protocol.IDPlayWorldEvent)

func (c *Client) ExpectModePackets(playerUUID uuid.UUID, mode uint8, feedback bool) {
	c.T.Helper()
	var gotEvent, gotAbilities, gotInfo, gotChat bool
	done := func() bool { return gotEvent && gotAbilities && gotInfo && (!feedback || gotChat) }
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if modeNoise.Has(packetID) {
			continue
		}
		switch packetID {
		case protocol.IDPlayGameEvent:
			r := protocol.NewReader(data)
			if got := r.ReadU8(); got != protocol.GameEventChangeGameMode {
				c.T.Errorf("game event = %d, want %d (change game mode)", got, protocol.GameEventChangeGameMode)
			}
			if got, want := r.ReadF32(), float32(mode); got != want {
				c.T.Errorf("game event value = %v, want %v", got, want)
			}
			gotEvent = true
		case protocol.IDPlayAbilities:
			if got := protocol.NewReader(data).ReadI8(); got != AbilityFlagsFor(mode) {
				c.T.Errorf("abilities flags = %#04x, want %#04x", got, AbilityFlagsFor(mode))
			}
			gotAbilities = true
		case protocol.IDPlayPlayerInfoUpdate:
			ExpectGameModeUpdateIn(c.T, data, playerUUID, mode)
			gotInfo = true
		case protocol.IDPlaySystemChat:
			var want protocol.Buffer
			want.PutText(protocol.Text{
				Translate: "commands.gamemode.success.self",
				With:      []protocol.Text{{Translate: "gameMode." + GameModeName(mode)}},
			})
			want.PutBool(false)
			if !bytes.Equal(data, want.Bytes()) {
				c.T.Errorf("gamemode feedback = % X, want % X", data, want.Bytes())
			}
			gotChat = true
		default:
			c.T.Fatalf("unexpected packet 0x%02X while reading a mode change", packetID)
		}
		if done() {
			return
		}
	}
	c.T.Fatalf("mode change incomplete within %s", ExpectTimeout)
}

func EqualStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func (c *Client) FallSix(x float64) {
	c.MoveToGround(x, 70, 0.5, false)
	c.MoveToGround(x, 67, 0.5, false)
	c.MoveToGround(x, 64, 0.5, true)
	c.Settle()
}

func ExpectEmptiedSlot(c *Client) int32 {
	c.T.Helper()
	data := c.ExpectSurvival(protocol.IDPlayContainerSlot)
	r := protocol.NewReader(data)
	if got := r.ReadVarInt(); got != 0 {
		c.T.Fatalf("emptied slot for window %d, want the player's own window 0", got)
	}
	r.ReadVarInt() // the container's sync state, which the slot counter drives
	slot := r.ReadI16()
	stack, ok := r.ReadSlot()
	if !ok {
		c.T.Fatalf("the emptied slot %d did not read back", slot)
	}
	if !stack.Empty() {
		c.T.Fatalf("the emptied slot %d carries %+v, want it empty", slot, stack)
	}
	return int32(slot)
}

func WriteGzip(path string, data []byte) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(file)
	if _, err := gz.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := gz.Close(); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

func (m SleepMetadataView) Bed() (x, y, z int32) { return m.sleepX, m.sleepY, m.sleepZ }

func (m SleepMetadataView) EntityID() int32 { return m.entityID }
