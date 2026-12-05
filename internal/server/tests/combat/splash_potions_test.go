package combat

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

const potionDeadlineTicks = 120

func potionStack(t *testing.T, item string, potion int32, count int32) protocol.ItemStack {
	t.Helper()
	var value protocol.Buffer
	value.PutBool(true)
	value.PutVarInt(potion)
	value.PutBool(false) // no custom colour
	value.PutVarInt(0)   // no custom effects
	value.PutBool(false) // no custom name
	return protocol.ItemStack{
		ItemID: servertest.MustItemID(t, item), Count: count,
		Raw: []protocol.RawComponent{
			{Type: protocol.DataComponentPotionContents, Data: value.Bytes()},
		},
	}
}

var (
	poisonBrewing       = registry.MustPotion("minecraft:poison")
	poisonEffect        = registry.MustMobEffect("minecraft:poison")
	instantDamageEffect = registry.MustMobEffect("minecraft:instant_damage")
	instantHealthEffect = registry.MustMobEffect("minecraft:instant_health")
	absorptionEffect    = registry.MustMobEffect("minecraft:absorption")
	saturationEffect    = registry.MustMobEffect("minecraft:saturation")
	poisonFlags         = uint8(0x02 | 0x04 | 0x08)
)

func poisonColour() int32 {
	opaque := int32(0xFF)
	return opaque<<24 | int32(registry.MobEffectOf(poisonEffect).Color&0xFFFFFF)
}

type worldEffect struct {
	event   int32
	x, y, z int32
	data    int32
}

func worldEffectFor(data []byte) worldEffect {
	r := protocol.NewReader(data)
	w := worldEffect{event: r.ReadI32()}
	w.x, w.y, w.z = r.ReadPosition()
	w.data = r.ReadI32()
	return w
}

type cloudMeta struct {
	entityID     int32
	hasRadius    bool
	radius       float32
	hasWaiting   bool
	waiting      bool
	hasParticle  bool
	particleType int32
	colour       int32
}

func readCloudMeta(c *servertest.Client, data []byte, clouds map[int32]bool) (cloudMeta, bool) {
	c.T.Helper()
	r := protocol.NewReader(data)
	m := cloudMeta{entityID: r.ReadVarInt()}
	if !clouds[m.entityID] {
		return m, false
	}
	fields, ok := servertest.ReadMetadata(r)
	if !ok {
		c.T.Fatal("cloud metadata did not decode")
	}
	for _, e := range fields {
		switch fieldType := e.Typ; e.Index {
		case protocol.MetadataIndexCloudRadius:
			if fieldType != protocol.MetadataFloat {
				c.T.Fatalf("cloud radius field type = %d, want %d (a float)", fieldType, protocol.MetadataFloat)
			}
			m.radius, m.hasRadius = e.FloatVal, true
		case protocol.MetadataIndexCloudWaiting:
			if fieldType != protocol.MetadataBoolean {
				c.T.Fatalf("cloud waiting field type = %d, want %d (a boolean)", fieldType, protocol.MetadataBoolean)
			}
			m.waiting, m.hasWaiting = e.FlagVal, true
		case protocol.MetadataIndexCloudParticle:
			if fieldType != protocol.MetadataParticle {
				c.T.Fatalf("cloud particle field type = %d, want %d (a particle)", fieldType, protocol.MetadataParticle)
			}
			m.particleType, m.colour, m.hasParticle = e.Particles[0][0], e.Particles[0][1], true
		}
	}
	if r.Err() != nil {
		c.T.Fatalf("cloud metadata: %v", r.Err())
	}
	if r.Remaining() != 0 {
		c.T.Errorf("cloud metadata has %d bytes left over", r.Remaining())
	}
	return m, true
}

type potionWitness struct {
	sounds        []servertest.ThrownSound
	spawns        []servertest.ThrownSpawn
	metas         []servertest.ThrownMeta
	events        []servertest.ThrownEvent
	worldEvents   []worldEffect
	mobEffects    []servertest.MobEffect
	cloudMetas    []cloudMeta
	healths       map[int32][]float32
	particleTells map[int32][][][2]int32
	magicBites    map[int32]int
	removes       map[int32]int
	bodies        map[int32]bool
	clouds        map[int32]bool
	thrownIDs     map[int32]bool
}

func newPotionWitness() *potionWitness {
	return &potionWitness{
		healths:       map[int32][]float32{},
		particleTells: map[int32][][][2]int32{},
		magicBites:    map[int32]int{},
		removes:       map[int32]int{},
		bodies:        map[int32]bool{},
		clouds:        map[int32]bool{},
		thrownIDs:     map[int32]bool{},
	}
}

func (w *potionWitness) hears(entityID int32) {
	w.bodies[entityID] = true
}

func (w *potionWitness) listenWhile(srv *server.Server, c *servertest.Client, ticks int) {
	c.T.Helper()
	c.ReadTicks(srv, ticks, func(gotID int32, data []byte) bool {
		w.note(c, gotID, data)
		return false
	})
}

