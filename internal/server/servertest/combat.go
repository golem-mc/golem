package servertest

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

var AttackSounds = func() map[int32]string {
	m := map[int32]string{}
	for _, s := range []string{"crit", "knockback", "nodamage", "strong", "sweep", "weak"} {
		name := "minecraft:entity.player.attack." + s
		id, ok := registry.SoundEventID(name)
		if !ok {
			panic("the sound registry has no " + name)
		}
		m[id] = s
	}
	return m
}()

type BlowHeard struct {
	Animations []uint8  // Entity Animation packets about the target
	Sounds     []string // the attack sounds, by their last name part
	Particles  []int32  // Level Particles types
}

func (c *Client) HearBlow(targetID int32) BlowHeard {
	c.T.Helper()
	var h BlowHeard
	c.SettleAndCollect(func(id int32, data []byte) {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlayEntityAnimation:
			if r.ReadVarInt() == targetID {
				h.Animations = append(h.Animations, r.ReadU8())
			}
		case protocol.IDPlaySoundEffect:
			name, ok := AttackSounds[r.ReadVarInt()-1]
			if !ok {
				return
			}
			h.Sounds = append(h.Sounds, name)
			if cat := r.ReadVarInt(); cat != protocol.SoundCategoryPlayer {
				c.T.Errorf("the %s sound's category = %d, want players", name, cat)
			}
			r.ReadI32()
			r.ReadI32()
			r.ReadI32()
			if vol, pitch := r.ReadF32(), r.ReadF32(); vol != 1 || pitch != 1 {
				c.T.Errorf("the %s sound at volume %v pitch %v, want 1 and 1", name, vol, pitch)
			}
		case protocol.IDPlayLevelParticles:
			h.Particles = append(h.Particles, r.ReadVarInt())
		}
	})
	return h
}

func MustItemID(t *testing.T, name string) int32 {
	t.Helper()
	id, ok := registry.ItemID(name)
	if !ok {
		t.Fatalf("the item registry has no %s", name)
	}
	return id
}

func MetadataEntityID(data []byte) int32 {
	return protocol.NewReader(data).ReadVarInt()
}

func ItemStackMetadata(data []byte) protocol.ItemStack {
	r := protocol.NewReader(data)
	r.ReadVarInt() // the entity, which the stack's own arrival names
	m, _ := ReadMetadata(r)
	if e := MetaOf(m, protocol.MetadataIndexItemSlot); e != nil && e.Typ == protocol.MetadataSlot {
		return e.SlotVal
	}
	return protocol.ItemStack{}
}

func BlastLeftItem(items []server.TestItem, name string) bool {
	for _, it := range items {
		if it.Item == name {
			return true
		}
	}
	return false
}

func CombatTestConfig() *config.Config {
	cfg := config.Default()
	cfg.OnlineMode = false
	return cfg
}

func SwordDamage() float64 {
	sword, ok := registry.ItemID("minecraft:diamond_sword")
	if !ok {
		panic("the item registry has no diamond sword")
	}
	return 1.0 + float64(registry.AttackDamage(sword))
}

func ExpectMobHealth(c *Client, mobID int32) float32 {
	c.T.Helper()
	var m SpawnedMob
	m.EntityID = mobID
	c.ReadMobMetadataInto(&m, c.ExpectMobPacket(protocol.IDPlayEntityMetadata))
	return m.Health
}

func (c *Client) Strike(mobID, attackerID int32) float32 {
	c.T.Helper()
	c.Attack(mobID)
	c.ExpectMobDamageEvent(mobID, "minecraft:player_attack", attackerID+1)
	hurtAnim := protocol.NewReader(c.ExpectMobPacket(protocol.IDPlayHurtAnimation))
	if got := hurtAnim.ReadVarInt(); got != mobID {
		c.T.Errorf("hurt animation for entity %d, want %d", got, mobID)
	}
	hurtAnim.ReadF32()
	motion := protocol.NewReader(c.ExpectMobPacket(protocol.IDPlaySetEntityMotion))
	if got := motion.ReadVarInt(); got != mobID {
		c.T.Errorf("shove for entity %d, want %d", got, mobID)
	}
	motion.ReadLpVec3()
	return ExpectMobHealth(c, mobID)
}

