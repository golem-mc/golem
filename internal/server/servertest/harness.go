package servertest

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func init() { server.InstallTestWorld() }

type Client struct {
	T                   *testing.T
	Conn                *protocol.Conn
	Raw                 net.Conn
	Served              <-chan struct{}
	lastUpdateTime      []byte
	pendingTeleport     *player.Position
	pos                 player.Position
	LastTeleport        player.Position
	PlayerEntityID      int32
	players, mobs       map[int32]bool
	bodies              map[int32]bool
	SeePlayerAttributes bool
	Playing             bool
	streamTimeout       time.Duration
	WatchBook           bool
	WatchAdvancements   bool
	WatchWaypoints      bool
	WatchBundles        bool
	WaypointBacklog     []PushedPacket
	Pushback            []PushedPacket
	ViewAsk             int8
	Unlisted            bool
	NoBatchAcks         bool
	JoinChunks          map[[2]int32][]byte
	ChunkRadius         int32
}

func BlockTestConfig() *config.Config {
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"
	return cfg
}

var generationSlots = make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2))

func LimitGeneration(t *testing.T) {
	t.Helper()
	generationSlots <- struct{}{}
	t.Cleanup(func() { <-generationSlots })
}

func CrossingTestConfig(t *testing.T) *config.Config {
	t.Helper()
	LimitGeneration(t)
	cfg := BlockTestConfig()
	cfg.ViewDistance = config.MinDistance
	cfg.GenerateStructures = false
	return cfg
}

func SurvivalTestConfig() *config.Config {
	cfg := config.Default()
	cfg.OnlineMode = false
	return cfg
}

func SoundEventName(id int32) (string, bool) {
	if id < 0 || int(id) >= len(registry.SoundEvents) {
		return "", false
	}
	return registry.SoundEvents[id], true
}

func NewTestServer(t *testing.T, cfg *config.Config, setup ...func(*server.Server)) *server.Server {
	t.Helper()
	return NewTestServerWithPlugins(t, cfg, nil, setup...)
}

func NewTestServerWithPlugins(t *testing.T, cfg *config.Config, plugins []plugin.Registration, setup ...func(*server.Server)) *server.Server {
	t.Helper()

	if cfg.LevelName == config.Default().LevelName {
		cfg.LevelName = t.TempDir()
	}

	cfg.SpawnProtection = 0

	if cfg.PauseWhenEmptySeconds == config.Default().PauseWhenEmptySeconds {
		cfg.PauseWhenEmptySeconds = 0
	}

	cfg.SyncChunkWrites = false // fsyncing every chunk write only slows the tests down

	if cfg.LevelType == config.Default().LevelType {
		cfg.LevelType = server.TestFlatLevelType
	}

	if cfg.SimulationDistance == config.Default().SimulationDistance {
		cfg.SimulationDistance = 4
	}

	newServer := server.NewSeeded
	if cfg.LevelType == server.TestFlatLevelType {
		newServer = func(cfg *config.Config, seed int64, plugins ...plugin.Registration) (*server.Server, error) {
			return server.NewSeededSharingNether(cfg, seed, server.SharedNetherSeed, plugins...)
		}
	}
	srv, err := newServer(cfg, RootSeed(t, cfg), plugins...)
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	srv.SetUsercacheFile(filepath.Join(t.TempDir(), "usercache.json"))
	srv.SetSpawning(false)
	srv.SetMoveChecks(false)
	srv.SetGameRuleValue("respawn_radius", 0)
	srv.SetDropUntouchedChunks(true)
	srv.SetSpawnClock(func() time.Time { return time.Date(2026, time.June, 15, 12, 0, 0, 0, time.UTC) })
	srv.SetKeepAliveTimeout(DefaultKeepAliveTimeout)
	for _, s := range setup {
		s(srv)
	}

	srv.StartTick()

	// Cleanups run last-first: StopTick, then checks and flushes, then CloseWorlds.
	held := srv
	t.Cleanup(func() {
		if err := held.CloseWorlds(); err != nil {
			t.Errorf("close worlds: %v", err)
		}
		held = nil // drops the last reference so a finished server can be freed
	})

	t.Cleanup(func() { held.FlushSaves() })
	t.Cleanup(func() { held.DisablePlugins() })
	t.Cleanup(func() {
		if err := held.ChunkIndexDrift(); err != nil {
			t.Errorf("chunk index: %v", err)
		}
	})
	t.Cleanup(func() { held.StopTick() })
	return srv
}

func Start(t *testing.T, cfg *config.Config, setup ...func(*server.Server)) (*server.Server, func() *Client) {
	t.Helper()
	srv := NewTestServer(t, cfg, setup...)

	connect := func() *Client {
		t.Helper()
		return DialServer(t, srv)
	}

	return srv, connect
}

func DialServer(t *testing.T, srv *server.Server) *Client {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { listener.Close() })

	served := make(chan struct{})
	go func() {
		defer close(served)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		srv.HandleConnection(conn)
	}()

	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() {
		conn.Close()
		<-served
	})

	return &Client{T: t, Raw: conn, Conn: protocol.NewConn(conn), Served: served, ViewAsk: 4}
}