func (w *potionWitness) note(c *servertest.Client, packetID int32, data []byte) {
	c.T.Helper()
	switch packetID {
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
			if n, ok := servertest.SoundEventName(wireID - 1); ok {
				name = n
			}
		}
		w.sounds = append(w.sounds, servertest.ThrownSound{
			Name: name, Category: category,
			X: x, Y: y, Z: z, Volume: volume, Pitch: pitch,
		})
	case protocol.IDPlaySpawnEntity:
		spawn := servertest.ReadThrownSpawn(c, data)
		w.spawns = append(w.spawns, spawn)
		switch spawn.EntityType {
		case protocol.EntityTypeAreaEffectCloud:
			w.clouds[spawn.EntityID] = true
		case protocol.EntityTypeSplashPotion, protocol.EntityTypeLingeringPotion:
			w.thrownIDs[spawn.EntityID] = true
		}
	case protocol.IDPlayEntityMetadata:
		m, mine := servertest.ReadBodyMetadata(c, data, w.bodies)
		if mine {
			if m.HasParticles {
				w.particleTells[m.EntityID] = append(w.particleTells[m.EntityID], m.Particles)
			}
			if m.HasHealth {
				w.healths[m.EntityID] = append(w.healths[m.EntityID], m.Health)
			}
			return
		}
		if cm, mine := readCloudMeta(c, data, w.clouds); mine {
			w.cloudMetas = append(w.cloudMetas, cm)
			return
		}
		if tm, mine := readThrownItemMeta(c, data, w.thrownIDs); mine {
			w.metas = append(w.metas, tm)
		}
	case protocol.IDPlayEntityEvent:
		r := protocol.NewReader(data)
		id := r.ReadVarInt()
		w.events = append(w.events, servertest.ThrownEvent{Id: id, Status: r.ReadU8()})
	case protocol.IDPlayRemoveEntities:
		for _, id := range removeEntitiesOf(c, data) {
			w.removes[id]++
		}
	case protocol.IDPlayWorldEvent:
		w.worldEvents = append(w.worldEvents, worldEffectFor(data))
	case protocol.IDPlayUpdateMobEffect:
		w.mobEffects = append(w.mobEffects, servertest.MobEffectFor(data))
	case protocol.IDPlayDamageEvent:
		r := protocol.NewReader(data)
		victim := r.ReadVarInt()
		if kind := r.ReadVarInt(); kind == registry.MustID("minecraft:damage_type", "minecraft:magic") {
			w.magicBites[victim]++
		}
	}
}

func removeEntitiesOf(c *servertest.Client, data []byte) []int32 {
	c.T.Helper()
	r := protocol.NewReader(data)
	var ids []int32
	for count := r.ReadVarInt(); count > 0; count-- {
		ids = append(ids, r.ReadVarInt())
	}
	return ids
}

func readThrownItemMeta(c *servertest.Client, data []byte, thrownIDs map[int32]bool) (servertest.ThrownMeta, bool) {
	c.T.Helper()
	r := protocol.NewReader(data)
	m := servertest.ThrownMeta{Id: r.ReadVarInt()}
	if !thrownIDs[m.Id] {
		return m, false
	}
	fields, ok := servertest.ReadMetadata(r)
	if !ok {
		c.T.Fatal("thrown body metadata did not decode")
	}
	if e := servertest.MetaOf(fields, protocol.MetadataIndexItemSlot); e != nil && e.Typ == protocol.MetadataSlot {
		m.Count, m.Item = e.SlotVal.Count, e.SlotVal.ItemID
	}
	if r.Err() != nil {
		c.T.Fatalf("thrown body metadata: %v", r.Err())
	}
	if r.Remaining() != 0 {
		c.T.Errorf("thrown body metadata has %d bytes left over", r.Remaining())
	}
	return m, m.Item != 0
}

func (w *potionWitness) spawnOfType(entityType int32) *servertest.ThrownSpawn {
	for i := range w.spawns {
		if w.spawns[i].EntityType == entityType {
			return &w.spawns[i]
		}
	}
	return nil
}

func (w *potionWitness) soundNamed(name string) *servertest.ThrownSound {
	for i := range w.sounds {
		if w.sounds[i].Name == name {
			return &w.sounds[i]
		}
	}
	return nil
}

func (w *potionWitness) throwSounds(t *testing.T, name string, category int32) {
	t.Helper()
	sound := w.soundNamed(name)
	if sound == nil {
		t.Fatalf("no %s was played", name)
	}
	if sound.Category != category {
		t.Errorf("the throw's sound category = %d, want %d", sound.Category, category)
	}
	if sound.X != 0.5 || sound.Y != 64 || sound.Z != 0.5 {
		t.Errorf("the throw's sound played from (%v %v %v), want the thrower's feet", sound.X, sound.Y, sound.Z)
	}
	if sound.Volume != 0.5 {
		t.Errorf("the throw's sound volume = %v, want the vanilla half", sound.Volume)
	}
	if sound.Pitch < 0.3 || sound.Pitch > 0.51 {
		t.Errorf("the throw's sound pitch = %v, want the roll's third to a half", sound.Pitch)
	}
}

