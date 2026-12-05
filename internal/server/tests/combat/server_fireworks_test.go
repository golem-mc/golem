package combat

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func useItemOnFace(c *servertest.Client, x, y, z, face int32, cursorX, cursorY, cursorZ float32) {
	c.T.Helper()
	c.Send(protocol.IDPlayUseItemOn, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.HandMain)
		b.PutPosition(x, y, z)
		b.PutVarInt(face)
		b.PutF32(cursorX)
		b.PutF32(cursorY)
		b.PutF32(cursorZ)
		b.PutBool(false) // not inside the block clicked
		b.PutBool(false) // and not against the world border
		b.PutVarInt(1)   // the block change sequence
	})
}

type fireworkMetadata struct {
	entityID  int32
	item      *protocol.ItemStack
	attached  int32 // the entity the rocket rides, 0 where none was told
	shotAngle bool
	pose      int32
}

type fireworkTraffic struct {
	sounds       []servertest.ThrownSound
	spawns       []servertest.ThrownSpawn
	metas        []fireworkMetadata
	healths      []servertest.ThrownHealth
	damageEvents []servertest.ThrownDamageEvent
	hurtAnims    []servertest.ThrownEvent
	teleports    []servertest.ThrownTeleport
	motions      []servertest.ThrownVelocity
	positions    []servertest.ThrownPosition
	events       []servertest.ThrownEvent
	removes      [][]int32
	healthPings  []float64
}

func readFireworkTraffic(c *servertest.Client, srv *server.Server, ticks int) *fireworkTraffic {
	c.T.Helper()
	traffic := &fireworkTraffic{}
	c.ReadTicks(srv, ticks, func(gotID int32, data []byte) bool {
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
				if n, ok := servertest.SoundEventName(wireID - 1); ok {
					name = n
				}
			}
			traffic.sounds = append(traffic.sounds, servertest.ThrownSound{
				Name: name, Category: category,
				X: x, Y: y, Z: z, Volume: volume, Pitch: pitch,
			})
		case protocol.IDPlaySetHealth:
			r := protocol.NewReader(data)
			health := r.ReadF32()
			traffic.healthPings = append(traffic.healthPings, float64(health))
		case protocol.IDPlaySpawnEntity:
			traffic.spawns = append(traffic.spawns, servertest.ReadThrownSpawn(c, data))
		case protocol.IDPlayEntityMetadata:
			id := protocol.NewReader(data).ReadVarInt()
			fields, _ := servertest.MetadataFor(c.T, data, id)
			m := fireworkMetadata{entityID: id, pose: -1, attached: -1}
			if e := servertest.MetaOf(fields, protocol.MetadataIndexItemSlot); e != nil && e.Typ == protocol.MetadataSlot {
				m.item = &e.SlotVal
			}
			if e := servertest.MetaOf(fields, protocol.MetadataIndexFireworkAttachedTo); e != nil && e.Typ == protocol.MetadataOptionalVarInt {
				m.attached = e.VarintVal - 1
			}
			if e := servertest.MetaOf(fields, protocol.MetadataIndexFireworkShotAtAngle); e != nil && e.Typ == protocol.MetadataBoolean {
				m.shotAngle = e.FlagVal
			}
			if e := servertest.MetaOf(fields, protocol.MetadataIndexPose); e != nil && e.Typ == protocol.MetadataPose {
				m.pose = e.VarintVal
			}
			if e := servertest.MetaOf(fields, protocol.MetadataIndexLivingHealth); e != nil && e.Typ == protocol.MetadataFloat {
				traffic.healths = append(traffic.healths, servertest.ThrownHealth{Id: id, Health: e.FloatVal})
			}
			traffic.metas = append(traffic.metas, m)
		case protocol.IDPlayDamageEvent:
			r := protocol.NewReader(data)
			id := r.ReadVarInt()
			damageType := r.ReadVarInt()
			traffic.damageEvents = append(traffic.damageEvents, servertest.ThrownDamageEvent{Id: id, DamageType: damageType})
		case protocol.IDPlayHurtAnimation:
			r := protocol.NewReader(data)
			id := r.ReadVarInt()
			traffic.hurtAnims = append(traffic.hurtAnims, servertest.ThrownEvent{Id: id})
		case protocol.IDPlayTeleportEntity:
			r := protocol.NewReader(data)
			id := r.ReadVarInt()
			r.ReadVarInt() // position path
			x, y, z := r.ReadF64(), r.ReadF64(), r.ReadF64()
			traffic.teleports = append(traffic.teleports, servertest.ThrownTeleport{Id: id, X: x, Y: y, Z: z})
		case protocol.IDPlayEntityPosition:
			r := protocol.NewReader(data)
			id := r.ReadVarInt()
			onGround := r.ReadVarInt()&1 != 0
			dx, dy, dz := r.ReadI16(), r.ReadI16(), r.ReadI16()
			traffic.positions = append(traffic.positions, servertest.ThrownPosition{
				Id: id, Dx: int32(dx), Dy: int32(dy), Dz: int32(dz), OnGround: onGround,
			})
		case protocol.IDPlayEntityPositionRot:
			r := protocol.NewReader(data)
			id := r.ReadVarInt()
			onGround := r.ReadVarInt()&1 != 0
			dx, dy, dz := r.ReadI16(), r.ReadI16(), r.ReadI16()
			r.ReadU8() // yaw
			r.ReadU8() // pitch
			traffic.positions = append(traffic.positions, servertest.ThrownPosition{
				Id: id, Dx: int32(dx), Dy: int32(dy), Dz: int32(dz), OnGround: onGround,
			})
		case protocol.IDPlaySetEntityMotion:
			r := protocol.NewReader(data)
			id := r.ReadVarInt()
			vx, vy, vz := r.ReadLpVec3()
			traffic.motions = append(traffic.motions, servertest.ThrownVelocity{Id: id, Vx: vx, Vy: vy, Vz: vz})
		case protocol.IDPlayEntityEvent:
			r := protocol.NewReader(data)
			id := r.ReadI32()
			status := r.ReadU8()
			traffic.events = append(traffic.events, servertest.ThrownEvent{Id: id, Status: status})
		case protocol.IDPlayRemoveEntities:
			r := protocol.NewReader(data)
			count := r.ReadVarInt()
			var ids []int32
			for range count {
				ids = append(ids, r.ReadVarInt())
			}
			traffic.removes = append(traffic.removes, ids)
		}
		return false
	})
	return traffic
}

