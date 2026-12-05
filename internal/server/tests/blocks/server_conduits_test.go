package blocks

import (
	"encoding/binary"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

var conduitRing = [][3]int32{
	{-2, 0, -2}, {-2, 0, -1}, {-2, 0, 0}, {-2, 0, 1}, {-2, 0, 2},
	{2, 0, -2}, {2, 0, -1}, {2, 0, 0}, {2, 0, 1}, {2, 0, 2},
	{-1, 0, -2}, {0, 0, -2}, {1, 0, -2},
	{-1, 0, 2}, {0, 0, 2}, {1, 0, 2},
}

var conduitFullCage = [][3]int32{
	{-2, -2, 0}, {-2, -1, 0}, {-2, 0, -2}, {-2, 0, -1}, {-2, 0, 0}, {-2, 0, 1},
	{-2, 0, 2}, {-2, 1, 0}, {-2, 2, 0},
	{-1, -2, 0}, {-1, 0, -2}, {-1, 0, 2}, {-1, 2, 0},
	{0, -2, -2}, {0, -2, -1}, {0, -2, 0}, {0, -2, 1}, {0, -2, 2},
	{0, -1, -2}, {0, -1, 2}, {0, 0, -2}, {0, 0, 2}, {0, 1, -2}, {0, 1, 2},
	{0, 2, -2}, {0, 2, -1}, {0, 2, 0}, {0, 2, 1}, {0, 2, 2},
	{1, -2, 0}, {1, 0, -2}, {1, 0, 2}, {1, 2, 0},
	{2, -2, 0}, {2, -1, 0}, {2, 0, -2}, {2, 0, -1}, {2, 0, 0}, {2, 0, 1},
	{2, 0, 2}, {2, 1, 0}, {2, 2, 0},
}

func buildConduitCage(t *testing.T, srv *server.Server, dimension string, x, y, z int32, frame [][3]int32) {
	t.Helper()
	setBlock := func(x, y, z int32, state uint16) {
		t.Helper()
		var ok bool
		var at uint16
		if dimension == "" {
			ok = srv.SetBlock(x, y, z, state)
			at = srv.BlockAt(x, y, z)
		} else {
			ok = srv.SetBlockInDimension(dimension, x, y, z, state)
			at = srv.BlockInDimension(dimension, x, y, z)
		}
		if !ok && at != state {
			t.Fatal("the cage's chunk was not loaded")
		}
	}
	water, prismarine := servertest.BlockState(t, "minecraft:water"), servertest.BlockState(t, "minecraft:prismarine")
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			for dz := int32(-1); dz <= 1; dz++ {
				setBlock(x+dx, y+dy, z+dz, water)
			}
		}
	}
	for _, o := range frame {
		setBlock(x+o[0], y+o[1], z+o[2], prismarine)
	}
}

func placeConduit(t *testing.T, c *servertest.Client, srv *server.Server, dimension string, x, y, z int32) {
	t.Helper()
	c.SetCreativeSlot(player.HotbarSlot, servertest.ItemStack(t, "minecraft:conduit", 1))
	c.PlaceBlock(x, y, z, protocol.FaceTop)
	c.Settle()
	state := srv.BlockAt(x, y, z)
	if dimension != "" {
		state = srv.BlockInDimension(dimension, x, y, z)
	}
	name, raw, ok := registry.BlockStateName(state)
	if !ok || name != "minecraft:conduit" || registry.ParseStateProps(raw)["waterlogged"] != "true" {
		t.Fatalf("the conduit stands as %s at (%d, %d, %d), want waterlogged", name, x, y, z)
	}
	var kind world.BlockEntityKind
	if dimension == "" {
		kind, ok = srv.BlockEntityKindAt(x, y, z)
	} else {
		kind, ok = srv.BlockEntityKindInDimension(dimension, x, y, z)
	}
	if !ok || kind != world.KindConduit {
		t.Fatalf("the placed conduit's block entity = %q/%v, want a minecraft:conduit", kind, ok)
	}
}

func driveConduitTicks(t *testing.T, srv *server.Server) func(int) {
	t.Helper()
	srv.StopTick()
	return func(n int) {
		t.Helper()
		for range n {
			age, _ := srv.Time()
			srv.SetWorldAge(age + 1)
			srv.TickBlockEntities()
			srv.TickSurvival()
			srv.TickMobs(1)
		}
	}
}

func phaseConduitAge(t *testing.T, srv *server.Server) {
	t.Helper()
	age, _ := srv.Time()
	srv.SetWorldAge(age - age%40)
}