func TestASplashPoisonPotionShattersAndPoisonsTheCowBesideIt(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Dial(t, servertest.MobTestConfig())
	c.Login("Splasher")
	c.Configure()
	playerID := c.EnterWorldAs("Splasher")
	c.Settle()

	cow := srv.SpawnMob("minecraft:cow", 2.0, 64, 0.5)
	cowSpawn := c.ExpectMobSpawn(protocol.EntityTypeCow)
	if cowSpawn.EntityID != cow {
		t.Fatalf("the planted cow spawned as id %d, want %d", cowSpawn.EntityID, cow)
	}
	srv.SetMobNoAI(cow)

	splash := potionStack(t, "minecraft:splash_potion", poisonBrewing, 2)
	servertest.HoldTicks(t, srv)
	srv.GiveSlot("Splasher", 36, splash)
	c.MoveTo(0.5, 64, 0.5, -90, 90)
	servertest.UseHeld(c, -90, 90)

	w := newPotionWitness()
	w.hears(cow)
	w.listenWhile(srv, c, potionDeadlineTicks)

	thrown := w.spawnOfType(protocol.EntityTypeSplashPotion)
	if thrown == nil {
		t.Fatal("no splash potion came into the world for the throw")
	}
	if thrown.OwnerID != playerID {
		t.Errorf("the potion's data field names entity %d, want the thrower's %d", thrown.OwnerID, playerID)
	}
	if d := thrown.Y - (64 + 1.62 - 0.1); d < -0.01 || d > 0.01 {
		t.Errorf("the potion was born at y=%v, want the thrower's eye less its tenth", thrown.Y)
	}
	if d := thrown.X - 0.5; d < -0.02 || d > 0.02 {
		t.Errorf("the potion was born at x=%v, want the thrower's own", thrown.X)
	}
	speed := thrown.Vx*thrown.Vx + thrown.Vy*thrown.Vy + thrown.Vz*thrown.Vz
	if speed < 0.2 || speed > 0.3 {
		t.Errorf("the potion flies at %v blocks a tick squared, want the half power's square's neighbourhood", speed)
	}
	if thrown.Vy >= 0 {
		t.Errorf("a throw pitched down flew up: vy=%v", thrown.Vy)
	}
	w.throwSounds(t, "minecraft:entity.splash_potion.throw", protocol.SoundCategoryPlayer)

	metas := 0
	for i := range w.metas {
		if w.metas[i].Id == thrown.EntityID {
			metas++
			if w.metas[i].Count != 1 || w.metas[i].Item != servertest.MustItemID(t, "minecraft:splash_potion") {
				t.Errorf("metadata %d carried %d of item %d, want the one splash potion", i, w.metas[i].Count, w.metas[i].Item)
			}
		}
	}
	if metas != 2 {
		t.Fatalf("the potion's metadata arrived %d times, want the spawn's and the first pass's", metas)
	}

	splashEvents := 0
	for _, ev := range w.worldEvents {
		if ev.event != 2002 || ev.data != poisonColour() {
			continue
		}
		if ev.x != 0 || ev.z != 0 || ev.y < 63 || ev.y > 64 {
			t.Errorf("the splash played at block (%d %d %d), want the thrower's feet", ev.x, ev.y, ev.z)
			continue
		}
		splashEvents++
	}
	if splashEvents != 1 {
		t.Errorf("the splash's world events with the poison's colour = %d, want the impact's one", splashEvents)
	}
	if len(w.events) != 0 {
		t.Errorf("the potion's entity events = %#v, want none: the shatter's telling is the world event's alone", w.events)
	}
	if w.removes[thrown.EntityID] != 1 {
		t.Errorf("the potion was taken out of the world %d times, want the shatter's once", w.removes[thrown.EntityID])
	}

	tells := w.particleTells[cow]
	if len(tells) == 0 {
		t.Fatal("the splash never poisoned the cow")
	}
	if got := tells[0]; len(got) != 1 || got[0] != servertest.PoisonParticles[0] {
		t.Errorf("the poisoned cow's particles = %v, want %v", got, servertest.PoisonParticles)
	}
	if w.magicBites[cow] == 0 {
		t.Error("the poison the splash left in the cow never bit as magic")
	}
	if healths := w.healths[cow]; len(healths) == 0 || healths[len(healths)-1] >= 10 {
		t.Errorf("the poisoned cow's healths = %v, want the bite's tell under ten", healths)
	}

	if left := srv.InventorySlot("Splasher", 36); left.ItemID != splash.ItemID || left.Count != 1 {
		t.Errorf("the hand holds %+v after the throw, want one thrown potion poorer and no bottle", left)
	}
}