func (tr *fireworkTraffic) fireworkOf() *servertest.ThrownSpawn {
	for i := range tr.spawns {
		if tr.spawns[i].EntityType == protocol.EntityTypeFireworkRocket {
			return &tr.spawns[i]
		}
	}
	return nil
}

func (tr *fireworkTraffic) metasOf(id int32) []fireworkMetadata {
	var out []fireworkMetadata
	for _, m := range tr.metas {
		if m.entityID == id {
			out = append(out, m)
		}
	}
	return out
}

func (tr *fireworkTraffic) posesOf(id int32) []int32 {
	var out []int32
	for _, m := range tr.metas {
		if m.entityID == id && m.pose >= 0 {
			out = append(out, m.pose)
		}
	}
	return out
}

func (tr *fireworkTraffic) removedOnce(id int32) bool {
	times := 0
	for _, ids := range tr.removes {
		for _, gone := range ids {
			if gone == id {
				times++
			}
		}
	}
	return times == 1
}

func (tr *fireworkTraffic) eventsOf(id int32) []servertest.ThrownEvent {
	var out []servertest.ThrownEvent
	for _, e := range tr.events {
		if e.Id == id {
			out = append(out, e)
		}
	}
	return out
}

func (tr *fireworkTraffic) healthsOf(id int32) []float32 {
	var out []float32
	for _, h := range tr.healths {
		if h.Id == id {
			out = append(out, h.Health)
		}
	}
	return out
}

