package mobs

import (
	"github.com/golem-mc/golem/internal/server/servertest"

	"math"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	server "github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	midnight = 18000
	noon     = 6000
)

const spawnPasses = 400

func zombieTests(t *testing.T, cfg *config.Config, setup ...func(*server.Server)) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := servertest.Join(t, cfg, "Watcher", setup...)
	servertest.AwaitChunksSettled(t, srv)
	srv.StopTick()
	return srv, c
}

func TestMonstersDoNotSpawnOutsideTheWorldBorder(t *testing.T) {
	t.Parallel()
	srv, _ := zombieTests(t, servertest.SpawningTestConfig())
	srv.SetOverworldBorder(0.5, 0.5, 96)
	srv.SetDayTime(midnight)

	for seed := int64(1); seed <= spawnPasses; seed++ {
		srv.SpawnPass(seed)
	}
	mobs := srv.Mobs()
	if len(mobs) == 0 {
		t.Fatal("no monster spawned inside the border")
	}
	for _, m := range mobs {
		if m.Vehicle != 0 {
			continue
		}
		if m.X < -32 || m.X >= 48 || m.Z < -32 || m.Z >= 48 {
			t.Errorf("%s spawned at (%.1f, %.1f), outside the chunks wholly inside the border", m.Kind, m.X, m.Z)
		}
	}
}