func (c *Client) StrikeFresh(srv *server.Server, x, z float64, attackerID int32) float32 {
	c.T.Helper()
	mobID := srv.SpawnMob("minecraft:cow", x, 64, z)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	return c.Strike(mobID, attackerID)
}

const SwingRecovered = 13

func AwaitFullSwing(t *testing.T, srv *server.Server, name string) {
	t.Helper()
	since := srv.TicksRun()
	WaitFor(t, srv, 200, func() bool {
		return srv.TicksRun() >= since+2 && srv.AttackTicks(name) >= SwingRecovered
	})
}

func RecoverByHand(t *testing.T, srv *server.Server, name string) {
	t.Helper()
	for i := 0; i == 0 || srv.AttackTicks(name) < SwingRecovered; i++ {
		if i == 2*SwingRecovered {
			t.Fatalf("twenty-six hand ticks left %s's swing at %d, want it wound past %d",
				name, srv.AttackTicks(name), SwingRecovered)
		}
		srv.TickSurvival()
		srv.TickMobs(1)
	}
}

func SwingLanded(t *testing.T, srv *server.Server, name string) {
	t.Helper()
	WaitFor(t, srv, 200, func() bool { return srv.AttackTicks(name) < SwingRecovered })
}

func (c *Client) AttackLanded(srv *server.Server, name string, target int32) {
	c.T.Helper()
	ticks0, swing0 := swingClock(srv, name)
	lead0 := int64(swing0) - int64(ticks0)
	c.Attack(target)
	c.Settle()
	WaitFor(c.T, srv, 200, func() bool {
		ticks, swing := swingClock(srv, name)
		return int64(swing)-int64(ticks) < lead0-2
	})
}

func swingClock(srv *server.Server, name string) (ticks uint64, swing int32) {
	for {
		ticks = srv.TicksRun()
		swing = srv.AttackTicks(name)
		if srv.TicksRun() == ticks {
			return ticks, swing
		}
	}
}

type MonsterMetadata struct {
	EntityID   int32
	health     float32
	hasHealth  bool
	Flags      uint8
	HasFlags   bool
	Climbing   bool
	HasClimb   bool
	Swell      int32
	HasSwell   bool
	Ignited    bool
	HasIgnite  bool
	powered    bool
	hasPowered bool
}

func ReadMonsterMetadata(c *Client, data []byte) MonsterMetadata {
	c.T.Helper()
	r := protocol.NewReader(data)
	m := MonsterMetadata{EntityID: r.ReadVarInt()}
	fields, ok := ReadMetadata(r)
	if !ok || r.Remaining() != 0 {
		c.T.Fatalf("monster metadata did not decode: %v", r.Err())
	}
	for _, e := range fields {
		switch {
		case e.Index == protocol.MetadataIndexLivingHealth:
			if e.Typ != protocol.MetadataFloat {
				c.T.Fatalf("health field type = %d, want %d (a float)", e.Typ, protocol.MetadataFloat)
			}
			m.health, m.hasHealth = e.FloatVal, true
		case e.Index == protocol.MetadataIndexMobFlags:
			if e.Typ != protocol.MetadataByte {
				c.T.Fatalf("mob flags field type = %d, want %d (a byte)", e.Typ, protocol.MetadataByte)
			}
			m.Flags, m.HasFlags = e.ByteVal, true
		case e.Index == protocol.MetadataIndexSpiderClimbing && e.Typ == protocol.MetadataByte:
			m.Climbing, m.HasClimb = e.ByteVal&protocol.EntityFlagClimbing != 0, true
		case e.Index == protocol.MetadataIndexCreeperSwell && e.Typ == protocol.MetadataVarInt:
			m.Swell, m.HasSwell = e.VarintVal, true
		case e.Index == protocol.MetadataIndexCreeperPowered && e.Typ == protocol.MetadataBoolean:
			m.powered, m.hasPowered = e.FlagVal, true
		case e.Index == protocol.MetadataIndexCreeperIgnited && e.Typ == protocol.MetadataBoolean:
			m.Ignited, m.HasIgnite = e.FlagVal, true
		default:
			c.T.Fatalf("unexpected metadata field %d of type %d", e.Index, e.Typ)
		}
	}
	return m
}

type Explosion struct {
	X, Y, Z    float64
	Radius     float32
	BlockCount int32
	Pushed     bool
	KX, KY, KZ float64
	PlaySound  bool
}