func SpawnProtectionRadius(radius int) func(*server.Server) {
	return func(s *server.Server) { s.SetSpawnProtectionRadius(radius) }
}

func FullSimulationDistance(s *server.Server) {
	s.SetSimulationDistance(config.Default().SimulationDistance)
}

func JoinAtViewEdge(t *testing.T, srv *server.Server, connect func() *Client, name string) *Client {
	t.Helper()
	w := connect().Join(name)
	w.MoveTo(5*16+8.5, 64, 8.5, 0, 0)
	const maxBeats = 20
	for range maxBeats {
		select {
		case <-srv.ChunkBeat():
		case <-time.After(ExpectTimeout):
			t.Fatalf("no chunk sender pass within %s", ExpectTimeout)
		}
		left := false
		w.SettleAndCollect(func(id int32, data []byte) {
			if id != protocol.IDPlayUnloadChunk {
				return
			}
			r := protocol.NewReader(data)
			if z, x := r.ReadI32(), r.ReadI32(); x == -1 && z >= -1 && z <= 1 {
				left = true
			}
		})
		if left {
			return w
		}
	}
	t.Fatalf("%s's view never left column -1 within %d chunk sender beats", name, maxBeats)
	return nil
}

func (c *Client) Disconnect() {
	c.T.Helper()
	if tcp, ok := c.Raw.(*net.TCPConn); ok && tcp.CloseWrite() == nil {
		_ = tcp.SetReadDeadline(time.Now().Add(ExpectTimeout))
		_, _ = io.Copy(io.Discard, tcp)
	}
	c.Conn.Close()
	<-c.Served
}

func Dial(t *testing.T, cfg *config.Config, setup ...func(*server.Server)) (*server.Server, *Client) {
	t.Helper()
	srv, connect := Start(t, cfg, setup...)
	return srv, connect()
}

func Join(t *testing.T, cfg *config.Config, name string, setup ...func(*server.Server)) (*server.Server, *Client) {
	t.Helper()
	srv, c := Dial(t, cfg, setup...)
	c.Join(name)
	return srv, c
}

func JoinAs(t *testing.T, cfg *config.Config, name string, setup ...func(*server.Server)) (*server.Server, *Client, int32) {
	t.Helper()
	srv, c := Dial(t, cfg, setup...)
	return srv, c, c.JoinAs(name)
}

func (c *Client) Run(t *testing.T, name string, f func(t *testing.T)) bool {
	t.Helper()
	parent := c.T
	return t.Run(name, func(t *testing.T) {
		c.T = t
		defer func() { c.T = parent }()
		f(t)
	})
}

func (c *Client) Join(name string) *Client {
	c.T.Helper()
	c.Login(name)
	c.Configure()
	c.EnterWorld(name)
	return c
}

func (c *Client) JoinKeeping(name string) *Client {
	c.T.Helper()
	c.Login(name)
	c.Configure()
	var joined []PushedPacket
	c.ReadJoin(func(id int32, data []byte) {
		if id == protocol.IDPlayLogin && c.PlayerEntityID == 0 {
			c.PlayerEntityID = protocol.NewReader(data).ReadI32()
		}
		joined = append(joined, PushedPacket{Id: id, Data: append([]byte(nil), data...)})
	})
	c.MarkLoaded()
	c.Unread(joined...)
	return c
}

func (c *Client) JoinAs(name string) int32 {
	c.T.Helper()
	c.Login(name)
	c.Configure()
	return c.EnterWorldAs(name)
}

func (c *Client) AnswerKeepAlive(data []byte) {
	c.T.Helper()
	id := protocol.NewReader(data).ReadI64()
	c.Send(protocol.IDPlayKeepAliveIn, func(b *protocol.Buffer) { b.PutI64(id) })
}

func (c *Client) Send(packetID int32, fill func(b *protocol.Buffer)) {
	c.T.Helper()
	var b protocol.Buffer
	if fill != nil {
		fill(&b)
	}
	if err := c.Conn.WritePacket(packetID, b.Bytes()); err != nil {
		c.T.Fatalf("write packet 0x%02X: %v", packetID, err)
	}
}

func (c *Client) Expect(packetID int32) []byte {
	c.T.Helper()
	gotID, data, err := c.Read()
	for err == nil && gotID == protocol.IDPlayUpdateTime && packetID != protocol.IDPlayUpdateTime {
		gotID, data, err = c.Read()
	}
	if err != nil {
		c.T.Fatalf("read packet 0x%02X: %v", packetID, err)
	}
	if gotID != packetID {
		c.T.Fatalf("got packet 0x%02X, want 0x%02X", gotID, packetID)
	}
	return data
}

func (c *Client) Handshake(nextState int32) {
	c.T.Helper()
	c.Send(protocol.IDHandshake, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.Version)
		b.PutString("localhost")
		b.PutI16(25565)
		b.PutVarInt(nextState)
	})
}