func TestSpawnPassesStandMobsOnTheSurface(t *testing.T) {
	t.Parallel()
	const px, pz = 0.5, 0.5
	distSq := func(m server.TestMob) float64 {
		dx, dz := m.X-px, m.Z-pz
		return dx*dx + dz*dz
	}
	tests := []struct {
		name      string
		start     func(t *testing.T) *server.Server
		pass      func(srv *server.Server, seed int64)
		passes    int64
		spawnable []string
		check     func(t *testing.T, srv *server.Server, m server.TestMob)
	}{
		{
			"creatures on grass",
			func(t *testing.T) *server.Server { srv, _ := creatureTest(t); return srv },
			(*server.Server).SpawnCreaturePass,
			creaturePasses,
			[]string{"minecraft:cow", "minecraft:pig", "minecraft:sheep", "minecraft:chicken", "minecraft:horse", "minecraft:donkey"},
			func(t *testing.T, srv *server.Server, m server.TestMob) {
				if m.Y != 64 {
					t.Errorf("a %s stands at y=%v, want the flat surface's 64", m.Kind, m.Y)
				}
				if d := distSq(m); d <= 576 {
					t.Errorf("a %s stands %.2f blocks from the player, inside the 24 the spawn rule keeps clear", m.Kind, math.Sqrt(d))
				}
				if name := srv.BlockNameAt(int32(math.Floor(m.X)), 63, int32(math.Floor(m.Z))); name != "minecraft:grass_block" {
					t.Errorf("a %s stands on %s, want the grass block the animal rule asks for", m.Kind, name)
				}
			},
		},
		{
			"zombies at night",
			func(t *testing.T) *server.Server {
				srv, _ := zombieTests(t, servertest.SpawningTestConfig())
				srv.SetDayTime(midnight)
				return srv
			},
			(*server.Server).SpawnPass,
			spawnPasses,
			[]string{
				"minecraft:zombie", "minecraft:spider", "minecraft:creeper", "minecraft:skeleton", "minecraft:enderman",
				"minecraft:zombie_villager", "minecraft:witch", "minecraft:zombie_horse", "minecraft:chicken",
			},
			func(t *testing.T, srv *server.Server, m server.TestMob) {
				if m.Vehicle != 0 {
					return
				}
				if m.Y != 64 {
					t.Errorf("a zombie stands at y=%v, want the flat surface's 64", m.Y)
				}
				d := distSq(m)
				if d <= 576 {
					t.Errorf("a zombie stands %.2f blocks from the player, inside the 24 the spawn rule keeps clear", math.Sqrt(d))
				}
				if d > 128*128 {
					t.Errorf("a zombie stands %.2f blocks from the player, outside the 128 a spawn may be at", math.Sqrt(d))
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := tt.start(t)
			for seed := int64(1); seed <= tt.passes; seed++ {
				tt.pass(srv, seed)
			}
			mobs := srv.Mobs()
			if len(mobs) == 0 {
				t.Fatal("no mob spawned in the passes")
			}
			for _, m := range mobs {
				if !slices.Contains(tt.spawnable, m.Kind) {
					t.Errorf("a pass grew a %s, want one of the mobs the server simulates", m.Kind)
				}
				tt.check(t, srv, m)
			}
		})
	}
}

func TestSpawnPassReachesSimulationDistance(t *testing.T) {
	t.Parallel()
	cfg := servertest.SpawningTestConfig()
	srv, _ := zombieTests(t, cfg, servertest.FullSimulationDistance)
	srv.SetDayTime(midnight)

	servertest.WaitFor(t, srv, 600, func() bool { return srv.LoadedChunks() == 441 })
	srv.SetDayTime(midnight)

	for seed := int64(1); seed <= spawnPasses; seed++ {
		srv.SpawnPass(seed)
	}
	pp := srv.PlayerPosition("Watcher")
	centre := world.ChunkPos{X: world.ChunkOf(pp.X), Z: world.ChunkOf(pp.Z)}
	beyond := 0
	for _, m := range srv.Mobs() {
		if !world.InSendView(world.ChunkPos{X: world.ChunkOf(m.X), Z: world.ChunkOf(m.Z)}, centre, 4) {
			beyond++
		}
	}
	if beyond == 0 {
		t.Fatal("no monster stands beyond the send view of the four chunks the client asked for, want the passes to reach the simulation distance")
	}
}

func TestSpawnPassStaysInsideTheSimulationDistance(t *testing.T) {
	t.Parallel()
	cfg := servertest.SpawningTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = 4, 4
	srv, _ := zombieTests(t, cfg)
	srv.SetDayTime(midnight)

	for seed := int64(1); seed <= spawnPasses; seed++ {
		srv.SpawnPass(seed)
	}
	pp := srv.PlayerPosition("Watcher")
	cx0, cz0 := world.ChunkOf(pp.X), world.ChunkOf(pp.Z)
	mobs := srv.Mobs()
	if len(mobs) == 0 {
		t.Fatal("no monster spawned")
	}
	for _, m := range mobs {
		if dx, dz := world.ChunkOf(m.X)-cx0, world.ChunkOf(m.Z)-cz0; max(world.Abs32(dx), world.Abs32(dz)) > 4 {
			t.Errorf("%s spawned in chunk offset (%d, %d), outside the simulation distance of 4", m.Kind, dx, dz)
		}
	}
}

func TestZombiesDoNotSpawnInDaylight(t *testing.T) {
	t.Parallel()
	srv, _ := zombieTests(t, servertest.SpawningTestConfig())
	srv.SetDayTime(noon)

	for seed := int64(1); seed <= spawnPasses; seed++ {
		srv.SpawnPass(seed)
	}
	if mobs := srv.Mobs(); len(mobs) != 0 {
		t.Errorf("%d monsters spawned at noon, want none", len(mobs))
	}
}

func TestZombiesDoNotSpawnOnPeaceful(t *testing.T) {
	t.Parallel()
	srv, _ := zombieTests(t, servertest.SpawningTestConfig())
	srv.SetDifficulty(0)
	srv.SetDayTime(midnight)

	for seed := int64(1); seed <= spawnPasses; seed++ {
		srv.SpawnPass(seed)
	}
	if mobs := srv.Mobs(); len(mobs) != 0 {
		t.Errorf("%d monsters spawned on peaceful, want none", len(mobs))
	}
}

func TestZombiesSpawnOnlyInDarkness(t *testing.T) {
	t.Parallel()
	srv, _ := zombieTests(t, servertest.SpawningTestConfig())
	srv.SetDayTime(midnight)

	glowstone, ok := registry.FindState("minecraft:glowstone", nil)
	if !ok {
		t.Fatal("the block registry has no glowstone")
	}
	if !srv.SetBlock(32, 64, 0, glowstone) {
		t.Fatal("the glowstone's chunk was not loaded")
	}
	srv.RelightAt(32, 0)

	for seed := int64(1); seed <= spawnPasses; seed++ {
		srv.SpawnPass(seed)
	}
	mobs := srv.Mobs()
	if len(mobs) == 0 {
		t.Fatal("no monster spawned beside a lit patch, want the dark rest of the field to grow some")
	}
	for _, m := range mobs {
		if light := srv.BlockLightAt(int32(math.Floor(m.X)), int32(math.Floor(m.Y)), int32(math.Floor(m.Z))); light != 0 {
			t.Errorf("a zombie spawned in block light %d, want only the unlit cells", light)
		}
	}
}

func TestMonsterSpawnCapStopsSpawning(t *testing.T) {
	t.Parallel()
	srv, _ := zombieTests(t, servertest.SpawningTestConfig())
	srv.SetDayTime(midnight)

	for seed := int64(1); seed <= 2000; seed++ {
		srv.SpawnPass(seed)
	}
	monsters, riders := 0, 0
	for _, m := range srv.Mobs() {
		if entity.MonsterKind(entity.MobTypeOf(m.Kind)) {
			monsters++
			if m.Vehicle != 0 {
				riders++
			}
		}
	}
	if monsters < 70 || monsters-riders > 73 {
		t.Fatalf("the world holds %d monsters (%d riders) after two thousand passes, want the cap's seventy and the last pack's overspill", monsters, riders)
	}
	got := srv.MobCount()
	for seed := int64(2001); seed <= 2100; seed++ {
		srv.SpawnPass(seed)
	}
	if still := srv.MobCount(); still != got {
		t.Errorf("the world holds %d monsters after the cap was reached, want it held at %d", still, got)
	}
}

func TestSummonSpawnsZombieWithFeedback(t *testing.T) {
	t.Parallel()
	cfg := servertest.SpawningTestConfig()
	srv, c := servertest.Join(t, cfg, "Op", servertest.WriteOpsFile(t, servertest.OpRecord{
		UUID:  protocol.OfflineUUID("Op").String(),
		Name:  "Op",
		Level: 4,
	}))

	c.ChatCommand("summon minecraft:zombie ~ ~ ~3")

	servertest.AwaitSummonFeedback(t, c, "minecraft:zombie", "entity.minecraft.zombie")

	data := c.ExpectPlay(protocol.IDPlaySpawnEntity)
	r := protocol.NewReader(data)
	r.ReadVarInt() // the entity ID, which is the server's own to hand out
	r.ReadUUID()   // the mob's own identity, a fresh one like every spawn's
	if got := r.ReadVarInt(); got != protocol.EntityTypeZombie {
		t.Errorf("spawn entity type = %d, want %d", got, protocol.EntityTypeZombie)
	}
	x, y, z := r.ReadF64(), r.ReadF64(), r.ReadF64()
	if x != 0.5 || y != 64 || z != 3.5 {
		t.Errorf("spawn entity position = (%v, %v, %v), want (0.5, 64, 3.5)", x, y, z)
	}

	mobs := srv.Mobs()
	if len(mobs) != 1 {
		t.Fatalf("%d mobs stand in the world after the summon, want the one", len(mobs))
	}
	if mobs[0].Kind != "minecraft:zombie" {
		t.Errorf("the summon stood up a %s, want a zombie", mobs[0].Kind)
	}

	c.Disconnect()
}

func TestSummonReadsNBTAndSpawns(t *testing.T) {
	t.Parallel()
	cfg := servertest.SpawningTestConfig()
	_, c := servertest.Join(t, cfg, "Op", servertest.WriteOpsFile(t, servertest.OpRecord{
		UUID:  protocol.OfflineUUID("Op").String(),
		Name:  "Op",
		Level: 4,
	}))

	c.ChatCommand(`summon minecraft:zombie ~ ~ ~3 {NoAI:1b}`)

	servertest.AwaitSummonFeedback(t, c, "minecraft:zombie", "entity.minecraft.zombie")
	c.ExpectPlay(protocol.IDPlaySpawnEntity)

	c.Disconnect()
}

func TestSummonedItemsAreNamedByTheirStack(t *testing.T) {
	t.Parallel()
	cfg := servertest.SpawningTestConfig()
	_, c := servertest.Join(t, cfg, "Op", servertest.WriteOpsFile(t, servertest.OpRecord{
		UUID:  protocol.OfflineUUID("Op").String(),
		Name:  "Op",
		Level: 4,
	}))

	c.ChatCommand(`summon minecraft:item ~ ~ ~3 {Item:{id:"minecraft:dirt",count:2}}`)
	servertest.AwaitSummonFeedback(t, c, "minecraft:item", "block.minecraft.dirt")
	c.ChatCommand(`summon minecraft:item ~ ~ ~3 {Item:{id:"minecraft:diamond",count:1}}`)
	servertest.AwaitSummonFeedback(t, c, "minecraft:item", "item.minecraft.diamond")
	c.ChatCommand(`summon minecraft:item ~ ~ ~3`)
	servertest.AwaitSummonFeedback(t, c, "minecraft:item", "block.minecraft.air")

	c.Disconnect()
}

func TestSummonRefusedToNonOps(t *testing.T) {
	t.Parallel()
	cfg := servertest.SpawningTestConfig()
	srv, c := servertest.Dial(t, cfg, servertest.WriteOpsFile(t, servertest.OpRecord{}))
	c.Login("Nobody")
	c.Configure()

	var nodes []servertest.TestCommandNode
	sawCommands := false
	for packetID, data := range c.Stream() {
		switch packetID {
		case protocol.IDPlayCommands:
			nodes = servertest.DecodeCommands(t, data)
			sawCommands = true
		case protocol.IDPlayChunkBatchFinished:
			t.Fatal("chunk batch finished before commands packet was sent")
		}
		if sawCommands {
			break
		}
	}
	if !sawCommands {
		t.Fatal("read join packet: nothing came")
	}
	for _, node := range nodes {
		if node.Typ == 1 && node.Name == "summon" {
			t.Error("the command tree a non-operator was sent carries a summon node")
		}
	}
	c.EnterWorld("Nobody")

	c.ChatCommand("summon minecraft:zombie")
	c.ExpectCommandError(
		servertest.CommandErrorMessageForTest("command.unknown.command"),
		servertest.CommandErrorContextForTest("summon minecraft:zombie", 0),
	)
	if got := srv.MobCount(); got != 0 {
		t.Errorf("%d mobs stand in the world after a refused summon, want none", got)
	}

	c.Disconnect()
}

const creaturePasses = 400

func creatureTest(t *testing.T) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := zombieTests(t, servertest.SpawningTestConfig())
	srv.SetDayTime(noon)
	servertest.AwaitChunksSettled(t, srv)
	layGrass(t, srv, -79, 79, -79, 79)
	return srv, c
}