type conduitTell struct {
	state, strikes        int                    // the state-change and attack sounds heard
	ambient, shortAmbient int                    // the 80-tick pulse and its short partner
	effects               []servertest.MobEffect // the Update Mob Effects
	removes, datas        int                    // effect removals; the conduit's block entity data
	damage                []int32                // the damage types of the victim's damage events
	healths               []float32              // the victim's health metadata
	targets               []uuid.UUID            // the Target the block entity data named
}

type conduitTellRecorder struct {
	t                               *testing.T
	tell                            *conduitTell
	stateSound, attackSound         int32 // zero sounds collect none
	ambientSound, shortAmbientSound int32
	victim                          int32 // zero victims collect all
}

func (r conduitTellRecorder) record(id int32, data []byte) {
	r.t.Helper()
	switch id {
	case protocol.IDPlaySoundEffect:
		s := servertest.SoundSee{}
		s.ReadSoundSee(r.t, data)
		if r.stateSound != 0 && s.Sound == r.stateSound {
			r.tell.state++
		}
		if r.attackSound != 0 && s.Sound == r.attackSound {
			r.tell.strikes++
			if s.Category != protocol.SoundCategoryBlock || s.Volume != 1 || s.Pitch != 1 {
				r.t.Errorf("the strike's sound: category=%d volume=%v pitch=%v, want the blocks at full",
					s.Category, s.Volume, s.Pitch)
			}
		}
		if r.ambientSound != 0 && s.Sound == r.ambientSound {
			r.tell.ambient++
		}
		if r.shortAmbientSound != 0 && s.Sound == r.shortAmbientSound {
			r.tell.shortAmbient++
		}
	case protocol.IDPlayUpdateMobEffect:
		reader := protocol.NewReader(data)
		r.tell.effects = append(r.tell.effects, servertest.MobEffect{Entity: reader.ReadVarInt(), Effect: reader.ReadVarInt(),
			Amplifier: reader.ReadVarInt(), Duration: reader.ReadVarInt(), Flags: reader.ReadU8()})
		if err := reader.Err(); err != nil {
			r.t.Fatalf("update mob effect: %v", err)
		}
	case protocol.IDPlayRemoveMobEffect:
		r.tell.removes++
	case protocol.IDPlayBlockEntityData:
		reader := protocol.NewReader(data)
		reader.ReadPosition()
		if reader.ReadVarInt() != world.BlockEntityTypeID("minecraft:conduit") {
			return
		}
		r.tell.datas++
		tag, _, err := nbt.DecodeNetwork(reader.Rest())
		if err != nil {
			r.t.Fatalf("conduit block entity data: %v", err)
		}
		if compound, ok := tag.(nbt.Compound); ok {
			if ids, ok := nbt.Get[nbt.IntArray](compound, "Target"); ok && len(ids) == 4 {
				r.tell.targets = append(r.tell.targets, intArrayUUID(ids))
			}
		}
	case protocol.IDPlayDamageEvent:
		if r.victim == 0 {
			return
		}
		reader := protocol.NewReader(data)
		victim, damageType := reader.ReadVarInt(), reader.ReadVarInt()
		if err := reader.Err(); err != nil {
			r.t.Fatalf("damage event: %v", err)
		}
		if victim == r.victim {
			r.tell.damage = append(r.tell.damage, damageType)
		}
	case protocol.IDPlayEntityMetadata:
		if r.victim == 0 {
			return
		}
		reader := protocol.NewReader(data)
		if reader.ReadVarInt() != r.victim {
			return
		}
		if index := reader.ReadU8(); index == protocol.MetadataIndexLivingHealth &&
			reader.ReadVarInt() == protocol.MetadataFloat {
			r.tell.healths = append(r.tell.healths, reader.ReadF32())
		}
	}
}

func collectConduitTells(t *testing.T, clients []*servertest.Client, stateSound, attackSound, victim int32) []*conduitTell {
	t.Helper()
	tells := make([]*conduitTell, len(clients))
	for i, c := range clients {
		tell := &conduitTell{}
		tells[i] = tell
		c.SettleAndCollect(conduitTellRecorder{t: t, tell: tell, stateSound: stateSound,
			attackSound: attackSound, victim: victim}.record)
	}
	return tells
}

func conduitTarget(t *testing.T, srv *server.Server, x, y, z int32) uuid.UUID {
	t.Helper()
	tag, ok := srv.BlockEntityTagAt(x, y, z)
	if !ok {
		t.Fatalf("the conduit's block entity at (%d, %d, %d) is gone", x, y, z)
	}
	ids, has := nbt.Get[nbt.IntArray](tag, "Target")
	if !has || len(ids) != 4 {
		return uuid.Nil
	}
	return intArrayUUID(ids)
}