func ReadExplosion(c *Client, data []byte) Explosion {
	c.T.Helper()
	r := protocol.NewReader(data)
	e := Explosion{X: r.ReadF64(), Y: r.ReadF64(), Z: r.ReadF64(), Radius: r.ReadF32()}
	e.BlockCount = r.ReadI32()
	e.Pushed = r.ReadBool()
	if e.Pushed {
		e.KX, e.KY, e.KZ = r.ReadF64(), r.ReadF64(), r.ReadF64()
	}
	wantParticle := int32(protocol.ParticleExplosionEmitter)
	if e.Radius < 2 {
		wantParticle = protocol.ParticleExplosion
	}
	if got := r.ReadVarInt(); got != wantParticle {
		c.T.Errorf("explosion particle = %d, want the radius's %d", got, wantParticle)
	}
	if got := r.ReadVarInt(); got != protocol.SoundEventGenericExplode {
		c.T.Errorf("explosion sound = %d, want the generic explode ID %d", got, protocol.SoundEventGenericExplode)
	}
	if got := r.ReadVarInt(); got != 2 {
		c.T.Errorf("block particle alternatives = %d, want the vanilla two", got)
	}
	for range 2 {
		r.ReadVarInt() // particle ID
		r.ReadF32()    // scaling
		r.ReadF32()    // Speed
		r.ReadVarInt() // weight
	}
	e.PlaySound = r.ReadBool()
	if err := r.Err(); err != nil {
		c.T.Fatalf("explosion packet: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("explosion packet has %d bytes left over", r.Remaining())
	}
	return e
}

type FishingMeta struct {
	Id         int32
	Hooked     int32
	HookedTold bool
	Biting     bool
	BitingTold bool
}

func FishingRead(c *Client, srv *server.Server, n int) (sounds []ThrownSound, spawns []ThrownSpawn,
	metas []FishingMeta, motions []ThrownVelocity, events []ThrownEvent, removes [][]int32) {
	c.T.Helper()
	c.ReadTicks(srv, n, func(gotID int32, data []byte) bool {
		switch gotID {
		case protocol.IDPlaySoundEffect:
			r := protocol.NewReader(data)
			wireID := r.ReadVarInt()
			category := r.ReadVarInt()
			x := float64(r.ReadI32()) / 8
			y := float64(r.ReadI32()) / 8
			z := float64(r.ReadI32()) / 8
			volume := r.ReadF32()
			pitch := r.ReadF32()
			name := ""
			if wireID > 0 {
				if n, ok := SoundEventName(wireID - 1); ok {
					name = n
				}
			}
			sounds = append(sounds, ThrownSound{
				Name: name, Category: category,
				X: x, Y: y, Z: z, Volume: volume, Pitch: pitch,
			})
		case protocol.IDPlaySpawnEntity:
			spawns = append(spawns, ReadThrownSpawn(c, data))
		case protocol.IDPlayEntityMetadata:
			r := protocol.NewReader(data)
			id := r.ReadVarInt()
			meta := FishingMeta{Id: id}
			fields, ok := ReadMetadata(r)
			if !ok {
				c.T.Fatalf("metadata for entity %d did not decode", id)
			}
			if e := MetaOf(fields, protocol.MetadataIndexHookedEntity); e != nil && e.Typ == protocol.MetadataVarInt {
				meta.Hooked, meta.HookedTold = e.VarintVal-1, true
			}
			if e := MetaOf(fields, protocol.MetadataIndexBite); e != nil && e.Typ == protocol.MetadataBoolean {
				meta.Biting, meta.BitingTold = e.FlagVal, true
			}
			metas = append(metas, meta)
		case protocol.IDPlaySetEntityMotion:
			r := protocol.NewReader(data)
			id := r.ReadVarInt()
			vx, vy, vz := r.ReadLpVec3()
			motions = append(motions, ThrownVelocity{Id: id, Vx: vx, Vy: vy, Vz: vz})
		case protocol.IDPlayEntityEvent:
			r := protocol.NewReader(data)
			id := r.ReadI32()
			status := r.ReadU8()
			events = append(events, ThrownEvent{Id: id, Status: status})
		case protocol.IDPlayRemoveEntities:
			r := protocol.NewReader(data)
			count := r.ReadVarInt()
			var ids []int32
			for range count {
				ids = append(ids, r.ReadVarInt())
			}
			removes = append(removes, ids)
		}
		return false
	})
	return sounds, spawns, metas, motions, events, removes
}

func SpawnsOf(spawns []ThrownSpawn, entityType int32) []ThrownSpawn {
	var out []ThrownSpawn
	for _, s := range spawns {
		if s.EntityType == entityType {
			out = append(out, s)
		}
	}
	return out
}

func (c *Client) HearShieldSound(data []byte, id int32) (heard bool, volume, pitch float32) {
	c.T.Helper()
	r := protocol.NewReader(data)
	if got := r.ReadVarInt(); got != id+1 {
		return false, 0, 0
	}
	_ = r.ReadVarInt() // Category
	for range 3 {
		r.ReadI32()
	}
	return true, r.ReadF32(), r.ReadF32()
}

func (c *Client) StrikeMobVelocity(mobID, attackerID int32) (float64, float64) {
	c.T.Helper()
	c.Attack(mobID)
	c.ExpectMobDamageEvent(mobID, "minecraft:player_attack", attackerID+1)
	c.ExpectMobPacket(protocol.IDPlayHurtAnimation)
	r := protocol.NewReader(c.ExpectMobPacket(protocol.IDPlaySetEntityMotion))
	r.ReadVarInt() // the entity the shove names
	vx, _, vz := r.ReadLpVec3()
	ExpectMobHealth(c, mobID)
	return vx, vz
}

func (c *Client) StrikeMobMotion(mobID, attackerID int32) float64 {
	c.T.Helper()
	vx, vz := c.StrikeMobVelocity(mobID, attackerID)
	return math.Hypot(vx, vz)
}

func (c *Client) NextPlayerMotion() float64 {
	c.T.Helper()
	for id, data := range c.Packets(ExpectTimeout) {
		if id != protocol.IDPlaySetEntityMotion {
			continue
		}
		r := protocol.NewReader(data)
		r.ReadVarInt() // the entity the shove names
		vx, _, vz := r.ReadLpVec3()
		return math.Hypot(vx, vz)
	}
	return -1
}

type SweepHeard struct {
	DamageEvents map[int32]int32 // victim → cause ID (attacker + 1)
	HurtEvents   map[int32]bool
	Motions      map[int32][]float64
	Healths      map[int32]float32
}

func (c *Client) HearBodies() SweepHeard {
	c.T.Helper()
	heard := SweepHeard{
		DamageEvents: map[int32]int32{},
		HurtEvents:   map[int32]bool{},
		Motions:      map[int32][]float64{},
		Healths:      map[int32]float32{},
	}
	c.SettleAndCollect(func(id int32, data []byte) {
		c.T.Helper()
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlayDamageEvent:
			victim := r.ReadVarInt()
			r.ReadVarInt() // the damage type, a player attack everywhere here
			heard.DamageEvents[victim] = r.ReadVarInt()
			heard.HurtEvents[victim] = true
		case protocol.IDPlayHurtAnimation:
			r.ReadVarInt() // the hurt body, whose tilt nothing here asks after
		case protocol.IDPlaySetEntityMotion:
			body := r.ReadVarInt()
			x, y, z := r.ReadLpVec3()
			heard.Motions[body] = []float64{x, y, z}
		case protocol.IDPlayEntityMetadata:
			body := r.ReadVarInt()
			if r.ReadU8() != protocol.MetadataIndexLivingHealth {
				return
			}
			if got := r.ReadVarInt(); got != protocol.MetadataFloat {
				c.T.Fatalf("health field type = %d, want %d (a float)", got, protocol.MetadataFloat)
			}
			heard.Healths[body] = r.ReadF32()
		}
	})
	return heard
}