func (c *Client) Login(name string) uuid.UUID {
	c.T.Helper()
	return c.LoginWithIntent(name, protocol.NextStateLogin)
}

func (c *Client) LoginWithIntent(name string, intent int32) uuid.UUID {
	c.T.Helper()

	c.Handshake(intent)
	c.Send(protocol.IDLoginStart, func(b *protocol.Buffer) {
		b.PutString(name)
		b.PutUUID(uuid.Nil)
	})

	packetID, data, err := c.Read()
	if err != nil {
		c.T.Fatalf("read login: %v", err)
	}
	if packetID == protocol.IDSetCompression {
		c.Conn.EnableCompression(int(protocol.NewReader(data).ReadVarInt()))
		data = c.Expect(protocol.IDLoginSuccess)
	} else if packetID != protocol.IDLoginSuccess {
		c.T.Fatalf("got packet 0x%02X, want set compression or login success", packetID)
	}

	r := protocol.NewReader(data)
	playerUUID := r.ReadUUID()
	if got := r.ReadString(16); got != name {
		c.T.Errorf("login success name = %q, want %q", got, name)
	}
	r.SkipProfileProperties()
	r.ReadUUID() // session ID
	if err := r.Err(); err != nil {
		c.T.Fatalf("login success: %v", err)
	}

	c.Send(protocol.IDLoginAcknowledged, nil)
	return playerUUID
}

func (c *Client) Configure() {
	c.T.Helper()

	brand := protocol.NewReader(c.Expect(protocol.IDConfigPluginMessage))
	if got := brand.ReadString(32767); got != "minecraft:brand" {
		c.T.Errorf("first plugin message channel = %q, want minecraft:brand", got)
	}

	r := protocol.NewReader(c.Expect(protocol.IDKnownPacks))
	count := r.ReadVarInt()
	if count != 1 {
		c.T.Fatalf("known packs = %d, want 1", count)
	}
	namespace, id, version := r.ReadString(32767), r.ReadString(32767), r.ReadString(32767)
	if namespace != "minecraft" || id != "core" {
		c.T.Fatalf("known pack = %s:%s, want minecraft:core", namespace, id)
	}
	if version != registry.Version {
		c.T.Fatalf("known pack version = %s, want %s", version, registry.Version)
	}

	c.Send(protocol.IDClientInformation, func(b *protocol.Buffer) {
		b.PutString("en_GB")
		b.PutI8(c.ViewAsk) // render distance
		b.PutVarInt(0)
		b.PutBool(true)
		b.PutU8(0x7F)
		b.PutVarInt(1)
		b.PutBool(false)
		b.PutBool(!c.Unlisted)
		b.PutVarInt(0)
	})
	c.Send(protocol.IDKnownPacksIn, func(b *protocol.Buffer) {
		b.PutVarInt(1)
		b.PutString(namespace)
		b.PutString(id)
		b.PutString(version)
	})

	registries := map[string]bool{}
	for {
		packetID, data, err := c.Read()
		if err != nil {
			c.T.Fatalf("read configuration packet: %v", err)
		}
		switch packetID {
		case protocol.IDRegistryData:
			registries[protocol.NewReader(data).ReadString(32767)] = true
		case protocol.IDConfigUpdateTags, protocol.IDFeatureFlags:
		case protocol.IDConfigFinish:
			for _, want := range []string{"minecraft:dimension_type", "minecraft:worldgen/biome", "minecraft:damage_type"} {
				if !registries[want] {
					c.T.Errorf("server did not send the %s registry", want)
				}
			}
			c.Send(protocol.IDConfigFinishAck, nil)
			c.Playing = true
			return
		default:
			c.T.Fatalf("unexpected configuration packet 0x%02X", packetID)
		}
	}
}

func (c *Client) EnterWorld(name string) {
	c.ReadThroughJoin(name)
	c.MarkLoaded()
}

func (c *Client) ReadThroughJoin(name string) {
	c.T.Helper()
	c.ReadJoin(func(packetID int32, data []byte) {
		if packetID == protocol.IDPlayLogin && c.PlayerEntityID == 0 {
			c.PlayerEntityID = protocol.NewReader(data).ReadI32()
		}
	})
}

const JoinTimeout = ExpectTimeout

const LoadedPing = 0x10AD

func (c *Client) MarkLoaded() {
	c.T.Helper()
	c.Send(protocol.IDPlayLoaded, func(*protocol.Buffer) {})
	c.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(LoadedPing) })
	var kept []PushedPacket
	for packetID, data := range c.Packets(ExpectTimeout) {
		if IsPingAnswer(packetID, data, LoadedPing) {
			c.Unread(kept...)
			return
		}
		kept = append(kept, PushedPacket{Id: packetID, Data: data})
	}
	c.T.Fatalf("the loaded ping did not come back within %s", ExpectTimeout)
}