func TestAFireworkRocketLaunchesFromTheFaceItIsUsedOn(t *testing.T) {
	t.Parallel()
	srv, c, playerID := servertest.JoinAs(t, servertest.BowTestConfig(), "Launcher")
	srv.GiveSlot("Launcher", 36, protocol.ItemStack{
		ItemID: servertest.MustItem("minecraft:firework_rocket"), Count: 2})

	servertest.HoldTicks(t, srv)
	useItemOnFace(c, 3, 63, 1, protocol.FaceTop, 0.5, 0.9, 0.5)

	traffic := readFireworkTraffic(c, srv, 60)
	rocket := traffic.fireworkOf()
	if rocket == nil {
		t.Fatal("no firework rocket came into the world for the use")
	}
	if len(traffic.spawns) != 1 {
		t.Fatalf("the use spawned %d entities, want the one rocket", len(traffic.spawns))
	}
	if rocket.OwnerID != playerID {
		t.Errorf("the rocket's data field names entity %d, want the launcher's %d", rocket.OwnerID, playerID)
	}
	if d := rocket.X - 3.5; d < -0.01 || d > 0.01 {
		t.Errorf("the rocket was born at x=%v, want the cursor's 3.5", rocket.X)
	}
	if d := rocket.Y - (63 + 0.9 + 0.15); d < -0.01 || d > 0.01 {
		t.Errorf("the rocket was born at y=%v, want the click and the 0.15 off the top face", rocket.Y)
	}
	if d := rocket.Z - 1.5; d < -0.01 || d > 0.01 {
		t.Errorf("the rocket was born at z=%v, want the cursor's 1.5", rocket.Z)
	}
	if d := rocket.Vy - 0.05; d < -0.001 || d > 0.001 {
		t.Errorf("the rocket rises at vy=%v, want the vanilla twentieth of a block", rocket.Vy)
	}
	if rocket.Vx > 0.005 || rocket.Vx < -0.005 || rocket.Vz > 0.005 || rocket.Vz < -0.005 {
		t.Errorf("the rocket leans sideways at (%v %v), want the triangle's own small way", rocket.Vx, rocket.Vz)
	}
	var launchSound *servertest.ThrownSound
	for i := range traffic.sounds {
		if traffic.sounds[i].Name == "minecraft:entity.firework_rocket.launch" {
			launchSound = &traffic.sounds[i]
			break
		}
	}
	if launchSound == nil {
		t.Fatal("no firework launch sound was played")
	}
	if launchSound.Category != protocol.SoundCategoryAmbient {
		t.Errorf("the launch sound's category = %d, want the ambient", launchSound.Category)
	}
	if d := launchSound.X - 3.5; d < -0.13 || d > 0.13 {
		t.Errorf("the launch sound played from x=%v, want the rocket's own place", launchSound.X)
	}
	if d := launchSound.Y - 64.05; d < -0.3 || d > 0.3 {
		t.Errorf("the launch sound played from y=%v, want the rocket's first tick of rise", launchSound.Y)
	}
	if launchSound.Volume != 3.0 {
		t.Errorf("the launch sound's volume = %v, want three blocks", launchSound.Volume)
	}
	if launchSound.Pitch != 1.0 {
		t.Errorf("the launch sound's pitch = %v, want the one", launchSound.Pitch)
	}

	var slot *protocol.ItemStack
	attached := int32(-1)
	shot := false
	for _, m := range traffic.metasOf(rocket.EntityID) {
		if m.item != nil {
			slot = m.item
		}
		if m.attached >= 0 {
			attached = m.attached
		}
		shot = shot || m.shotAngle
	}
	if slot == nil {
		t.Fatal("no metadata told the rocket's item")
	}
	if slot.Count != 2 || slot.ItemID != servertest.MustItem("minecraft:firework_rocket") {
		t.Errorf("the rocket's stack is %d of item %d, want the held two firework rockets", slot.Count, slot.ItemID)
	}
	if attached != -1 {
		t.Errorf("the rocket's metadata named entity %d as attached, want nobody", attached)
	}
	if shot {
		t.Error("the launched rocket was told as shot at an angle")
	}

	events := traffic.eventsOf(rocket.EntityID)
	if len(events) != 1 || events[0].Status != protocol.EntityStatusFireworkBurst {
		t.Fatalf("the rocket's entity events = %#v, want the burst's one of status seventeen", events)
	}
	if !traffic.removedOnce(rocket.EntityID) {
		t.Error("the rocket was not taken out of the world exactly once")
	}
	told := false
	for _, p := range traffic.positions {
		if p.Id == rocket.EntityID {
			told = true
		}
	}
	for _, p := range traffic.teleports {
		if p.Id == rocket.EntityID {
			told = true
		}
	}
	if !told {
		t.Error("the rocket's flight was never told to anyone")
	}

	if left := srv.InventorySlot("Launcher", 36); left.Count != 1 {
		t.Errorf("the hotbar holds %d rockets after the launch, want the one it left", left.Count)
	}
}