type ThrownTraffic struct {
	Sounds       []ThrownSound
	Spawns       []ThrownSpawn
	metas        []ThrownMeta
	healths      []ThrownHealth
	positions    []ThrownPosition
	Motions      []ThrownVelocity
	Teleports    []ThrownTeleport
	Events       []ThrownEvent
	removes      [][]int32
	DamageEvents []ThrownDamageEvent
	hurtAnims    []ThrownEvent
}

type ThrownSpawn struct {
	EntityID   int32
	Uuid       uuid.UUID
	EntityType int32
	X, Y, Z    float64
	Vx, Vy, Vz float64
	yaw, Pitch float32
	OwnerID    int32
}

type ThrownSound struct {
	Name     string
	Category int32
	X, Y, Z  float64
	Volume   float32
	Pitch    float32
}

type ThrownMeta struct {
	Id    int32
	Count int32
	Item  int32
}

type ThrownHealth struct {
	Id     int32
	Health float32
}

type ThrownDamageEvent struct {
	Id         int32
	DamageType int32
}

type ThrownPosition struct {
	Id         int32
	Dx, Dy, Dz int32
	OnGround   bool
}

type ThrownVelocity struct {
	Id         int32
	Vx, Vy, Vz float64
}

type ThrownTeleport struct {
	Id      int32
	X, Y, Z float64
}