var playNoise = Background.Or(ChunkStream).Or(EntityMoves).Or(BlockChanges).With(
	protocol.IDPlayBlockEntityData, protocol.IDPlayWorldEvent, protocol.IDPlaySoundEffect,
	protocol.IDPlaySpawnEntity, protocol.IDPlayEntityMetadata, protocol.IDPlaySetHealth,
	protocol.IDPlayUpdateAttributes, protocol.IDPlayDamageEvent, protocol.IDPlaySetEntityMotion,
	protocol.IDPlayEntityAnimation, protocol.IDPlaySwingAnimation, protocol.IDPlayLevelParticles,
	protocol.IDPlayEntityEvent, protocol.IDPlayHurtAnimation, protocol.IDPlayPickupItem,
	protocol.IDPlayRemoveEntities, protocol.IDPlayUpdateTags, protocol.IDPlayUpdateRecipes,
	protocol.IDPlayRecipeBookSettings, protocol.IDPlayAckBlockChange,
	protocol.IDPlayPlayerInfoUpdate)

func (c *Client) ExpectPlay(packetID int32) []byte {
	c.T.Helper()
	var lids []PushedPacket
	defer func() { c.Unread(lids...) }()
	for gotID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		switch {
		case gotID == packetID:
			return data
		case gotID == protocol.IDPlayBlockAction:
			lids = append(lids, PushedPacket{Id: gotID, Data: data})
		case !playNoise.Has(gotID):
			c.T.Fatalf("got packet 0x%02X, want 0x%02X", gotID, packetID)
		}
	}
	c.T.Fatalf("packet 0x%02X did not arrive within %s", packetID, ExpectTimeout)
	return nil
}

func (c *Client) Chat(message string) {
	c.T.Helper()
	if err := c.WriteChat(message); err != nil {
		c.T.Fatalf("write packet 0x%02X: %v", protocol.IDPlayChatMessage, err)
	}
}

func (c *Client) WriteChat(message string) error {
	var b protocol.Buffer
	b.PutString(message)
	b.PutI64(0)      // timestamp
	b.PutI64(0)      // salt
	b.PutBool(false) // no signature
	b.PutVarInt(0)   // none of the server's messages acknowledged
	b.PutRaw([]byte{0, 0, 0})
	b.PutU8(1) // the checksum of an empty acknowledgement set
	return c.Conn.WritePacket(protocol.IDPlayChatMessage, b.Bytes())
}

func (c *Client) ExpectAnnouncement(key, player string) {
	c.T.Helper()
	data := c.ExpectPlay(protocol.IDPlaySystemChat)

	var want protocol.Buffer
	want.PutText(protocol.Text{
		Translate: key,
		With:      []protocol.Text{PlayerDisplayComponent(player)},
		Color:     protocol.ColorYellow,
	})
	want.PutBool(false) // Chat, not the action bar
	if !bytes.Equal(data, want.Bytes()) {
		c.T.Errorf("system chat = % X, want % X", data, want.Bytes())
	}
}

func (c *Client) ExpectChat(sender, message string) {
	c.T.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if packetID != protocol.IDPlayPlayerChat {
			continue
		}
		ParsePlayerChat(c.T, data, "minecraft:chat", sender,
			protocol.OfflineUUID(sender), message, protocol.Text{Text: message}, "", ServerStampedChatTimestamp)
		return
	}
	c.T.Fatalf("no player chat message arrived within %s", ExpectTimeout)
}

func (c *Client) ExpectPlayerAdded(name string) int32 {
	c.T.Helper()

	info := protocol.NewReader(c.ExpectPlay(protocol.IDPlayPlayerInfoUpdate))
	info.ReadU8() // actions
	if got := info.ReadVarInt(); got != 1 {
		c.T.Fatalf("player info entries = %d, want 1", got)
	}
	playerUUID := info.ReadUUID()
	if want := protocol.OfflineUUID(name); playerUUID != want {
		c.T.Errorf("player info UUID = %s, want %s", playerUUID, want)
	}
	if got := info.ReadString(16); got != name {
		c.T.Errorf("player info name = %q, want %q", got, name)
	}

	spawn := protocol.NewReader(c.ExpectPlay(protocol.IDPlaySpawnEntity))
	entityID := spawn.ReadVarInt()
	if c.players == nil {
		c.players = map[int32]bool{}
	}
	c.players[entityID] = true
	if got := spawn.ReadUUID(); got != playerUUID {
		c.T.Errorf("spawn entity UUID = %s, want %s", got, playerUUID)
	}
	if got := spawn.ReadVarInt(); got != protocol.EntityTypePlayer {
		c.T.Errorf("spawn entity type = %d, want %d", got, protocol.EntityTypePlayer)
	}
	if err := spawn.Err(); err != nil {
		c.T.Fatalf("spawn entity: %v", err)
	}
	if entityID == 0 {
		c.T.Error("spawn entity ID = 0, want a real entity ID")
	}

	if got := c.ExpectMetadata(); got.EntityID != entityID {
		c.T.Errorf("metadata for entity %d, want %d", got.EntityID, entityID)
	}

	c.ExpectPairingEquipment(entityID)
	return entityID
}