func intArrayUUID(ids nbt.IntArray) uuid.UUID {
	var id uuid.UUID
	for i, v := range ids[:4] {
		binary.BigEndian.PutUint32(id[i*4:], uint32(v))
	}
	return id
}

func TestAConduitsRingInWaterPowersTheNearbySwimmer(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	tick := driveConduitTicks(t, srv)
	activate := servertest.ConduitSoundID(t, "minecraft:block.conduit.activate")
	deactivate := servertest.ConduitSoundID(t, "minecraft:block.conduit.deactivate")

	swimmer := connect()
	swimmerID := swimmer.JoinAs("Swimmer")
	actor := connect()
	actor.JoinAs("Actor")

	const cx, cy, cz = 5, 64, 0
	buildConduitCage(t, srv, "", cx, cy, cz, conduitRing)
	water := servertest.BlockState(t, "minecraft:water")
	if !srv.SetBlock(10, 64, -1, water) || !srv.SetBlock(10, 65, -1, water) {
		t.Fatal("the swimmer's chunk was not loaded")
	}
	actor.MoveToGround(cx+0.5, 64, cz+3.5, true)
	placeConduit(t, actor, srv, "", cx, cy, cz)
	actor.MoveToGround(0.5, 64, 0.5, true)
	swimmer.MoveToGround(10.5, 64, -0.5, true)
	swimmer.Settle()

	phaseConduitAge(t, srv)
	var before conduitTell
	for range 39 {
		tick(1)
		for _, c := range []*servertest.Client{swimmer, actor} {
			c.SettleAndCollect(conduitTellRecorder{t: t, tell: &before, stateSound: activate}.record)
		}
	}
	if before.state != 0 || before.strikes != 0 || len(before.effects) != 0 || before.removes != 0 {
		t.Fatalf("the conduit spoke before the refresh tick: %+v", before)
	}

	tick(1)
	tells := collectConduitTells(t, []*servertest.Client{swimmer, actor}, activate, 0, 0)
	for i, tell := range tells {
		if tell.removes != 0 || tell.strikes != 0 {
			t.Errorf("client %d heard %d strikes and %d removals, want none", i, tell.strikes, tell.removes)
		}
	}
	if tells[0].state != 1 || tells[1].state != 1 {
		t.Errorf("the refresh's activation sound reached %d and %d of the two, want one each",
			tells[0].state, tells[1].state)
	}
	if len(tells[1].effects) != 0 {
		t.Errorf("the dry actor was sent %d effects, want none", len(tells[1].effects))
	}
	if len(tells[0].effects) != 1 {
		t.Fatalf("the swimmer was sent %d effects, want one", len(tells[0].effects))
	}
	got := tells[0].effects[0]
	want := servertest.MobEffect{
		Entity:    swimmerID,
		Effect:    registry.MustMobEffect("minecraft:conduit_power"),
		Amplifier: 0,
		Duration:  260,
		Flags:     0x01 | 0x02 | 0x04 | 0x08,
	}
	if got != want {
		t.Errorf("the swimmer's effect = %+v, want %+v", got, want)
	}

	srv.SetBlock(cx-2, cy, cz, 0)
	tick(40)
	tells = collectConduitTells(t, []*servertest.Client{swimmer, actor}, deactivate, 0, 0)
	for i, tell := range tells {
		if tell.state != 1 || tell.removes != 0 || len(tell.effects) != 0 {
			t.Errorf("client %d heard %d state sounds, %d effects and %d removals over the deactivation, want one sound alone",
				i, tell.state, len(tell.effects), tell.removes)
		}
	}
}