func layGrass(t *testing.T, srv *server.Server, x0, x1, z0, z1 int32) {
	t.Helper()
	grass, ok := registry.FindState("minecraft:grass_block", nil)
	if !ok {
		t.Fatal("the block registry has no grass block")
	}
	for x := x0; x <= x1; x++ {
		for z := z0; z <= z1; z++ {
			srv.SetBlock(x, 63, z, grass)
		}
	}
}

func TestCreaturesSpawnOnlyOnGrass(t *testing.T) {
	t.Parallel()
	srv, _ := creatureTest(t)

	stone, ok := registry.FindState("minecraft:stone", nil)
	if !ok {
		t.Fatal("the block registry has no stone")
	}
	for x := int32(40); x <= 79; x++ {
		for z := int32(-30); z <= 30; z++ {
			srv.SetBlock(x, 63, z, stone)
		}
	}

	for seed := int64(1); seed <= creaturePasses; seed++ {
		srv.SpawnCreaturePass(seed)
	}
	mobs := srv.Mobs()
	if len(mobs) == 0 {
		t.Fatal("no creature spawned beside the stone floor, want the grass rest of the field to grow some")
	}
	for _, m := range mobs {
		if name := srv.BlockNameAt(int32(math.Floor(m.X)), 63, int32(math.Floor(m.Z))); name != "minecraft:grass_block" {
			t.Errorf("a %s stands on %s, want only the grass the stone left", m.Kind, name)
		}
	}
}

