package server

import (
	"fmt"
	"log/slog"
	"math"
	"net"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func newIdlePlayersBenchServer(b *testing.B, n int) (*Server, []*client) {
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = b.TempDir()
	cfg.LevelType = TestFlatLevelType
	cfg.SpawnProtection = 0
	cfg.PauseWhenEmptySeconds = 0
	cfg.SyncChunkWrites = false
	cfg.ViewDistance = 2
	cfg.SimulationDistance = 2
	cfg.MaxPlayers = n + 1
	s, err := newServer(cfg, 1)
	if err != nil {
		b.Fatal(err)
	}
	s.SetSpawning(false)
	logger := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	var served sync.WaitGroup
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			served.Go(func() { s.HandleConnection(conn) })
		}
	}()
	var conns []net.Conn
	b.Cleanup(func() {
		listener.Close()
		for _, conn := range conns {
			conn.Close()
		}
		served.Wait()
		s.Shutdown()
		slog.SetDefault(logger)
	})
	for i := range n {
		raw, err := net.DialTimeout("tcp", listener.Addr().String(), 5*time.Second)
		if err != nil {
			b.Fatal(err)
		}
		conns = append(conns, raw)
		idleBenchJoin(b, protocol.NewConn(raw), fmt.Sprintf("idle%03d", i))
	}
	s.mu.RLock()
	clients := make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		clients = append(clients, c)
	}
	s.mu.RUnlock()
	if len(clients) != n {
		b.Fatalf("joined %d players, want %d", len(clients), n)
	}
	return s, clients
}

func idleBenchJoin(b *testing.B, conn *protocol.Conn, name string) {
	send := func(id int32, fill func(*protocol.Buffer)) {
		var buf protocol.Buffer
		if fill != nil {
			fill(&buf)
		}
		if err := conn.WritePacket(id, buf.Bytes()); err != nil {
			b.Fatalf("write 0x%02X: %v", id, err)
		}
	}
	read := func() (int32, []byte) {
		id, data, err := conn.ReadPacket()
		if err != nil {
			b.Fatalf("read: %v", err)
		}
		return id, data
	}
	send(protocol.IDHandshake, func(w *protocol.Buffer) {
		w.PutVarInt(protocol.Version)
		w.PutString("localhost")
		w.PutI16(25565)
		w.PutVarInt(protocol.NextStateLogin)
	})
	send(protocol.IDLoginStart, func(w *protocol.Buffer) {
		w.PutString(name)
		w.PutUUID(uuid.Nil)
	})
	id, data := read()
	if id == protocol.IDSetCompression {
		conn.EnableCompression(int(protocol.NewReader(data).ReadVarInt()))
		id, _ = read()
	}
	if id != protocol.IDLoginSuccess {
		b.Fatalf("login: got 0x%02X", id)
	}
	send(protocol.IDLoginAcknowledged, nil)
	send(protocol.IDClientInformation, func(w *protocol.Buffer) {
		w.PutString("en_GB")
		w.PutI8(2)
		w.PutVarInt(0)
		w.PutBool(true)
		w.PutU8(0x7F)
		w.PutVarInt(1)
		w.PutBool(false)
		w.PutBool(true)
		w.PutVarInt(0)
	})
	send(protocol.IDKnownPacksIn, func(w *protocol.Buffer) {
		w.PutVarInt(1)
		w.PutString("minecraft")
		w.PutString("core")
		w.PutString(registry.Version)
	})
	for {
		if id, _ = read(); id == protocol.IDConfigFinish {
			break
		}
	}
	send(protocol.IDConfigFinishAck, nil)
	send(protocol.IDPlayLoaded, nil)
	send(protocol.IDPlayPingRequest, func(w *protocol.Buffer) { w.PutI64(0x10AD) })
	for {
		id, data = read()
		if id == protocol.IDPlaySyncPosition {
			r := protocol.NewReader(data)
			teleport := r.ReadVarInt()
			x, y, z := r.ReadF64(), r.ReadF64(), r.ReadF64()
			r.ReadF64()
			r.ReadF64()
			r.ReadF64()
			yaw, pitch := r.ReadF32(), r.ReadF32()
			send(protocol.IDPlayConfirmTeleport, func(w *protocol.Buffer) {
				w.PutVarInt(teleport)
				w.PutF64(x)
				w.PutF64(y)
				w.PutF64(z)
				w.PutF32(yaw)
				w.PutF32(pitch)
			})
		}
		if id == protocol.IDPlayPingResponse {
			break
		}
	}
	go func() {
		for {
			if _, _, err := conn.ReadPacket(); err != nil {
				return
			}
		}
	}()
}