func TestConduitUsesLoadedFrameTag(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackTags(nil) })
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	servertest.WritePackFile(t, cfg, "gold-frame", "minecraft/tags/block/conduit_effect_block.json",
		`{"replace":true,"values":["minecraft:gold_block"]}`)
	srv, actor := servertest.Join(t, cfg, "Builder")
	tick := driveConduitTicks(t, srv)

	const cx, cy, cz = 5, 64, 0
	buildConduitCage(t, srv, "", cx, cy, cz, nil)
	actor.MoveToGround(cx+0.5, cy, cz+3.5, true)
	placeConduit(t, actor, srv, "", cx, cy, cz)

	for _, frame := range []struct {
		block, swimmer string
		wantPower      bool
	}{
		{"minecraft:gold_block", "GoldSwimmer", true},
		{"minecraft:prismarine", "PrismarineSwim", false},
	} {
		state := servertest.BlockState(t, frame.block)
		for _, o := range conduitRing {
			if !srv.SetBlock(cx+o[0], cy+o[1], cz+o[2], state) {
				t.Fatalf("could not place %s at frame offset %v", frame.block, o)
			}
		}

		swimmer := servertest.DialServer(t, srv)
		swimmerID := swimmer.JoinAs(frame.swimmer)
		swimmer.MoveToGround(cx+1.5, cy, cz+0.5, true)
		swimmer.Settle()

		phaseConduitAge(t, srv)
		tick(40)
		tell := collectConduitTells(t, []*servertest.Client{swimmer}, 0, 0, 0)[0]
		hasPower := slices.ContainsFunc(tell.effects, func(e servertest.MobEffect) bool {
			return e.Entity == swimmerID && e.Effect == registry.MustMobEffect("minecraft:conduit_power")
		})
		if hasPower != frame.wantPower {
			t.Errorf("first refresh with a %s ring gave the swimmer Conduit Power = %v, want %v",
				frame.block, hasPower, frame.wantPower)
		}
	}
}

func TestAConduitSkipsASpectatorInReach(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig(), servertest.OpsListing(t, "Ghost"))
	tick := driveConduitTicks(t, srv)

	ghost := connect()
	ghost.JoinAs("Ghost")
	swimmer := connect()
	swimmer.JoinAs("Swimmer")
	actor := connect()
	actor.JoinAs("Actor")

	const cx, cy, cz = 5, 64, 0
	buildConduitCage(t, srv, "", cx, cy, cz, conduitRing)
	water := servertest.BlockState(t, "minecraft:water")
	if !srv.SetBlock(10, 64, -1, water) || !srv.SetBlock(10, 65, -1, water) {
		t.Fatal("the swimmers' chunk was not loaded")
	}
	actor.MoveToGround(cx+0.5, 64, cz+3.5, true)
	placeConduit(t, actor, srv, "", cx, cy, cz)
	actor.MoveToGround(0.5, 64, 0.5, true)
	swimmer.MoveToGround(10.5, 64, -0.5, true)
	ghost.MoveToGround(10.5, 64, -0.5, true)
	ghost.ChatCommand("gamemode spectator")
	servertest.WaitFor(t, srv, 100, func() bool {
		return srv.PlayerGameMode("Ghost") == protocol.GameModeSpectator
	})
	ghost.Settle()
	swimmer.Settle()

	phaseConduitAge(t, srv)
	tick(40)
	tells := collectConduitTells(t, []*servertest.Client{swimmer, ghost}, 0, 0, 0)
	if len(tells[0].effects) != 1 {
		t.Errorf("the survival swimmer was sent %d effects, want one", len(tells[0].effects))
	}
	if len(tells[1].effects) != 0 {
		t.Errorf("the spectator was sent %d effects, want none", len(tells[1].effects))
	}
}

func buildConduitPool(t *testing.T, srv *server.Server) {
	t.Helper()
	stone, water := servertest.BlockState(t, "minecraft:stone"), servertest.BlockState(t, "minecraft:water")
	for x := int32(10); x <= 11; x++ {
		for z := int32(4); z <= 5; z++ {
			if !srv.SetBlock(x, 63, z, water) || !srv.SetBlock(x, 64, z, water) {
				t.Fatal("the pool's chunk was not loaded")
			}
		}
	}
	for x := int32(9); x <= 12; x++ {
		for z := int32(3); z <= 6; z++ {
			if x >= 10 && x <= 11 && z >= 4 && z <= 5 {
				continue
			}
			if !srv.SetBlock(x, 64, z, stone) || !srv.SetBlock(x, 65, z, stone) {
				t.Fatal("the pool wall's chunk was not loaded")
			}
		}
	}
}