func TestCreatureSpawnCapStopsSpawning(t *testing.T) {
	t.Parallel()
	srv, _ := creatureTest(t)

	for seed := int64(1); seed <= 2000; seed++ {
		srv.SpawnCreaturePass(seed)
	}
	got := srv.MobCount()
	if got < 10 || got > 13 {
		t.Fatalf("the world holds %d creatures after two thousand passes, want the cap's ten and the last pack's overspill", got)
	}
	for seed := int64(2001); seed <= 2100; seed++ {
		srv.SpawnCreaturePass(seed)
	}
	if still := srv.MobCount(); still != got {
		t.Errorf("the world holds %d creatures after the cap was reached, want it held at %d", still, got)
	}
}

func TestSpawnBodiesUsePlayerBox(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Start(t, servertest.SpawningTestConfig())

	crawling := entity.SpawnPlayer{EntityID: 1, X: 1.5, Y: 64, Z: 1.5, Width: 0.6, Height: 0.6}
	big := entity.SpawnPlayer{EntityID: 2, X: 9.5, Y: 64, Z: 9.5, Width: 1.2, Height: 3.6}
	bodies := srv.SpawnBodiesForTest([]entity.SpawnPlayer{crawling, big})
	if len(bodies) != 2 {
		t.Fatalf("%d bodies, want 2", len(bodies))
	}
	for i, p := range []entity.SpawnPlayer{crawling, big} {
		b := bodies[i]
		if math.Abs(b.MaxY-b.MinY-p.Height) > 1e-9 || math.Abs(b.MaxX-b.MinX-p.Width) > 1e-9 {
			t.Errorf("body %d is %v wide %v high, want %v x %v", i, b.MaxX-b.MinX, b.MaxY-b.MinY, p.Width, p.Height)
		}
	}
}