const idleBenchPlayers = 100

func BenchmarkWholeTickIdle(b *testing.B) {
	s, _ := newIdlePlayersBenchServer(b, idleBenchPlayers)
	for range 200 {
		s.tick()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tick()
	}
}

func BenchmarkTickWaypointsIdle(b *testing.B) {
	s, _ := newIdlePlayersBenchServer(b, idleBenchPlayers)
	for range 20 {
		s.tickWaypoints()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickWaypoints()
	}
}

func BenchmarkTickWaypointsMoving(b *testing.B) {
	benchmarkTickWaypointsMoving(b, true)
}

func BenchmarkTickWaypointsDisabledMoving(b *testing.B) {
	benchmarkTickWaypointsMoving(b, false)
}

func benchmarkTickWaypointsMoving(b *testing.B, locatorBar bool) {
	s, clients := newIdlePlayersBenchServer(b, idleBenchPlayers)
	if !locatorBar {
		s.tickWaypoints()
		s.world.SetBoolRule(world.RuleLocatorBar, false)
	}
	for range 20 {
		s.tickWaypoints()
	}
	step := 0.0
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		step += 0.2
		for i, c := range clients {
			pos := c.player.Position()
			pos.X = float64(i%10)*3 + step
			c.player.SetPosition(pos)
		}
		s.tickWaypoints()
	}
}

func BenchmarkTickWaypointsOneMover(b *testing.B) {
	s, clients := newIdlePlayersBenchServer(b, 100)
	for range 2 {
		s.tickWaypoints()
	}
	mover := clients[0].player
	pos := mover.Position()
	originalX := pos.X
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		pos.X = originalX + float64(i%2)*0.01
		mover.SetPosition(pos)
		s.tickWaypoints()
	}
}

func BenchmarkWaypointTrackForms(b *testing.B) {
	receivers := []waypointPlayer{{waypointPoint: waypointPointAt(0.5, 64, 0.5), radius: 4}}
	transmitters := []waypointPoint{
		waypointPointAt(16.5, 64, 16.5),
		waypointPointAt(64.5, 64, 0.5),
		waypointPointAt(64.5, 64, 64.5),
		waypointPointAt(80.5, 64, 80.5),
	}
	b.ReportAllocs()
	for b.Loop() {
		for i := range transmitters {
			v := waypointViewOf(&transmitters[i], &receivers[0])
			rules.NewWaypointConnection(&v)
		}
	}
}

func idleBenchGear(clients []*client) {
	for _, c := range clients {
		c.player.Inventory(func(inv *player.Inventory) {
			for slot := player.ArmorSlot; slot < len(inv.Slots); slot++ {
				inv.Slots[slot] = protocol.ItemStack{ItemID: int32(registry.ItemStone) + int32(slot), Count: 1}
			}
		})
	}
}

func BenchmarkTickSurvivalIdle(b *testing.B) {
	s, _ := newIdlePlayersBenchServer(b, idleBenchPlayers)
	for range 200 {
		s.tickSurvival()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickSurvival()
	}
}