func TestACompleteConduitCageStrikesTheWaterborneZombie(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	tick := driveConduitTicks(t, srv)
	activate := servertest.ConduitSoundID(t, "minecraft:block.conduit.activate")
	attack := servertest.ConduitSoundID(t, "minecraft:block.conduit.attack.target")
	magic := registry.MustID("minecraft:damage_type", "minecraft:magic")

	c := connect()
	c.JoinAs("Actor")

	cage := conduitFullCage
	if len(cage) != 42 {
		t.Fatalf("the cage is built of %d cells, want 42", len(cage))
	}
	const cx, cy, cz = 5, 64, 0
	buildConduitCage(t, srv, "", cx, cy, cz, cage)

	buildConduitPool(t, srv)
	zombie := srv.SpawnMob("minecraft:zombie", 10.5, 63, 4.5)
	if zombie == 0 {
		t.Fatal("the zombie never spawned")
	}
	zombieUUID, ok := srv.MobUUID(zombie)
	if !ok {
		t.Fatal("the zombie walks under no UUID")
	}

	c.MoveToGround(cx+0.5, 64, cz+3.5, true)
	placeConduit(t, c, srv, "", cx, cy, cz)
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()

	phaseConduitAge(t, srv)
	var before conduitTell
	for range 39 {
		tick(1)
		c.SettleAndCollect(conduitTellRecorder{t: t, tell: &before, stateSound: activate,
			attackSound: attack, victim: zombie}.record)
	}
	if before.state != 0 || before.strikes != 0 || len(before.damage) != 0 || before.datas != 0 {
		t.Fatalf("the conduit spoke before the refresh tick: %+v", before)
	}

	tick(1)
	tells := collectConduitTells(t, []*servertest.Client{c}, activate, attack, zombie)
	tell := tells[0]
	if tell.state != 1 {
		t.Errorf("the refresh's activation sound: %d heard, want 1", tell.state)
	}
	if tell.strikes != 1 {
		t.Errorf("the first refresh struck %d times, want 1", tell.strikes)
	}
	if len(tell.damage) != 1 || tell.damage[0] != magic {
		t.Errorf("the first refresh's damage events = %v (magic is %d), want one magic", tell.damage, magic)
	}
	if len(tell.healths) != 1 || tell.healths[0] != 16 {
		t.Errorf("the zombie's health after the first strike, from metadata %v, want [16]", tell.healths)
	}
	if tell.datas != 1 {
		t.Errorf("the beam's target was told to the clients %d times, want 1", tell.datas)
	}
	if len(tell.targets) != 1 || tell.targets[0] != uuid.MustParse(zombieUUID) {
		t.Errorf("the block entity data named target %v, want the zombie's %v", tell.targets, zombieUUID)
	}
	if target := conduitTarget(t, srv, cx, cy, cz); target != uuid.MustParse(zombieUUID) {
		t.Errorf("the conduit's block entity Target = %v, want the zombie's %v", target, zombieUUID)
	}

	tick(40)
	tells = collectConduitTells(t, []*servertest.Client{c}, activate, attack, zombie)
	if tell = tells[0]; tell.strikes != 1 || len(tell.damage) != 1 || len(tell.healths) != 1 || tell.healths[0] != 12 {
		t.Errorf("the second refresh: %d strikes, damage %v, health %v, want one strike leaving 12",
			tell.strikes, tell.damage, tell.healths)
	}
	if tell.datas != 0 {
		t.Errorf("the kept target was told again: %d block entity updates, want 0", tell.datas)
	}

	srv.SetBlock(cx-2, cy, cz, 0)
	tick(40)
	tells = collectConduitTells(t, []*servertest.Client{c}, activate, attack, zombie)
	if tell = tells[0]; tell.strikes != 0 || len(tell.damage) != 0 {
		t.Errorf("the frame's missing cell still struck: %d attack sounds, damage %v", tell.strikes, tell.damage)
	}
	if tell.datas != 1 {
		t.Errorf("the ended hunt told %d beam updates, want 1 (the target cleared)", tell.datas)
	}
	if target := conduitTarget(t, srv, cx, cy, cz); target != uuid.Nil {
		t.Errorf("the cleared hunt still names a target: %v", target)
	}
}

func walledPool(t *testing.T, srv *server.Server, x, z int32) {
	t.Helper()
	stone, water := servertest.BlockState(t, "minecraft:stone"), servertest.BlockState(t, "minecraft:water")
	for px := x; px <= x+1; px++ {
		for pz := z; pz <= z+1; pz++ {
			if !srv.SetBlock(px, 63, pz, water) || !srv.SetBlock(px, 64, pz, water) {
				t.Fatal("the pool's chunk was not loaded")
			}
		}
	}
	for px := x - 1; px <= x+2; px++ {
		for pz := z - 1; pz <= z+2; pz++ {
			if px >= x && px <= x+1 && pz >= z && pz <= z+1 {
				continue
			}
			if !srv.SetBlock(px, 64, pz, stone) || !srv.SetBlock(px, 65, pz, stone) {
				t.Fatal("the pool wall's chunk was not loaded")
			}
		}
	}
}