type ThrownEvent struct {
	Id     int32
	Status uint8
}

func ReadThrownTraffic(c *Client, srv *server.Server, ticks int) *ThrownTraffic {
	c.T.Helper()
	traffic := &ThrownTraffic{}
	c.ReadTicks(srv, ticks, func(gotID int32, data []byte) bool {
		traffic.add(c, gotID, data)
		return false
	})
	return traffic
}

type PearlSync struct {
	ID         int32
	X, Y, Z    float64
	Yaw, Pitch float32
	Flags      int32
}

type PearlCooldown struct {
	Group string
	Ticks int32
}

type PearlLive struct {
	*ThrownTraffic
	Syncs     []PearlSync
	Cooldowns []PearlCooldown
	Healths   []float32
}

func (pl *PearlLive) CooldownsOf(group string) []PearlCooldown {
	var out []PearlCooldown
	for _, cd := range pl.Cooldowns {
		if cd.Group == group {
			out = append(out, cd)
		}
	}
	return out
}

func ReadPearlLive(c *Client, srv *server.Server, ticks int) *PearlLive {
	c.T.Helper()
	live := &PearlLive{ThrownTraffic: &ThrownTraffic{}}
	c.ReadTicks(srv, ticks, func(gotID int32, data []byte) bool {
		switch gotID {
		case protocol.IDPlayCooldown:
			r := protocol.NewReader(data)
			group := r.ReadString(256)
			live.Cooldowns = append(live.Cooldowns, PearlCooldown{Group: group, Ticks: r.ReadVarInt()})
			return false
		case protocol.IDPlaySetHealth:
			live.Healths = append(live.Healths, protocol.NewReader(data).ReadF32())
			return false
		case protocol.IDPlaySyncPosition:
		default:
			live.add(c, gotID, data)
			return false
		}
		r := protocol.NewReader(data)
		s := PearlSync{ID: r.ReadVarInt()}
		s.X, s.Y, s.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
		r.ReadF64()
		r.ReadF64()
		r.ReadF64() // the velocity a pearl's teleport clears
		s.Yaw, s.Pitch = r.ReadF32(), r.ReadF32()
		s.Flags = r.ReadI32()
		if err := r.Err(); err != nil {
			c.T.Fatalf("synchronize player position: %v", err)
		}
		live.Syncs = append(live.Syncs, s)
		return false
	})
	return live
}