func TestAGlidingPlayerUsesARocketAttachedToThemselves(t *testing.T) {
	t.Parallel()
	srv, c, playerID := servertest.JoinAs(t, servertest.BowTestConfig(), "Glider")
	cowID := srv.SpawnMob("minecraft:cow", 2, 64, 0.5)
	srv.SetMobNoAI(cowID)

	srv.GiveSlot("Glider", 36, protocol.ItemStack{ItemID: servertest.MustItem("minecraft:elytra"), Count: 1})
	servertest.UseHeld(c, -90, 0)
	c.AwaitPlay(protocol.IDPlayContainerSlot)
	c.AwaitPlay(protocol.IDPlayContainerSlot)
	two := servertest.FireworkStack(0, 1)
	two.Count = 2
	srv.GiveSlot("Glider", 36, two)

	c.MoveToGrounded(0.5, 66, 0.5, -90, 10, false)
	servertest.HoldTicks(t, srv)
	servertest.StartFallFlying(c)
	servertest.UseHeld(c, -90, 10)

	traffic := readFireworkTraffic(c, srv, 60)
	gliding := false
	for _, pose := range traffic.posesOf(playerID) {
		if pose == protocol.PoseFallFlying {
			gliding = true
		}
	}
	if !gliding {
		t.Error("the player was never told into the fall flying pose")
	}

	rocket := traffic.fireworkOf()
	if rocket == nil {
		t.Fatal("no firework rocket came into the world for the gliding use")
	}
	if rocket.OwnerID != playerID {
		t.Errorf("the rocket's data field names entity %d, want the glider's %d", rocket.OwnerID, playerID)
	}
	if d := rocket.X - 0.5; d < -0.01 || d > 0.01 {
		t.Errorf("the rocket was born at x=%v, want the glider's own", rocket.X)
	}
	if d := rocket.Y - 66; d < -0.01 || d > 0.01 {
		t.Errorf("the rocket was born at y=%v, want the glider's own", rocket.Y)
	}
	if d := rocket.Z - 0.5; d < -0.01 || d > 0.01 {
		t.Errorf("the rocket was born at z=%v, want the glider's own", rocket.Z)
	}
	attached := int32(-1)
	itemCount := int32(0)
	for _, m := range traffic.metasOf(rocket.EntityID) {
		if m.attached >= 0 {
			attached = m.attached
		}
		if m.item != nil {
			itemCount = m.item.Count
		}
	}
	if attached != playerID {
		t.Errorf("the rocket's attachment names entity %d, want the glider's %d", attached, playerID)
	}
	if itemCount != 2 {
		t.Errorf("the rocket's item holds %d, want the used stack's two", itemCount)
	}

	events := traffic.eventsOf(rocket.EntityID)
	if len(events) != 1 || events[0].Status != protocol.EntityStatusFireworkBurst {
		t.Fatalf("the rocket's entity events = %#v, want the burst's one", events)
	}
	if !traffic.removedOnce(rocket.EntityID) {
		t.Error("the rocket was not taken out of the world exactly once")
	}
	lowest := -1.0
	for _, h := range traffic.healthPings {
		if lowest < 0 || h < lowest {
			lowest = h
		}
	}
	if lowest < 0 {
		t.Fatal("the glider's own health was never told")
	}
	if d := lowest - 13; d > 0.01 || d < -0.01 {
		t.Errorf("the glider's lowest health = %v, want the thirteen the seven burst left of twenty", lowest)
	}
	if h := srv.PlayerHealth("Glider"); h < 13 {
		t.Errorf("the glider's health = %v, want nothing below the burst's own thirteen", h)
	}
	if healths := traffic.healthsOf(cowID); len(healths) == 0 {
		t.Error("the cow's health was never told after the burst")
	} else {
		if last := healths[len(healths)-1]; last >= 10 {
			t.Errorf("the cow's latest health was told %v, want the falloff's share off it", last)
		}
	}
	fireworksType := registry.MustID("minecraft:damage_type", "minecraft:fireworks")
	for _, victim := range []struct {
		id  int32
		who string
	}{{playerID, "the glider"}, {cowID, "the cow"}} {
		hurt := false
		for _, ev := range traffic.damageEvents {
			if ev.Id == victim.id && ev.DamageType == fireworksType {
				hurt = true
			}
		}
		if !hurt {
			t.Errorf("no fireworks damage event named %s", victim.who)
		}
	}
	if left := srv.InventorySlot("Glider", 36); left.Count != 1 {
		t.Errorf("the hotbar holds %d rockets, want the one the use left", left.Count)
	}
}