func TestASplashPoisonPotionScalesItsPoisonByDistance(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig())
	a := connect()
	a.Login("Splasher")
	a.Configure()
	aID := a.EnterWorldAs("Splasher")

	b := connect()
	b.Login("Bystander")
	b.Configure()
	bID := b.EnterWorldAs("Bystander")
	b.MoveTo(2.0, 64, 0.5, 270, 0)
	a.Settle()
	b.Settle()

	srv.GiveSlot("Splasher", 36, potionStack(t, "minecraft:splash_potion", poisonBrewing, 1))
	a.MoveTo(0.5, 64, 0.5, -90, 90)
	servertest.UseHeld(a, -90, 90)

	awaitEffect := func(c *servertest.Client, entityWant int32) servertest.MobEffect {
		c.T.Helper()
		var got servertest.MobEffect
		if !c.ReadTicksSkipping(srv, potionDeadlineTicks, nil, func(id int32, data []byte) bool {
			if id != protocol.IDPlayUpdateMobEffect {
				return false
			}
			e := servertest.MobEffectFor(data)
			if e.Entity == entityWant && e.Effect == poisonEffect {
				got = e
				return true
			}
			return false
		}) {
			c.T.Fatalf("no poison was given to entity %d", entityWant)
		}
		return got
	}

	mine := awaitEffect(a, aID)
	theirs := awaitEffect(b, bID)
	if mine.Amplifier != 0 || mine.Duration != 900 || mine.Flags != poisonFlags {
		t.Errorf("the thrower's poison = %+v, want the brewing's whole 900 ticks at the drinking flags", mine)
	}
	if theirs.Amplifier != 0 || theirs.Flags != poisonFlags {
		t.Errorf("the bystander's poison = %+v, want the poison at the drinking flags", theirs)
	}
	if theirs.Duration <= 300 || theirs.Duration >= mine.Duration {
		t.Errorf("the bystander %d east got %d of poison, want the distance-scaled share below the thrower's %d",
			bID, theirs.Duration, mine.Duration)
	}
}