type EntityMetadata struct {
	EntityID  int32
	Flags     uint8
	Pose      int32
	SkinParts uint8
	MainHand  int32 // protocol.MainHand*; -1 when the packet omits it
}

func (c *Client) ExpectMetadata() EntityMetadata {
	c.T.Helper()
	r := protocol.NewReader(c.ExpectPlay(protocol.IDPlayEntityMetadata))
	m := ParseMetadata(c.T, r)
	if r.Remaining() != 0 {
		c.T.Errorf("entity metadata has %d bytes left over", r.Remaining())
	}
	return m
}

func ParseMetadata(t *testing.T, r *protocol.Reader) EntityMetadata {
	t.Helper()
	m := EntityMetadata{EntityID: r.ReadVarInt()}
	m.Flags, m.Pose, m.SkinParts, m.MainHand = ParseMetadataWithHand(t, r)
	return m
}

func ParseMetadataFields(t *testing.T, r *protocol.Reader) (flags uint8, pose int32, skinParts uint8) {
	t.Helper()
	flags, pose, skinParts, _ = ParseMetadataWithHand(t, r)
	return flags, pose, skinParts
}

func BoatPlayerPose(t *testing.T, playerEntityID int32, data []byte) int32 {
	t.Helper()
	r := protocol.NewReader(data)
	if r.ReadVarInt() != playerEntityID {
		return -1
	}
	_, pose, _ := ParseMetadataFields(t, r)
	return pose
}

type EquipmentEntry struct {
	Slot  uint8
	Stack protocol.ItemStack
}

func (c *Client) ExpectEquipment(entityID int32) []EquipmentEntry {
	c.T.Helper()
	return c.parseEquipment(entityID, c.ExpectPlay(protocol.IDPlayEntityEquipment))
}

// ExpectPairingEquipment reads the rest of a pairing bundle and returns its equipment entries, none when the bundle has no equipment packet.
func (c *Client) ExpectPairingEquipment(entityID int32) []EquipmentEntry {
	c.T.Helper()
	was := c.WatchBundles
	c.WatchBundles = true
	defer func() { c.WatchBundles = was }()
	for id, data := range c.Packets(ExpectTimeout) {
		switch id {
		case protocol.IDPlayEntityEquipment:
			return c.parseEquipment(entityID, data)
		case protocol.IDPlayBundleDelimiter:
			return nil
		}
	}
	c.T.Fatalf("pairing bundle of entity %d did not end within %s", entityID, ExpectTimeout)
	return nil
}