func TestAStartedGlideSetsTheFallFlyingFlag(t *testing.T) {
	t.Parallel()
	srv, c, playerID := servertest.JoinAs(t, servertest.BowTestConfig(), "Glider")

	srv.GiveSlot("Glider", 36, protocol.ItemStack{ItemID: servertest.MustItem("minecraft:elytra"), Count: 1})
	servertest.UseHeld(c, -90, 0)
	c.AwaitPlay(protocol.IDPlayContainerSlot)
	c.AwaitPlay(protocol.IDPlayContainerSlot)

	c.MoveToGrounded(0.5, 66, 0.5, -90, 10, false)
	servertest.HoldTicks(t, srv)
	servertest.StartFallFlying(c)

	flags := uint8(0)
	seen := false
	c.ReadTicks(srv, 40, func(id int32, data []byte) bool {
		if id != protocol.IDPlayEntityMetadata {
			return false
		}
		m := servertest.ReadBurningMetadata(t, data)
		if m.EntityID == playerID {
			flags = m.Flags
			seen = true
		}
		return false
	})
	if !seen {
		t.Fatal("no metadata for the glider after the wings were asked to open")
	}
	if flags&protocol.EntityFlagFlying == 0 {
		t.Errorf("the glider's shared flags = %#02x, want the fall-flying bit %#02x", flags, protocol.EntityFlagFlying)
	}
}

func TestAGlideEndsWhenTheGliderBoardsABoat(t *testing.T) {
	t.Parallel()
	srv, c, playerID := servertest.JoinAs(t, servertest.BowTestConfig(), "Glider")

	srv.GiveSlot("Glider", 36, protocol.ItemStack{ItemID: servertest.MustItem("minecraft:elytra"), Count: 1})
	servertest.UseHeld(c, -90, 0)
	c.AwaitPlay(protocol.IDPlayContainerSlot)
	c.AwaitPlay(protocol.IDPlayContainerSlot)

	c.MoveToGrounded(0.5, 66, 0.5, -90, 10, false)
	servertest.HoldTicks(t, srv)
	servertest.StartFallFlying(c)

	isGliding := func(id int32, data []byte) bool {
		if id != protocol.IDPlayEntityMetadata {
			return false
		}
		m := servertest.ReadBurningMetadata(t, data)
		return m.EntityID == playerID && m.Flags&protocol.EntityFlagFlying != 0
	}
	if !c.ReadTicks(srv, 40, isGliding) {
		t.Fatal("the glide never started")
	}

	boat := srv.SpawnBoat(1.5, 64, 0.5, "minecraft:oak_boat")
	c.UseOn(boat)

	flags := uint8(0)
	seen := false
	c.ReadTicks(srv, 40, func(id int32, data []byte) bool {
		if id != protocol.IDPlayEntityMetadata {
			return false
		}
		m := servertest.ReadBurningMetadata(t, data)
		if m.EntityID == playerID {
			flags = m.Flags
			seen = true
		}
		return false
	})
	if got := srv.BoatPassengerIDs(boat); len(got) != 1 || got[0] != playerID {
		t.Fatalf("the boat holds %v, want the glider aboard", got)
	}
	if !seen {
		t.Fatal("no metadata for the glider after boarding")
	}
	if flags&protocol.EntityFlagFlying != 0 {
		t.Errorf("the seated glider's shared flags = %#02x, want the fall-flying bit cleared", flags)
	}
}

func TestAFireworkBurstBreaksAnArmorStandInReach(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.BowTestConfig(), "Glider", servertest.OpsListing(t, "Glider"))

	c.ChatCommand("summon minecraft:armor_stand 1.5 64 0.5")
	c.ExpectArmorStandSpawn()

	srv.GiveSlot("Glider", 36, protocol.ItemStack{ItemID: servertest.MustItem("minecraft:elytra"), Count: 1})
	servertest.UseHeld(c, -90, 0)
	c.AwaitPlay(protocol.IDPlayContainerSlot)
	c.AwaitPlay(protocol.IDPlayContainerSlot)
	srv.GiveSlot("Glider", 36, servertest.FireworkStack(0, 1))

	c.MoveToGrounded(0.5, 66, 0.5, -90, 10, false)
	servertest.HoldTicks(t, srv)
	servertest.StartFallFlying(c)
	servertest.UseHeld(c, -90, 10)

	traffic := readFireworkTraffic(c, srv, 60)
	if rocket := traffic.fireworkOf(); rocket == nil {
		t.Fatal("no firework rocket came into the world for the gliding use")
	}
	if n := srv.ArmorStandCount(); n != 0 {
		t.Errorf("%d armor stands remain after the burst, want the one in reach broken", n)
	}
}