func BenchmarkTickSurvivalHerd(b *testing.B) {
	s, clients := newIdlePlayersBenchServer(b, idleBenchPlayers)
	spawn := clients[0].player.Position()
	dim := s.allDims()[0]
	for i := range 2000 {
		x, z := spawn.X+8+float64(i%50), spawn.Z-25+float64(i/50)
		s.spawnMobInDim(dim, entity.TypeCow, x, world.GroundLevel, z, int64(i), nil)
	}
	if n := len(s.herdOf(dim.w).herd); n != 2000 {
		b.Fatalf("herd holds %d mobs, want 2000", n)
	}
	for range 200 {
		s.tickSurvival()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickSurvival()
	}
}

func BenchmarkTickSurvivalOnSculk(b *testing.B) {
	s, clients := newIdlePlayersBenchServer(b, idleBenchPlayers)
	sensor := registry.BlockSculkSensor.DefaultState()
	for _, c := range clients {
		pos := c.player.Position()
		s.world.SetBlock(int32(math.Floor(pos.X)), world.GroundLevel, int32(math.Floor(pos.Z)), sensor)
		pos.Y, pos.OnGround = world.GroundLevel+0.5, true
		c.player.SetPosition(pos)
	}
	for range 200 {
		s.tickSurvival()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickSurvival()
	}
}

func BenchmarkTickSurvivalIdleGeared(b *testing.B) {
	s, clients := newIdlePlayersBenchServer(b, idleBenchPlayers)
	idleBenchGear(clients)
	for range 200 {
		s.tickSurvival()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickSurvival()
	}
}

func BenchmarkTickPlayerTrackingIdle(b *testing.B) {
	s, _ := newIdlePlayersBenchServer(b, idleBenchPlayers)
	for range 20 {
		s.ticksRun.Add(1)
		s.tickPlayerTracking()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.ticksRun.Add(1)
		s.tickPlayerTracking()
	}
}

func BenchmarkTickPlayerTrackingOneWalker(b *testing.B) {
	s, clients := newIdlePlayersBenchServer(b, idleBenchPlayers)
	walker := clients[0]
	pos := walker.player.Position()
	step := func() {
		pos.X += 0.5
		if pos.X > 8 {
			pos.X -= 8
		}
		walker.player.SetPosition(pos)
		s.ticksRun.Add(1)
		s.tickPlayerTracking()
	}
	for range 20 {
		step()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		step()
	}
}

func BenchmarkTickMapsNoMapsFrames(b *testing.B) {
	s, clients := newIdlePlayersBenchServer(b, idleBenchPlayers)
	w := s.allDims()[0].w
	for i := range 2000 {
		f := newFrame(s.nextEntity(), uuid.New(), w, int32(i%50), 80+int32(i/50), 5, 3, false)
		f.checkInterval = -1 << 30
		frameTracker.register(s, f)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, c := range clients {
			c.tickMaps()
		}
	}
}

func BenchmarkReadMobTickInputsPlayers(b *testing.B) {
	s, _ := newIdlePlayersBenchServer(b, idleBenchPlayers)
	b.Logf("entity.Player is %d bytes", unsafe.Sizeof(entity.Player{}))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		in := s.resetMobTickInputs()
		s.readMobTickInputs(in)
	}
}

func BenchmarkReadMobTickInputsPlayersParrot(b *testing.B) {
	s, clients := newIdlePlayersBenchServer(b, idleBenchPlayers)
	dim := s.allDims()[0]
	id := s.spawnMobInDim(dim, entity.TypeParrot, 0, float64(world.GroundLevel), 0, 1, nil)
	s.mobsMu.Lock()
	if ent := s.mobByEntityIDLocked(dim.w, id); ent != nil {
		ent.mob.Tamable.Tame, ent.mob.Tamable.Owner = true, clients[0].player.UUID
	}
	s.mobsMu.Unlock()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		in := s.resetMobTickInputs()
		s.readMobTickInputs(in)
	}
}