func TestALingeringPotionLeavesAShrinkingCloudThatPoisonsAndExpires(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig(), servertest.OpsListing(t, "Lingerer"))
	c := connect()
	c.Login("Lingerer")
	c.Configure()
	c.EnterWorldAs("Lingerer")
	c.Settle()

	cow := srv.SpawnMob("minecraft:cow", 6.5, 64, 0.5)
	cowSpawn := c.ExpectMobSpawn(protocol.EntityTypeCow)
	if cowSpawn.EntityID != cow {
		t.Fatalf("the planted cow spawned as id %d, want %d", cowSpawn.EntityID, cow)
	}
	srv.SetMobNoAI(cow)
	servertest.HoldTicks(t, srv)

	srv.GiveSlot("Lingerer", 36, potionStack(t, "minecraft:lingering_potion", poisonBrewing, 1))
	c.MoveTo(0.5, 64, 0.5, -90, 90)
	servertest.UseHeld(c, -90, 90)

	w := newPotionWitness()
	w.hears(cow)
	if !c.ReadTicksSkipping(srv, potionDeadlineTicks, nil, func(id int32, data []byte) bool {
		w.note(c, id, data)
		for _, m := range w.cloudMetas {
			if m.hasParticle {
				return true
			}
		}
		return false
	}) {
		t.Fatal("no area effect cloud arrived for the lingering throw")
	}
	srv.StopTick()
	c.SettleAndCollect(func(id int32, data []byte) { w.note(c, id, data) })

	thrown := w.spawnOfType(protocol.EntityTypeLingeringPotion)
	if thrown == nil {
		t.Fatal("no lingering potion came into the world for the throw")
	}
	w.throwSounds(t, "minecraft:entity.lingering_potion.throw", protocol.SoundCategoryNeutral)
	splashEvents := 0
	for _, ev := range w.worldEvents {
		if ev.event == 2002 && ev.data == poisonColour() && ev.x == 0 && ev.z == 0 && ev.y >= 63 && ev.y <= 64 {
			splashEvents++
		}
	}
	if splashEvents != 1 {
		t.Errorf("the shatter's world events with the poison's colour = %d, want the impact's one", splashEvents)
	}
	if len(w.events) != 0 {
		t.Errorf("the potion's entity events = %#v, want none: a thrown potion plays no status of its own", w.events)
	}
	if w.removes[thrown.EntityID] != 1 {
		t.Errorf("the potion was taken out of the world %d times, want the shatter's once", w.removes[thrown.EntityID])
	}
	metas := 0
	for i := range w.metas {
		if w.metas[i].Id == thrown.EntityID {
			metas++
			if w.metas[i].Count != 1 || w.metas[i].Item != servertest.MustItemID(t, "minecraft:lingering_potion") {
				t.Errorf("metadata %d carried %d of item %d, want the one lingering potion", i, w.metas[i].Count, w.metas[i].Item)
			}
		}
	}
	if metas != 2 {
		t.Fatalf("the potion's metadata arrived %d times, want the spawn's and the first pass's", metas)
	}

	cloud := w.spawnOfType(protocol.EntityTypeAreaEffectCloud)
	if d := cloud.X - 0.5; d < -0.1 || d > 0.1 {
		t.Errorf("the cloud stands at x=%v, want the shatter point's own", cloud.X)
	}
	if d := cloud.Y - 64; d < -0.11 || d > 0.1 {
		t.Errorf("the cloud stands at y=%v, want the shatter point's own", cloud.Y)
	}
	if d := cloud.Z - 0.5; d < -0.1 || d > 0.1 {
		t.Errorf("the cloud stands at z=%v, want the shatter point's own", cloud.Z)
	}
	spawnMetas := 0
	for _, m := range w.cloudMetas {
		if m.entityID != cloud.EntityID || !m.hasParticle {
			continue
		}
		spawnMetas++
		if m.particleType != protocol.ParticleEntityEffect || m.colour != poisonColour() {
			t.Errorf("the cloud's particle = (%d, %#x), want the poison's entity effect", m.particleType, m.colour)
		}
		if m.hasRadius || m.hasWaiting {
			t.Errorf("the cloud's first metadata carried a radius %v or waiting %v, want only the particle", m.hasRadius, m.hasWaiting)
		}
	}
	if spawnMetas != 1 {
		t.Fatalf("the cloud's particle metadatas = %d, want the spawn's one", spawnMetas)
	}

	c.ChatCommand("tp Lingerer -6.0 64 0.5")

	tick := func() {
		srv.TickClouds(1)
		srv.TickMobs(1)
		c.SettleAndCollect(func(id int32, data []byte) { w.note(c, id, data) })
	}
	poisoned := func() bool {
		tells := w.particleTells[cow]
		return len(tells) > 0 && len(tells[len(tells)-1]) > 0
	}
	cleared := func() bool {
		tells := w.particleTells[cow]
		return len(tells) > 0 && len(tells[len(tells)-1]) == 0
	}

	tick()
	waitingTold := false
	for _, m := range w.cloudMetas {
		if m.entityID == cloud.EntityID && m.hasWaiting && m.waiting {
			waitingTold = true
		}
	}
	if !waitingTold {
		t.Error("the cloud's waiting flag was never told, want the first tick's true")
	}

	c.ChatCommand("tp @e[type=minecraft:cow] 2.0 64 0.5")
	for range 15 {
		tick()
		if poisoned() {
			break
		}
	}
	if !poisoned() {
		t.Fatal("the cloud never poisoned the cow that walked into it")
	}

	w.particleTells[cow] = nil
	c.ChatCommand("effect clear @e[type=minecraft:cow]")
	for range 8 {
		tick()
		if cleared() {
			break
		}
	}
	if !cleared() {
		t.Fatal("the cloud's poison was never cleared from the cow")
	}
	cameBack := false
	for range 30 {
		tick()
		if poisoned() {
			cameBack = true
			break
		}
	}
	if !cameBack {
		t.Fatal("the cleared poison never came back, want the cloud to poison its bodies again")
	}
	if tells := w.particleTells[cow]; len(tells) == 0 || !slices.Equal(tells[len(tells)-1], servertest.PoisonParticles) {
		t.Errorf("the cloud's repoisoned particles = %v, want %v", tells[len(tells)-1], servertest.PoisonParticles)
	}

	c.ChatCommand("tp @e[type=minecraft:cow] 9.0 64 0.5")
	tick()
	w.particleTells[cow] = nil
	radii := w.radiusMetas(cloud.EntityID)

	servertest.FreezeUntilHeld(t, srv)
	servertest.ReleaseTicks(t, srv)
	late := connect()
	late.Login("Watcher")
	late.Configure()
	w2 := newPotionWitness()
	late.ReadJoin(func(id int32, data []byte) { w2.note(late, id, data) })
	late.MarkLoaded()
	late.ReadTicksSkipping(srv, potionDeadlineTicks, nil, func(id int32, data []byte) bool {
		w2.note(late, id, data)
		for _, m := range w2.cloudMetas {
			if m.hasParticle && m.particleType == protocol.ParticleEntityEffect && m.colour == poisonColour() {
				return true
			}
		}
		return false
	})
	if crux := w2.spawnOfType(protocol.EntityTypeAreaEffectCloud); crux == nil {
		srv.StopTick()
		t.Fatal("the late joiner was not shown the standing cloud")
	} else if d := crux.X - cloud.X; d < -0.01 || d > 0.01 {
		srv.StopTick()
		t.Errorf("the late joiner's cloud stands at x=%v, want the living one's %v", crux.X, cloud.X)
	}
	srv.StopTick()
	srv.SetTickFrozen(false) // the hand ticks below are the world's own again
	c.ChatCommand("tp Watcher -8.0 64 0.5")
	tick()

	removed := false
	for range 480 {
		tick()
		if w.removes[cloud.EntityID] > 0 {
			removed = true
			break
		}
	}
	if !removed {
		t.Fatal("the cloud never expired, want the shrunk radius's removal before the duration's own")
	}
	now := w.radiusMetas(cloud.EntityID)
	if len(now) <= len(radii) {
		t.Fatalf("the cloud's radius was told %d times over its life, want the shrinkage's every tick", len(now))
	}
	if last := now[len(now)-1]; last >= 0.55 || last < 0.495 {
		t.Errorf("the last radius told = %v, want the half-block floor the cloud dies at", last)
	}
	for _, r := range now[:min(3, len(now))] {
		if r <= 2.0 {
			t.Errorf("the cloud's radius began at %v, want the three the shatter sets", r)
		}
	}
	c.ChatCommand("effect clear @e[type=minecraft:cow]")
	for range 8 {
		tick()
		if cleared() {
			break
		}
	}
	if !cleared() {
		t.Fatal("the cow's poison was never cleared")
	}
	stayedCleared := true
	for range 40 {
		tick()
		if poisoned() {
			stayedCleared = false
			break
		}
	}
	if !stayedCleared {
		t.Error("the expired cloud poisoned the cow again after its removal")
	}
	if left := srv.InventorySlot("Lingerer", 36); left.Count != 0 {
		t.Errorf("the hand holds %+v after the throw, want the last potion spent", left)
	}
}