func glidingElytraClient(t *testing.T, name string, setup ...func(*server.Server)) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := elytraClient(t, name, setup...)
	servertest.StartFallFlying(c)
	return srv, c
}

func heldGlidingElytraClient(t *testing.T, name string, setup ...func(*server.Server)) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := elytraClient(t, name, setup...)
	servertest.HoldTicks(t, srv)
	servertest.StartFallFlying(c)
	return srv, c
}

func elytraClient(t *testing.T, name string, setup ...func(*server.Server)) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c, _ := servertest.JoinAs(t, servertest.BowTestConfig(), name, setup...)
	srv.GiveSlot(name, 36, protocol.ItemStack{ItemID: servertest.MustItem("minecraft:elytra"), Count: 1})
	servertest.UseHeld(c, -90, 0)
	c.AwaitPlay(protocol.IDPlayContainerSlot)
	c.AwaitPlay(protocol.IDPlayContainerSlot)
	c.MoveToGrounded(0.5, 66, 0.5, -90, 10, false)
	return srv, c
}

func TestAGentleElytraLandingDoesNotDealFallDamage(t *testing.T) {
	t.Parallel()
	srv, c := heldGlidingElytraClient(t, "Glider")
	c.MoveToGrounded(0.5, 90, 0.5, -90, 10, false)
	c.Settle()
	for step := 1; step <= 80; step++ {
		x, y := 0.5+float64(step), 90-0.3*float64(step)
		c.MoveToGrounded(x, y, 0.5, -90, 10, false)
		c.Settle()
		servertest.RunTicks(t, srv, 1)
		if !srv.PlayerFallFlying("Glider") {
			t.Fatal("glide ended before landing")
		}
		if distance := srv.PlayerFallDistance("Glider"); distance > 1.3 {
			t.Fatalf("fall distance after step %d = %g, want <= 1.3", step, distance)
		}
	}
	c.MoveToGrounded(80.5, 65.7, 0.5, -90, 10, true)
	c.Settle()
	if health := srv.PlayerHealth("Glider"); health != 20 {
		t.Errorf("health after gentle landing = %g, want 20", health)
	}
}

func TestAGlidingElytraWearsOneEveryTwentyTicks(t *testing.T) {
	t.Parallel()
	srv, c := heldGlidingElytraClient(t, "Glider")
	since := srv.TicksRun()
	c.PumpTicksSince(srv, since, 10, func(int32, []byte) bool { return false })
	if d := srv.InventorySlot("Glider", 6).Damage; d != 0 {
		t.Errorf("elytra damage after 10 ticks of glide = %d, want 0", d)
	}
	c.PumpTicksSince(srv, since, 30, func(int32, []byte) bool { return false })
	if d := srv.InventorySlot("Glider", 6).Damage; d != 1 {
		t.Errorf("elytra damage after 30 ticks of glide = %d, want 1", d)
	}
}

func TestLevitationEndsAGlide(t *testing.T) {
	t.Parallel()
	srv, c := glidingElytraClient(t, "Glider")
	c.PumpTicks(srv, 2, func(int32, []byte) bool { return false })
	if !srv.PlayerFallFlying("Glider") {
		t.Fatal("the glide did not start")
	}
	srv.GiveEffect("Glider", "minecraft:levitation", 200, 0, false)
	c.PumpTicks(srv, 3, func(int32, []byte) bool { return false })
	if srv.PlayerFallFlying("Glider") {
		t.Error("the glide went on under Levitation")
	}
}

func TestACrossbowRocketKeepsTheChargedStackCount(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.BowTestConfig(), "Archer")
	crossbow := servertest.ItemStack(t, "minecraft:crossbow", 1)
	rocket := servertest.FireworkStack(0, 1)
	rocket.Count = 5
	crossbow.SetChargedProjectiles([]protocol.ItemStack{rocket})
	srv.GiveSlot("Archer", 36, crossbow)
	c.MoveToGrounded(0.5, 64, 0.5, -90, 0, false)
	servertest.HoldTicks(t, srv)
	servertest.UseHeld(c, -90, 0)

	traffic := readFireworkTraffic(c, srv, 0)
	fired := traffic.fireworkOf()
	if fired == nil {
		t.Fatal("no firework rocket came into the world for the crossbow shot")
	}
	count := int32(0)
	for _, m := range traffic.metasOf(fired.EntityID) {
		if m.item != nil {
			count = m.item.Count
		}
	}
	if count != 5 {
		t.Errorf("the rocket's item holds %d, want the charged stack's five", count)
	}
}