func (c *Client) parseEquipment(entityID int32, data []byte) []EquipmentEntry {
	c.T.Helper()
	r := protocol.NewReader(data)
	if got := r.ReadVarInt(); got != entityID {
		c.T.Errorf("equipment entity = %d, want %d", got, entityID)
	}
	var entries []EquipmentEntry
	for {
		raw := r.ReadU8()
		stack, _ := r.ReadSlot()
		entries = append(entries, EquipmentEntry{Slot: raw & 0x7F, Stack: stack})
		if raw&0x80 == 0 {
			break
		}
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("entity equipment: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("entity equipment has %d bytes left over", r.Remaining())
	}
	return entries
}

func EquipEntry(entries []EquipmentEntry, slot uint8) protocol.ItemStack {
	for _, e := range entries {
		if e.Slot == slot {
			return e.Stack
		}
	}
	return protocol.ItemStack{}
}

func (c *Client) ExpectPlayerRemoved(entityID int32, name string) {
	c.T.Helper()

	remove := protocol.NewReader(c.ExpectPlay(protocol.IDPlayRemoveEntities))
	if got := remove.ReadVarInt(); got != 1 {
		c.T.Fatalf("removed entities = %d, want 1", got)
	}
	if got := remove.ReadVarInt(); got != entityID {
		c.T.Errorf("removed entity = %d, want %d", got, entityID)
	}

	info := protocol.NewReader(c.ExpectPlay(protocol.IDPlayPlayerInfoRemove))
	if got := info.ReadVarInt(); got != 1 {
		c.T.Fatalf("player info removals = %d, want 1", got)
	}
	if got, want := info.ReadUUID(), protocol.OfflineUUID(name); got != want {
		c.T.Errorf("player info removal UUID = %s, want %s", got, want)
	}
}

func (c *Client) ChatCommand(command string) {
	c.T.Helper()
	if err := c.WriteChatCommand(command); err != nil {
		c.T.Fatalf("write packet 0x%02X: %v", protocol.IDPlayChatCommand, err)
	}
}

func (c *Client) WriteChatCommand(command string) error {
	var b protocol.Buffer
	b.PutString(command)
	return c.Conn.WritePacket(protocol.IDPlayChatCommand, b.Bytes())
}

func (c *Client) SignedChatCommand(command string) {
	c.T.Helper()
	c.Send(protocol.IDPlaySignedChatCommand, func(b *protocol.Buffer) {
		b.PutString(command)
		b.PutI64(0)    // timestamp
		b.PutI64(0)    // salt
		b.PutVarInt(0) // no argument signatures
		b.PutVarInt(0) // none of the server's messages acknowledged
		b.PutRaw([]byte{0, 0, 0})
		b.PutU8(1) // the checksum of an empty acknowledgement set
	})
}

func (c *Client) CommandSuggestion(transactionID int32, text string) {
	c.T.Helper()
	c.Send(protocol.IDPlayCommandSuggestion, func(b *protocol.Buffer) {
		b.PutVarInt(transactionID)
		b.PutString(text)
	})
}

func (c *Client) ExpectCommandSuggestions() (id, start, length int32, matches []string) {
	c.T.Helper()
	data := c.ExpectPlay(protocol.IDPlayCommandSuggestions)
	r := protocol.NewReader(data)
	id = r.ReadVarInt()
	start = r.ReadVarInt()
	length = r.ReadVarInt()
	for range r.ReadVarInt() {
		matches = append(matches, r.ReadString(32767))
		r.ReadBool() // tooltip, which the server does not send
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("command suggestions: %v", err)
	}
	return id, start, length, matches
}

func (c *Client) SetSkinParts(parts uint8) {
	c.T.Helper()
	c.SetSettings(parts, protocol.MainHandRight)
}

func PlayerDisplayComponent(name string) protocol.Text {
	words := OfflineUUIDWords(name)
	return protocol.Text{
		Text:         name,
		Insertion:    name,
		ClickCommand: "/tell " + name + " ",
		HoverEntity: &protocol.HoverEntity{
			Name: protocol.Text{Text: name},
			ID:   "minecraft:player",
			UUID: words,
		},
	}
}

func TeamPlayerDisplayComponent(name, prefix, color string) protocol.Text {
	text := PlayerDisplayComponent(name)
	text.Text = ""
	text.Color = color
	text.Extra = []protocol.Text{{Text: prefix}, {Text: name}, {}}
	return text
}

func OfflineUUIDWords(name string) [4]uint32 {
	id := protocol.OfflineUUID(name)
	var words [4]uint32
	for i := range words {
		words[i] = binary.BigEndian.Uint32(id[i*4 : (i+1)*4])
	}
	return words
}

func EntityDisplayComponent(entityType, translation string, id uuid.UUID) protocol.Text {
	var words [4]uint32
	for i := range words {
		words[i] = binary.BigEndian.Uint32(id[i*4 : (i+1)*4])
	}
	return protocol.Text{
		Translate: translation,
		Insertion: id.String(),
		HoverEntity: &protocol.HoverEntity{
			Name: protocol.Text{Translate: translation},
			ID:   entityType,
			UUID: words,
		},
	}
}

func PollUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	timeout = max(timeout, ExpectTimeout)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("condition not met within %s", timeout)
}

func WaitFor(t *testing.T, srv *server.Server, ticks int, cond func() bool) {
	t.Helper()
	if srv.TickEnded() == nil {
		PollUntil(t, time.Duration(ticks)*time.Second/20, cond)
		return
	}
	UntilTicks(t, srv, ticks, "condition", cond)
}

func WaitForTicks(t *testing.T, srv *server.Server, n uint64, cond func() bool, msg ...string) {
	t.Helper()
	what := "condition"
	if len(msg) > 0 {
		what = msg[0]
	}
	UntilTicks(t, srv, int(n), what, cond)
}

func AwaitChunksSettled(t *testing.T, srv *server.Server) {
	t.Helper()
	pending := srv.ChunksPending()
	deadline := time.NewTimer(ChunksSettledTimeout)
	defer deadline.Stop()
	for pending > 0 {
		beat := srv.ChunkBeat()
		now := srv.ChunksPending()
		if now < pending {
			deadline.Reset(ChunksSettledTimeout)
		}
		if pending = now; pending == 0 {
			return
		}
		select {
		case <-beat:
		case <-deadline.C:
			t.Fatalf("%d chunks still pending, none settled for %s", pending, ChunksSettledTimeout)
		}
	}
}

func SeedPhysics(t *testing.T, srv *server.Server, seed int64) {
	t.Helper()
	AwaitChunksSettled(t, srv)
	srv.SetPhysicsSeed(seed)
}

func AwaitTicks(t *testing.T, srv *server.Server, n uint64) {
	t.Helper()
	RunTicks(t, srv, int(n))
}

func AwaitTicksSince(t *testing.T, srv *server.Server, since, n uint64) {
	t.Helper()
	for srv.TicksRun() < since+n {
		RunTicks(t, srv, 1)
	}
}

func PlayerFile(level, name string) string {
	return filepath.Join(level, "players", "data", protocol.OfflineUUID(name).String()+".dat")
}

func ReadPlayerFile(t *testing.T, path string) nbt.Compound {
	t.Helper()
	root, name, err := ReadPlayerFileData(path)
	if err != nil {
		t.Fatalf("read player file: %v", err)
	}
	if name != "" {
		t.Errorf("root tag is named %q, want an empty name", name)
	}
	return root
}