func (t *ThrownTraffic) add(c *Client, gotID int32, data []byte) {
	c.T.Helper()
	switch gotID {
	case protocol.IDPlaySoundEffect:
		r := protocol.NewReader(data)
		wireID := r.ReadVarInt()
		category := r.ReadVarInt()
		x := float64(r.ReadI32()) / 8
		y := float64(r.ReadI32()) / 8
		z := float64(r.ReadI32()) / 8
		volume := r.ReadF32()
		pitch := r.ReadF32()
		name := ""
		if wireID > 0 {
			if n, ok := SoundEventName(wireID - 1); ok {
				name = n
			}
		}
		t.Sounds = append(t.Sounds, ThrownSound{
			Name: name, Category: category,
			X: x, Y: y, Z: z, Volume: volume, Pitch: pitch,
		})
	case protocol.IDPlaySpawnEntity:
		t.Spawns = append(t.Spawns, ReadThrownSpawn(c, data))
	case protocol.IDPlayEntityMetadata:
		r := protocol.NewReader(data)
		id := r.ReadVarInt()
		fields, ok := ReadMetadata(r)
		if !ok {
			c.T.Fatalf("metadata for entity %d did not decode", id)
		}
		if e := MetaOf(fields, protocol.MetadataIndexItemSlot); e != nil && e.Typ == protocol.MetadataSlot {
			t.metas = append(t.metas, ThrownMeta{Id: id, Count: e.SlotVal.Count, Item: e.SlotVal.ItemID})
		}
		if e := MetaOf(fields, protocol.MetadataIndexLivingHealth); e != nil && e.Typ == protocol.MetadataFloat {
			t.healths = append(t.healths, ThrownHealth{Id: id, Health: e.FloatVal})
		}
	case protocol.IDPlayEntityPosition:
		r := protocol.NewReader(data)
		id := r.ReadVarInt()
		onGround := r.ReadVarInt()&1 != 0
		dx, dy, dz := r.ReadI16(), r.ReadI16(), r.ReadI16()
		t.positions = append(t.positions, ThrownPosition{
			Id: id, Dx: int32(dx), Dy: int32(dy), Dz: int32(dz), OnGround: onGround,
		})
	case protocol.IDPlaySetEntityMotion:
		r := protocol.NewReader(data)
		id := r.ReadVarInt()
		vx, vy, vz := r.ReadLpVec3()
		t.Motions = append(t.Motions, ThrownVelocity{Id: id, Vx: vx, Vy: vy, Vz: vz})
	case protocol.IDPlayTeleportEntity:
		r := protocol.NewReader(data)
		id := r.ReadVarInt()
		r.ReadVarInt() // position path, LINEAR
		x, y, z := r.ReadF64(), r.ReadF64(), r.ReadF64()
		t.Teleports = append(t.Teleports, ThrownTeleport{Id: id, X: x, Y: y, Z: z})
	case protocol.IDPlayEntityEvent:
		r := protocol.NewReader(data)
		id := r.ReadI32()
		status := r.ReadU8()
		t.Events = append(t.Events, ThrownEvent{Id: id, Status: status})
	case protocol.IDPlayHurtAnimation:
		r := protocol.NewReader(data)
		id := r.ReadVarInt()
		t.hurtAnims = append(t.hurtAnims, ThrownEvent{Id: id})
	case protocol.IDPlayDamageEvent:
		r := protocol.NewReader(data)
		id := r.ReadVarInt()
		damageType := r.ReadVarInt()
		t.DamageEvents = append(t.DamageEvents, ThrownDamageEvent{Id: id, DamageType: damageType})
	case protocol.IDPlayRemoveEntities:
		r := protocol.NewReader(data)
		count := r.ReadVarInt()
		var ids []int32
		for range count {
			ids = append(ids, r.ReadVarInt())
		}
		t.removes = append(t.removes, ids)
	}
}

func ReadThrownSpawn(c *Client, data []byte) ThrownSpawn {
	c.T.Helper()
	r := protocol.NewReader(data)
	s := ThrownSpawn{}
	s.EntityID = r.ReadVarInt()
	if s.EntityID == 0 {
		c.T.Fatal("spawn entity ID = 0, want a real entity ID")
	}
	s.Uuid = r.ReadUUID()
	s.EntityType = r.ReadVarInt()
	s.X, s.Y, s.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
	s.Vx, s.Vy, s.Vz = r.ReadLpVec3()
	s.Pitch = r.ReadAngle()
	s.yaw = r.ReadAngle()
	r.ReadAngle() // head yaw, which a projectile does not carry
	s.OwnerID = r.ReadVarInt()
	if err := r.Err(); err != nil {
		c.T.Fatalf("spawn entity: %v", err)
	}
	return s
}

func (tr *ThrownTraffic) MetasOf(id int32) []ThrownMeta {
	var out []ThrownMeta
	for _, m := range tr.metas {
		if m.Id == id {
			out = append(out, m)
		}
	}
	return out
}

func (tr *ThrownTraffic) PositionsOf(id int32) []ThrownPosition {
	var out []ThrownPosition
	for _, p := range tr.positions {
		if p.Id == id {
			out = append(out, p)
		}
	}
	return out
}

func (tr *ThrownTraffic) EventsOf(id int32) []ThrownEvent {
	var out []ThrownEvent
	for _, e := range tr.Events {
		if e.Id == id {
			out = append(out, e)
		}
	}
	return out
}