func (w *potionWitness) radiusMetas(entityID int32) []float32 {
	var out []float32
	for _, m := range w.cloudMetas {
		if m.entityID == entityID && m.hasRadius {
			out = append(out, m.radius)
		}
	}
	return out
}

func TestThrownPotionCustomColor(t *testing.T) {
	t.Parallel()
	const red, opaqueRed int32 = 16711680, -65536
	checkCloud := func(t *testing.T, w *potionWitness) {
		t.Helper()
		for _, m := range w.cloudMetas {
			if m.hasParticle {
				if m.particleType != protocol.ParticleEntityEffect || m.colour != opaqueRed {
					t.Errorf("cloud particle type and colour = (%d, %d), want (%d, %d)", m.particleType, m.colour, protocol.ParticleEntityEffect, opaqueRed)
				}
				return
			}
		}
		t.Error("no cloud particle metadata")
	}
	for _, item := range []registry.Item{registry.ItemSplashPotion, registry.ItemLingeringPotion} {
		t.Run(item.Name(), func(t *testing.T) {
			srv, c := servertest.Join(t, servertest.MobTestConfig(), "Thrower")
			servertest.HoldTicks(t, srv)
			stack := protocol.ItemStack{ItemID: int32(item), Count: 1}
			colour := red
			stack.SetPotionContents(protocol.PotionContents{Potion: registry.MustPotion("minecraft:night_vision"), CustomColor: &colour})
			srv.GiveSlot("Thrower", 36, stack)
			c.MoveTo(0.5, 64, 0.5, -90, 90)
			servertest.UseHeld(c, -90, 90)

			w := newPotionWitness()
			w.listenWhile(srv, c, 20)
			i := slices.IndexFunc(w.worldEvents, func(ev worldEffect) bool { return ev.event == protocol.WorldEventPotionSplash })
			if i < 0 {
				t.Error("no potion shatter event")
			} else if got := w.worldEvents[i].data; got != red {
				t.Errorf("potion shatter colour = %d, want %d", got, red)
			}
			if item == registry.ItemLingeringPotion {
				checkCloud(t, w)
			}
		})
	}
	t.Run("cloud from NBT", func(t *testing.T) {
		srv, c := servertest.Join(t, servertest.MobTestConfig(), "Op", servertest.OpsListing(t, "Op"))
		servertest.HoldTicks(t, srv)
		c.ChatCommand(`summon area_effect_cloud 0.5 64 0.5 {Duration:600,potion_contents:{potion:"minecraft:night_vision",custom_color:16711680}}`)
		w := newPotionWitness()
		w.listenWhile(srv, c, 20)
		checkCloud(t, w)
	})
}

func TestALingeringPotionWithoutEffectsLeavesNoCloud(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig())
	a := connect()
	a.Login("Waterer")
	a.Configure()
	a.EnterWorldAs("Waterer")
	b := connect()
	b.Login("Mundaner")
	b.Configure()
	b.EnterWorldAs("Mundaner")
	a.MoveTo(0.5, 64, 0.5, -90, 90)
	b.MoveTo(10.5, 64, 0.5, -90, 90)
	a.Settle()
	b.Settle()

	servertest.HoldTicks(t, srv)
	srv.GiveSlot("Waterer", 36, potionStack(t, "minecraft:lingering_potion", registry.MustPotion("minecraft:water"), 1))
	srv.GiveSlot("Mundaner", 36, potionStack(t, "minecraft:lingering_potion", registry.MustPotion("minecraft:mundane"), 1))
	servertest.UseHeld(a, -90, 90)
	servertest.UseHeld(b, -90, 90)

	w := newPotionWitness()
	w.listenWhile(srv, a, potionDeadlineTicks)
	if cloud := w.spawnOfType(protocol.EntityTypeAreaEffectCloud); cloud != nil {
		t.Errorf("a lingering potion with no effects left a cloud: %+v", cloud)
	}
	counts := map[int32]int{}
	for _, ev := range w.worldEvents {
		counts[ev.event]++
	}
	if len(w.worldEvents) != 4 || counts[protocol.WorldEventPotionSplash] != 2 || counts[protocol.WorldEventPotionBreakSound] != 2 {
		t.Errorf("the two shatters played world events %v, want each one's 2002 and 1053", counts)
	}
}