func ReadPlayerFileData(path string) (nbt.Compound, string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer file.Close()

	gz, err := gzip.NewReader(file)
	if err != nil {
		return nil, "", err
	}
	defer gz.Close()
	data, err := io.ReadAll(gz)
	if err != nil {
		return nil, "", err
	}

	name, tag, err := nbt.Decode(data)
	if err != nil {
		return nil, name, err
	}
	root, ok := tag.(nbt.Compound)
	if !ok {
		return nil, name, fmt.Errorf("root tag is a %s, want a compound", tag.Type())
	}
	return root, name, nil
}

func Testdata(t *testing.T, name string) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("working directory: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, "internal", "server", "testdata", name)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the test directory")
		}
		dir = parent
	}
}

func InstallPlayerFixture(t *testing.T, cfg *config.Config, name, fixtureFile string) nbt.Compound {
	t.Helper()
	saved := PlayerFile(cfg.LevelName, name)
	if err := os.MkdirAll(filepath.Dir(saved), 0o755); err != nil {
		t.Fatalf("create world: %v", err)
	}
	fixture, err := os.ReadFile(Testdata(t, fixtureFile))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if err := os.WriteFile(saved, fixture, 0o644); err != nil {
		t.Fatalf("write player file: %v", err)
	}
	return ReadPlayerFile(t, saved)
}

func WritePlayerFile(t *testing.T, path string, root nbt.Compound) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create world: %v", err)
	}
	data, err := nbt.Encode("", root)
	if err != nil {
		t.Fatalf("encode player file: %v", err)
	}
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write(data); err != nil {
		t.Fatalf("compress player file: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("compress player file: %v", err)
	}
	if err := os.WriteFile(path, compressed.Bytes(), 0o644); err != nil {
		t.Fatalf("write player file: %v", err)
	}
}

func (c *Client) SpawnedAt() player.Position {
	c.T.Helper()
	if _, ok := ReadUntil(c.T, c, JoinTimeout, protocol.IDPlaySyncPosition); !ok {
		c.T.Fatalf("no synchronize player position within %s", JoinTimeout)
	}
	return c.LastTeleport
}

func (c *Client) MoveTo(x, y, z float64, yaw, pitch float32) {
	c.T.Helper()
	c.MoveToGrounded(x, y, z, yaw, pitch, true)
}

func (c *Client) MoveToGrounded(x, y, z float64, yaw, pitch float32, onGround bool) {
	c.T.Helper()
	var flags uint8
	if onGround {
		flags = 0x01
	}
	c.Send(protocol.IDPlayPositionAndRotation, func(b *protocol.Buffer) {
		b.PutF64(x)
		b.PutF64(y)
		b.PutF64(z)
		b.PutF32(yaw)
		b.PutF32(pitch)
		b.PutU8(flags)
	})
	was := c.pos
	c.pos = player.Position{X: x, Y: y, Z: z, Yaw: yaw, Pitch: ClampPitchForTest(pitch)}
	c.LastTeleport = c.pos
	dx, dy, dz := x-was.X, y-was.Y, z-was.Z
	if dx*dx+dy*dy+dz*dz > TeleportSizedMove*TeleportSizedMove {
		c.EndTick()
		c.EndTick()
	}
}

const TeleportSizedMove = 4

func (c *Client) EndTick() {
	c.T.Helper()
	c.Send(protocol.IDPlayClientTickEnd, func(*protocol.Buffer) {})
}

func ClampPitchForTest(pitch float32) float32 {
	return min(90, max(-90, pitch))
}

func (c *Client) SetCreativeSlot(slot int16, stack protocol.ItemStack) {
	c.T.Helper()
	c.Send(protocol.IDPlayCreativeSlot, func(b *protocol.Buffer) {
		b.PutI16(slot)
		PutUntrustedStack(b, stack)
	})
}

func PutUntrustedStack(b *protocol.Buffer, stack protocol.ItemStack) {
	if stack.Empty() {
		b.PutVarInt(0)
		return
	}
	b.PutVarInt(stack.Count)
	b.PutVarInt(stack.ItemID)
	components := UntrustedComponents(stack)
	b.PutVarInt(int32(len(components)))
	b.PutVarInt(0) // components to remove, of which these stacks carry none
	for _, component := range components {
		var value protocol.Buffer
		value.PutComponentData(stack, component)
		b.PutVarInt(component)
		b.PutVarInt(int32(value.Len()))
		b.PutRaw(value.Bytes())
	}
}