func (tr *ThrownTraffic) RemovalCount(id int32) int {
	n := 0
	for _, ids := range tr.removes {
		for _, one := range ids {
			if one == id {
				n++
			}
		}
	}
	return n
}

func (tr *ThrownTraffic) RemovedOnce(id int32) bool {
	return tr.RemovalCount(id) == 1
}

func (tr *ThrownTraffic) DamageEventsOf(id int32) []ThrownDamageEvent {
	var out []ThrownDamageEvent
	for _, d := range tr.DamageEvents {
		if d.Id == id {
			out = append(out, d)
		}
	}
	return out
}

func (tr *ThrownTraffic) HurtAnimationsOf(id int32) []ThrownEvent {
	var out []ThrownEvent
	for _, h := range tr.hurtAnims {
		if h.Id == id {
			out = append(out, h)
		}
	}
	return out
}

func (tr *ThrownTraffic) HealthsOf(id int32) []float32 {
	var out []float32
	for _, h := range tr.healths {
		if h.Id == id {
			out = append(out, h.Health)
		}
	}
	return out
}

func (tr *ThrownTraffic) SpawnOfType(entityType int32) *ThrownSpawn {
	for i := range tr.Spawns {
		if tr.Spawns[i].EntityType == entityType {
			return &tr.Spawns[i]
		}
	}
	return nil
}

func UseHeld(c *Client, yaw, pitch float32) {
	c.T.Helper()
	c.Send(protocol.IDPlayUseItem, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.HandMain)
		b.PutVarInt(1) // block change sequence, whose ack only a dig asks for
		b.PutF32(yaw)
		b.PutF32(pitch)
	})
}

func (c *Client) ExpectThrownSpawn(srv *server.Server, entityType int32) ThrownSpawn {
	c.T.Helper()
	var spawn ThrownSpawn
	if !c.ReadTicks(srv, SkeletonTicks, func(gotID int32, data []byte) bool {
		if gotID == protocol.IDPlaySpawnEntity {
			if s := ReadThrownSpawn(c, data); s.EntityType == entityType {
				spawn = s
				return true
			}
		}
		return false
	}) {
		c.T.Fatal("no thrown body came into the world")
	}
	return spawn
}

func SpawnEntityHead(data []byte) (int32, int32) {
	r := protocol.NewReader(data)
	id := r.ReadVarInt()
	if r.Err() != nil {
		return 0, 0
	}
	r.ReadUUID()
	if r.Err() != nil {
		return 0, 0
	}
	return id, r.ReadVarInt()
}

const TotemEffectAddedFlags = 0x02 | 0x04 | 0x08