func TestASplashWaterPotionDousesFireAndPutsOutTheBurning(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Dial(t, servertest.MobTestConfig())
	c.Login("Douser")
	c.Configure()
	c.EnterWorldAs("Douser")
	c.Settle()

	fire := registry.MustState("minecraft:fire", nil)
	if !srv.SetBlock(0, 64, 1, fire) {
		t.Fatal("the fire beside the thrower could not be placed")
	}
	srv.SetPlayerFire("Douser", 200)
	servertest.HoldTicks(t, srv)
	srv.GiveSlot("Douser", 36, potionStack(t, "minecraft:splash_potion", registry.MustPotion("minecraft:water"), 1))
	c.MoveTo(0.5, 64, 0.5, -90, 90)
	servertest.UseHeld(c, -90, 90)

	w := newPotionWitness()
	w.listenWhile(srv, c, potionDeadlineTicks)
	if cloud := w.spawnOfType(protocol.EntityTypeAreaEffectCloud); cloud != nil {
		t.Errorf("a water splash left a cloud: %+v", cloud)
	}
	if got := srv.BlockAt(0, 64, 1); got != 0 {
		t.Errorf("the fire the water fell beside = state %d, want it doused to air", got)
	}
	if got := srv.PlayerFire("Douser"); got > 0 {
		t.Errorf("the burning thrower kept %d ticks of fire, want the water to put them out", got)
	}
	if w.soundNamed("minecraft:entity.generic.extinguish_fire") == nil {
		t.Error("the doused thrower's fizz was not heard")
	}
}

func TestASplashHarmingPotionScalesItsInstantDamageByDistance(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig())
	a := connect()
	a.Login("Thrower")
	a.Configure()
	a.EnterWorldAs("Thrower")
	b := connect()
	b.Login("Victim")
	b.Configure()
	b.EnterWorldAs("Victim")
	b.MoveTo(2.0, 64, 0.5, 270, 0)
	a.Settle()
	b.Settle()

	srv.SetHealth("Thrower", 20)
	srv.SetHealth("Victim", 20)
	srv.GiveSlot("Thrower", 36, potionStack(t, "minecraft:splash_potion", registry.MustPotion("minecraft:strong_harming"), 1))
	a.MoveTo(0.5, 64, 0.5, -90, 90)
	servertest.UseHeld(a, -90, 90)

	servertest.UntilTicks(t, srv, potionDeadlineTicks, "condition", func() bool {
		return srv.PlayerHealth("Thrower") < 20 && srv.PlayerHealth("Victim") < 20
	})
	whole := 20 - srv.PlayerHealth("Thrower")
	scaled := 20 - srv.PlayerHealth("Victim")
	if whole < 11.9 || whole > 12.1 {
		t.Errorf("the thrower took %v damage, want the whole 12 of Strong Harming", whole)
	}
	if scaled <= 0 || scaled >= whole {
		t.Errorf("the body two blocks away took %v, want the distance-scaled share below the thrower's %v", scaled, whole)
	}
}

func deathMessage(victim string, killer protocol.Text) []byte {
	var want protocol.Buffer
	want.PutText(protocol.Text{
		Translate: "death.attack.indirectMagic",
		With:      []protocol.Text{servertest.PlayerDisplayComponent(victim), killer},
	})
	want.PutBool(false)
	return want.Bytes()
}

func cloudHere(t *testing.T, srv *server.Server, specs []protocol.PotionEffectSpec, done func() bool) {
	t.Helper()
	srv.SpawnOwnerlessCloud(0.5, 64, 0.5, specs)
	for range 20 {
		srv.TickClouds(1)
		if done() {
			return
		}
	}
	t.Fatal("the cloud never landed its effects")
}

func TestACloudsMagicBypassesAMobsArmour(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c, _ := servertest.JoinAs(t, cfg, "Bystander")
	srv.StopTick()
	zombie := srv.SpawnMob("minecraft:zombie", -0.5, 64, 0.5)
	c.Settle()
	srv.SetMobHealth(zombie, 10)
	srv.SetMobWorn(zombie, 2, protocol.ItemStack{ItemID: servertest.ItemIDOrDie(t, "minecraft:diamond_chestplate"), Count: 1})

	cloudHere(t, srv, []protocol.PotionEffectSpec{
		{ID: instantHealthEffect, Duration: 1, ShowParticles: true, ShowIcon: true},
	}, func() bool { h, _ := srv.MobHealth(zombie); return h != 10 })
	if h, _ := srv.MobHealth(zombie); h != 7 {
		t.Errorf("the armoured zombie is on %v health, want 7: armour does not soften magic", h)
	}
}