func UntrustedComponents(stack protocol.ItemStack) []int32 {
	var ids []int32
	if stack.Damage > 0 {
		ids = append(ids, protocol.DataComponentDamage)
	}
	if stack.Unbreakable {
		ids = append(ids, protocol.DataComponentUnbreakable)
	}
	if stack.CustomName != nil {
		ids = append(ids, protocol.DataComponentCustomName)
	}
	if len(stack.Enchantments) > 0 {
		ids = append(ids, protocol.DataComponentEnchantments)
	}
	if stack.RepairCost > 0 {
		ids = append(ids, protocol.DataComponentRepairCost)
	}
	if stack.GlintOverride != protocol.GlintUnset {
		ids = append(ids, protocol.DataComponentEnchantmentGlintOverride)
	}
	if len(stack.StoredEnchantments) > 0 {
		ids = append(ids, protocol.DataComponentStoredEnchantments)
	}
	if stack.Container != nil {
		ids = append(ids, protocol.DataComponentContainer)
	}
	for _, raw := range stack.Raw {
		ids = append(ids, raw.Type)
	}
	return ids
}

func (c *Client) PickBlock(x, y, z int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayPickItemFromBlock, func(b *protocol.Buffer) {
		b.PutPosition(x, y, z)
		b.PutBool(false) // include block data
	})
}

func (c *Client) AwaitPlay(packetID int32) []byte {
	c.T.Helper()
	for gotID, data := range c.Packets(ExpectTimeout) {
		if gotID == packetID {
			return data
		}
	}
	c.T.Fatalf("packet 0x%02X did not arrive within %s", packetID, ExpectTimeout)
	return nil
}

func (c *Client) Inventory() []protocol.ItemStack {
	c.T.Helper()

	r := protocol.NewReader(c.AwaitPlay(protocol.IDPlayContainerContent))
	r.ReadVarInt() // Window ID
	r.ReadVarInt() // State ID
	slots := make([]protocol.ItemStack, 0, r.ReadVarInt())
	for cap(slots) > len(slots) {
		stack, ok := r.ReadSlot()
		if !ok {
			c.T.Fatalf("slot %d did not read back", len(slots))
		}
		slots = append(slots, stack)
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("set container content: %v", err)
	}
	return slots
}

func FeedbackArgsForTest(key string, args []string) []protocol.Text {
	with := make([]protocol.Text, 0, len(args))
	for _, arg := range args {
		if key == "commands.setblock.success" {
			n, err := strconv.ParseInt(arg, 10, 64)
			if err != nil {
				panic(err)
			}
			with = append(with, protocol.Text{Number: &n})
			continue
		}
		with = append(with, protocol.Text{Text: arg})
	}
	switch key {
	case "commands.data.block.query", "commands.data.entity.query", "commands.data.storage.query":
		with[len(with)-1] = NBTArg(args[len(args)-1])
	}
	return with
}

func NBTArg(snbt string) protocol.Text {
	parsed, _, err := nbt.ParseValueTag(snbt)
	if err != nil {
		panic(err)
	}
	return command.PrettyNBTText(parsed, true)
}

func (c *Client) ExpectSayLineAs(t *testing.T, sender protocol.Text, message string) {
	t.Helper()
	want := SayPayload(sender, message)
	for id, data := range c.Packets(10 * time.Second) {
		if id != protocol.IDPlayDisguisedChat {
			continue
		}
		if !bytes.Equal(data, want) {
			t.Fatalf("say line = % X, want % X", data, want)
		}
		return
	}
	t.Fatal("the say line did not arrive within 10s")
}

func (c *Client) SetSettings(parts uint8, mainHand int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayClientInformation, func(b *protocol.Buffer) {
		b.PutString("en_GB")
		b.PutI8(4)     // render distance
		b.PutVarInt(0) // chat mode: enabled
		b.PutBool(true)
		b.PutU8(parts)
		b.PutVarInt(mainHand)
		b.PutBool(false) // no text filtering
		b.PutBool(true)  // allow server listings
		b.PutVarInt(0)   // all particles
	})
}

func ParseMetadataWithHand(t *testing.T, r *protocol.Reader) (flags uint8, pose int32, skinParts uint8, mainHand int32) {
	t.Helper()
	m, ok := ReadMetadata(r)
	if !ok {
		t.Fatal("entity metadata did not decode")
	}
	m.Only(t, protocol.MetadataIndexEntityFlags, protocol.MetadataIndexPose, protocol.MetadataIndexSkinParts, protocol.MetadataIndexMainHand)
	mainHand = -1
	if e := MetaOf(m, protocol.MetadataIndexMainHand); e != nil {
		mainHand = e.VarintVal
	}
	var fl, po, sk MetaEntry
	if e := MetaOf(m, protocol.MetadataIndexEntityFlags); e != nil {
		fl = *e
	}
	if e := MetaOf(m, protocol.MetadataIndexPose); e != nil {
		po = *e
	}
	if e := MetaOf(m, protocol.MetadataIndexSkinParts); e != nil {
		sk = *e
	}
	return fl.ByteVal, po.VarintVal, sk.ByteVal, mainHand
}

func (c *Client) Pos() player.Position { return c.pos }

func ConductConfig(t *testing.T, files map[string]string) *config.Config {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.EnableCodeOfConduct = true
	cfg.CodeOfConductDir = dir
	return cfg
}