func (c *Client) ExpectMobEffectAdded(entityID, effect, amplifier, duration int32) {
	c.T.Helper()
	data := c.ExpectSurvival(protocol.IDPlayUpdateMobEffect)
	r := protocol.NewReader(data)
	if got := r.ReadVarInt(); got != entityID {
		c.T.Errorf("mob effect put on entity %d, want %d", got, entityID)
	}
	if got, want := r.ReadVarInt(), effect; got != want {
		c.T.Errorf("mob effect = %d, want %d", got, want)
	}
	if got, want := r.ReadVarInt(), amplifier; got != want {
		c.T.Errorf("mob effect %d amplifier = %d, want %d", effect, got, want)
	}
	if got, want := r.ReadVarInt(), duration; got != want {
		c.T.Errorf("mob effect %d duration = %d, want %d", effect, got, want)
	}
	if got := r.ReadU8(); got != TotemEffectAddedFlags {
		c.T.Errorf("mob effect %d flags = %#02x, want %#02x (particles, icon, blend)",
			effect, got, TotemEffectAddedFlags)
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("update mob effect: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("update mob effect has %d bytes left over", r.Remaining())
	}
}

func (c *Client) ExpectMobEffectRemoved(entityID int32) int32 {
	c.T.Helper()
	data := c.ExpectSurvival(protocol.IDPlayRemoveMobEffect)
	r := protocol.NewReader(data)
	if got := r.ReadVarInt(); got != entityID {
		c.T.Errorf("mob effect taken off entity %d, want %d", got, entityID)
	}
	effect := r.ReadVarInt()
	if err := r.Err(); err != nil {
		c.T.Fatalf("remove mob effect: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("remove mob effect has %d bytes left over", r.Remaining())
	}
	return effect
}

func PotionStack(t *testing.T, item string, potion int32, count int32) protocol.ItemStack {
	t.Helper()
	var value protocol.Buffer
	value.PutBool(true)
	value.PutVarInt(potion)
	value.PutBool(false) // no custom colour
	value.PutVarInt(0)   // no custom effects
	value.PutBool(false) // no custom name
	return protocol.ItemStack{
		ItemID: MustItemID(t, item), Count: count,
		Raw: []protocol.RawComponent{
			{Type: protocol.DataComponentPotionContents, Data: value.Bytes()},
		},
	}
}

var (
	PoisonBrewing = registry.MustPotion("minecraft:poison")
	PoisonEffect  = registry.MustMobEffect("minecraft:poison")
	PoisonFlags   = uint8(0x02 | 0x04 | 0x08)
)

func fireworksComponent(flight, explosions int32) []byte {
	var b protocol.Buffer
	b.PutVarInt(flight)
	b.PutVarInt(explosions)
	for range explosions {
		b.PutVarInt(0) // the shape, small ball
		b.PutVarInt(0) // the colours
		b.PutVarInt(0) // the fade colours
		b.PutBool(false)
		b.PutBool(false)
	}
	return b.Bytes()
}

func FireworkStack(flight, explosions int32) protocol.ItemStack {
	return protocol.ItemStack{
		ItemID: MustItem("minecraft:firework_rocket"),
		Count:  1,
		Raw:    []protocol.RawComponent{{Type: protocol.DataComponentFireworks, Data: fireworksComponent(flight, explosions)}},
	}
}

func PvpOffServer(t *testing.T) (*server.Server, func() *Client) {
	t.Helper()
	return Start(t, CombatTestConfig(), func(s *server.Server) {
		s.SetGameRule("pvp", false)
	})
}

func NightWorld(srv *server.Server, c *Client) {
	srv.SetPaused(true)
	srv.SetDayTime(Midnight)
	c.Settle()
}

type WindBurst struct {
	Explosion
	Particle, Sound, Alternatives int32
}

func ReadWindBurst(c *Client, data []byte) WindBurst {
	c.T.Helper()
	r := protocol.NewReader(data)
	e := WindBurst{}
	e.X, e.Y, e.Z, e.Radius = r.ReadF64(), r.ReadF64(), r.ReadF64(), r.ReadF32()
	e.BlockCount = r.ReadI32()
	if e.Pushed = r.ReadBool(); e.Pushed {
		e.KX, e.KY, e.KZ = r.ReadF64(), r.ReadF64(), r.ReadF64()
	}
	e.Particle, e.Sound, e.Alternatives = r.ReadVarInt(), r.ReadVarInt(), r.ReadVarInt()
	e.PlaySound = r.ReadBool()
	if err := r.Err(); err != nil || r.Remaining() != 0 {
		c.T.Fatalf("explosion packet: err %v, %d bytes left over", err, r.Remaining())
	}
	return e
}

func GivePearls(t *testing.T, srv *server.Server) {
	t.Helper()
	srv.GiveSlot("Thrower", 36, protocol.ItemStack{ItemID: MustItem("minecraft:ender_pearl"), Count: 16})
}

type ParticleTail struct {
	LongDistance, AlwaysShow bool
	X, Y, Z                  float64
	DX, DY, DZ, Speed        float32
	Count                    int32
}

func ReadParticleTail(t *testing.T, r *protocol.Reader) ParticleTail {
	t.Helper()
	var p ParticleTail
	p.LongDistance, p.AlwaysShow = r.ReadBool(), r.ReadBool()
	p.X, p.Y, p.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
	p.DX, p.DY, p.DZ = r.ReadF32(), r.ReadF32(), r.ReadF32()
	p.Speed = r.ReadF32()
	if sy, sz := r.ReadF32(), r.ReadF32(); sy != p.Speed || sz != p.Speed {
		t.Errorf("particle max speeds %v %v %v differ", p.Speed, sy, sz)
	}
	p.Count = r.ReadVarInt()
	if kind := r.ReadVarInt(); kind != 0 {
		t.Errorf("particle randomization type = %d, want 0", kind)
	}
	return p
}