func TestASplashPotionDoesNotSplashASpectator(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig(), servertest.OpsListing(t, "Splasher"))
	a := connect()
	a.Login("Splasher")
	a.Configure()
	aID := a.EnterWorldAs("Splasher")
	b := connect()
	b.Login("Ghost")
	b.Configure()
	bID := b.EnterWorldAs("Ghost")
	b.MoveTo(1.0, 64, 0.5, 270, 0)
	a.Settle()
	b.Settle()

	a.ChatCommand("gamemode spectator Ghost")
	a.Settle()
	servertest.UntilTicks(t, srv, 1200, "condition", func() bool {
		return srv.PlayerGameMode("Ghost") == protocol.GameModeSpectator
	})
	a.Settle()
	b.Settle()

	servertest.HoldTicks(t, srv)
	srv.GiveSlot("Splasher", 36, potionStack(t, "minecraft:splash_potion", poisonBrewing, 1))
	a.MoveTo(0.5, 64, 0.5, -90, 90)
	servertest.UseHeld(a, -90, 90)

	if !a.PumpTicks(srv, uint64(potionDeadlineTicks), func(id int32, data []byte) bool {
		if id != protocol.IDPlayUpdateMobEffect {
			return false
		}
		e := servertest.MobEffectFor(data)
		return e.Entity == aID && e.Effect == poisonEffect
	}) {
		t.Fatal("the splash never poisoned the thrower under the shatter")
	}
	b.PumpTicks(srv, uint64(potionDeadlineTicks), func(id int32, data []byte) bool {
		if id != protocol.IDPlayUpdateMobEffect {
			return false
		}
		e := servertest.MobEffectFor(data)
		if e.Entity == bID {
			t.Error("a splash potion landed on a spectator no splash may touch")
			return true
		}
		return false
	})
}

type shatterOrder struct {
	ids        []int32
	spawnTypes []int32
}

func newShatterOrder() *shatterOrder { return &shatterOrder{} }

func (o *shatterOrder) note(c *servertest.Client, id int32, data []byte) {
	et := int32(-1)
	if id == protocol.IDPlaySpawnEntity {
		et = servertest.ReadThrownSpawn(c, data).EntityType
	}
	o.ids = append(o.ids, id)
	o.spawnTypes = append(o.spawnTypes, et)
}

func (o *shatterOrder) first(id int32) int {
	for i := range o.ids {
		if o.ids[i] == id {
			return i
		}
	}
	return -1
}

func (o *shatterOrder) firstSpawn(entityType int32) int {
	for i := range o.ids {
		if o.ids[i] == protocol.IDPlaySpawnEntity && o.spawnTypes[i] == entityType {
			return i
		}
	}
	return -1
}

func TestASplashWaterPotionReachesOnlyWithinFourBlocks(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig())
	a := connect()
	a.Login("Thrower")
	a.Configure()
	a.EnterWorldAs("Thrower")
	near := connect()
	near.Login("Near")
	near.Configure()
	near.EnterWorldAs("Near")
	far := connect()
	far.Login("Far")
	far.Configure()
	far.EnterWorldAs("Far")
	near.MoveTo(2.5, 64, 0.5, 270, 0)
	far.MoveTo(4.7, 64, 0.5, 270, 0)
	a.Settle()
	near.Settle()
	far.Settle()

	srv.StopTick()
	srv.SetPlayerFire("Near", 200)
	srv.SetPlayerFire("Far", 200)
	srv.GiveSlot("Thrower", 36, potionStack(t, "minecraft:splash_potion", registry.MustPotion("minecraft:water"), 1))
	a.MoveTo(0.5, 64, 0.5, -90, 90)
	servertest.UseHeld(a, -90, 90)
	a.Settle()

	const flightBudget = 40
	for range flightBudget {
		if srv.PlayerFire("Near") <= 0 {
			break
		}
		srv.RunTick()
	}
	if got := srv.PlayerFire("Near"); got > 0 {
		t.Fatalf("the splash did not put out the near body: burn %d", got)
	}
	if got := srv.PlayerFire("Far"); got <= 0 {
		t.Errorf("a burning body past the four-block reach was doused: burn %d", got)
	}
}

func splashWaterAt(t *testing.T, srv *server.Server, c *servertest.Client, name string) {
	t.Helper()
	srv.GiveSlot(name, 36, potionStack(t, "minecraft:splash_potion", registry.MustPotion("minecraft:water"), 1))
	c.MoveTo(0.5, 64, 0.5, -90, 90)
	servertest.UseHeld(c, -90, 90)
	c.ReadTicks(srv, 40, func(int32, []byte) bool { return false })
}

func TestASplashWaterPotionHurtsAndTeleportsAnEnderman(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Dial(t, servertest.MobTestConfig())
	c.Login("Splasher")
	c.Configure()
	c.EnterWorldAs("Splasher")
	c.Settle()
	servertest.HoldTicks(t, srv)

	id := srv.SpawnMob("minecraft:enderman", 2.0, 64, 0.5)
	srv.SetMobNoAI(id)
	before, _ := srv.MobHealth(id)
	x0, y0, z0, _ := srv.MobPos(id)
	splashWaterAt(t, srv, c, "Splasher")

	after, _ := srv.MobHealth(id)
	if got := before - after; got != 1 {
		t.Errorf("a water splash cost the enderman %v health, want 1", got)
	}
	if x, y, z, _ := srv.MobPos(id); x == x0 && y == y0 && z == z0 {
		t.Error("a water splash left the enderman where it stood, want it teleported")
	}
}
