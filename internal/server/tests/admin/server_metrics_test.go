package admin

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func layTickHistory(srv *server.Server) {
	srv.StopTick()
	at := time.Now().Add(time.Hour)
	for range 16 * 60 * 20 {
		srv.RecordTick(at, at.Add(2*time.Millisecond))
		at = at.Add(50 * time.Millisecond)
	}
	for j := range 100 {
		srv.RecordTick(at, at.Add(time.Duration(j+1)*time.Millisecond))
		at = at.Add(100 * time.Millisecond)
	}
}

func TestTickQueryAnswersAsVanilla(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	layTickHistory(srv)

	c.ChatCommand("tick query")
	c.ExpectCommandFeedback("commands.tick.status.lagging")
	c.ExpectCommandFeedback("commands.tick.query.rate.running", "20.0", "50.5", "50.0")
	n := int64(100)
	c.ExpectCommandFeedbackText("commands.tick.query.percentiles",
		protocol.Text{Text: "51.0"}, protocol.Text{Text: "96.0"}, protocol.Text{Text: "100.0"},
		protocol.Text{Number: &n})
	c.Disconnect()
}

func TestPerformanceCommandsNeedAnOperator(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	_, c := servertest.Join(t, cfg, "Testificate")

	for _, cmd := range []string{"tick query", "tps", "mspt", "metrics"} {
		c.ChatCommand(cmd)
		data := c.ExpectPlay(protocol.IDPlaySystemChat)
		got, _ := protocol.ReadText(protocol.NewReader(data))
		if got.Translate != "command.unknown.command" && (len(got.Extra) == 0 || got.Extra[0].Translate != "command.unknown.command") {
			t.Errorf("/%s by a non-operator = %+v, want unknown command", cmd, got)
		}
		c.Settle()
	}
	c.Disconnect()
}

func TestDebugSamplesGoToSubscribedOperators(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, op := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	subscribe := func(c *servertest.Client, ids ...int32) {
		c.Send(protocol.IDPlayDebugSubscriptionRequest, func(b *protocol.Buffer) {
			b.PutVarInt(int32(len(ids)))
			for _, id := range ids {
				b.PutVarInt(id)
			}
		})
	}
	subscribe(op, protocol.DebugSubscriptionTickTime)

	var data []byte
	for id, d := range op.Packets(servertest.ExpectTimeout) {
		if id == protocol.IDPlayDebugSample {
			data = d
			break
		}
	}
	if data == nil {
		t.Fatalf("no debug sample within %s", servertest.ExpectTimeout)
	}
	r := protocol.NewReader(data)
	if n := r.ReadVarInt(); n != 4 {
		t.Fatalf("sample has %d longs, want vanilla's 4 TpsDebugDimensions", n)
	}
	var sample [4]int64
	for i := range sample {
		sample[i] = r.ReadI64()
	}
	sampleType := r.ReadVarInt()
	if err := r.Err(); err != nil || r.Remaining() != 0 || sampleType != protocol.DebugSampleTickTime {
		t.Fatalf("sample type %d, err %v, %d bytes left", sampleType, err, r.Remaining())
	}
	full, tick, tasks, idle := sample[0], sample[1], sample[2], sample[3]
	if full <= 0 || tick < 0 || tasks != 0 || idle != full-tick {
		t.Errorf("sample = %v, want the full cycle split into the tick and the idle rest", sample)
	}

	subscribe(op)
	op.Settle()
	op.ReadTicks(srv, 2, func(int32, []byte) bool { return false })
	op.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDebugSample))
	op.Disconnect()
}

func plantDebugStructureChunk(t *testing.T, level string, pos world.ChunkPos) {
	t.Helper()
	structures := nbt.Compound{
		"starts": nbt.Compound{
			"minecraft:desert_pyramid": nbt.Compound{
				"id":     nbt.String("minecraft:desert_pyramid"),
				"ChunkX": nbt.Int(pos.X),
				"ChunkZ": nbt.Int(pos.Z),
				"Children": nbt.List{
					Elem: nbt.TypeCompound,
					Items: []nbt.Tag{
						nbt.Compound{"BB": nbt.IntArray{0, 60, 0, 15, 70, 15}},
						nbt.Compound{"BB": nbt.IntArray{2, 61, 2, 10, 68, 10}},
					},
				},
			},
		},
	}
	root := nbt.Compound{
		"DataVersion": nbt.Int(4903),
		"Status":      nbt.String("minecraft:full"),
		"xPos":        nbt.Int(pos.X),
		"zPos":        nbt.Int(pos.Z),
		"structures":  structures,
		"sections": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{nbt.Compound{
			"Y": nbt.Byte(3),
			"block_states": nbt.Compound{"palette": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
				nbt.Compound{"Name": nbt.String("minecraft:stone")},
			}}},
		}}},
	}
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	if _, err := zw.Write(servertest.MustEncodeNBT(t, root)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	payload := compressed.Bytes()
	sectors := (5 + len(payload) + 4095) / 4096
	raw := make([]byte, 8192+sectors*4096)
	index := int((pos.X&31)+(pos.Z&31)*32) * 4
	binary.BigEndian.PutUint32(raw[index:], uint32(2<<8|sectors))
	binary.BigEndian.PutUint32(raw[8192:], uint32(len(payload)+1))
	raw[8196] = 2
	copy(raw[8197:], payload)
	regionDir := filepath.Join(level, "region")
	if err := os.MkdirAll(regionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(regionDir, fmt.Sprintf("r.%d.%d.mca", pos.X>>5, pos.Z>>5))
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDebugSubscriptionsDeliverPacketsToOpsOnly(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()
	cfg.ViewDistance = 2
	plantDebugStructureChunk(t, cfg.LevelName, world.ChunkPos{X: 0, Z: 0})

	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "DebugOp"))
	op := connect().Join("DebugOp")
	defer op.Disconnect()

	nonOp := connect().Join("DebugGuest")
	defer nonOp.Disconnect()

	subscribe := func(c *servertest.Client, ids ...int32) {
		c.Send(protocol.IDPlayDebugSubscriptionRequest, func(b *protocol.Buffer) {
			b.PutVarInt(int32(len(ids)))
			for _, id := range ids {
				b.PutVarInt(id)
			}
		})
	}

	allIDs := make([]int32, protocol.DebugSubscriptionCount)
	for i := range allIDs {
		allIDs[i] = int32(i)
	}
	subscribe(op, allIDs...)
	subscribe(nonOp, allIDs...)

	op.ChatCommand("setblock 2 64 2 minecraft:bell")
	op.ChatCommand("setblock 4 64 2 minecraft:beehive")
	op.ChatCommand("setblock 6 64 2 minecraft:sculk_sensor")
	op.ChatCommand("setblock 8 64 2 minecraft:redstone_wire")
	op.ChatCommand("setblock 9 64 2 minecraft:redstone_block")
	op.ChatCommand("summon minecraft:bee 2 65 2")
	op.ChatCommand(`summon minecraft:villager 4 65 2 {Brain:{memories:{"minecraft:meeting_point":{value:{dimension:"minecraft:overworld",pos:[I;2,64,2]}}}}}`)
	op.ChatCommand("summon minecraft:breeze 6 65 2")

	var (
		gotStructures   bool
		gotPOI          bool
		gotVillage      bool
		gotHive         bool
		gotListener     bool
		gotWire         bool
		gotIntersection bool
		gotNeighbor     bool
		gotGameEvent    bool
		gotBee          bool
		gotBrain        bool
		gotBreeze       bool
		gotGoals        bool
	)

	meetingID, _ := registry.PointOfInterestID("minecraft:meeting")
	op.ReadTicks(srv, 6, func(id int32, data []byte) bool {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlayDebugChunkValue:
			chunkPacked := r.ReadI64()
			cx, cz := int32(chunkPacked), int32(chunkPacked>>32)
			sub := r.ReadVarInt()
			present := r.ReadBool()
			if sub == protocol.DebugSubscriptionStructures && present && cx == 0 && cz == 0 {
				count := r.ReadVarInt()
				if count == 1 {
					minX, minY, minZ := r.ReadPosition()
					maxX, maxY, maxZ := r.ReadPosition()
					pieces := r.ReadVarInt()
					if minX == 0 && minY == 60 && minZ == 0 && maxX == 15 && maxY == 70 && maxZ == 15 && pieces == 2 {
						r.ReadPosition()
						r.ReadPosition()
						firstStart := r.ReadBool()
						r.ReadPosition()
						r.ReadPosition()
						secondStart := r.ReadBool()
						if firstStart && !secondStart && r.Err() == nil && r.Remaining() == 0 {
							gotStructures = true
						}
					}
				}
			}
		case protocol.IDPlayDebugBlockValue:
			bx, by, bz := r.ReadPosition()
			sub := r.ReadVarInt()
			present := r.ReadBool()
			if !present {
				return false
			}
			switch sub {
			case protocol.DebugSubscriptionPOIs:
				px, py, pz := r.ReadPosition()
				poiType := r.ReadVarInt()
				free := r.ReadVarInt()
				if bx == 2 && by == 64 && bz == 2 && px == 2 && py == 64 && pz == 2 && poiType == meetingID && (free == 31 || free == 32) && r.Err() == nil && r.Remaining() == 0 {
					gotPOI = true
				}
			case protocol.DebugSubscriptionVillageSections:
				if r.Err() == nil && r.Remaining() == 0 {
					gotVillage = true
				}
			case protocol.DebugSubscriptionBeeHives:
				blk := r.ReadVarInt()
				occ := r.ReadVarInt()
				honey := r.ReadVarInt()
				sedated := r.ReadBool()
				if bx == 4 && by == 64 && bz == 2 && blk == int32(registry.BlockBeehive) && occ == 0 && honey == 0 && !sedated && r.Err() == nil && r.Remaining() == 0 {
					gotHive = true
				}
			case protocol.DebugSubscriptionGameEventListeners:
				radius := r.ReadVarInt()
				if bx == 6 && by == 64 && bz == 2 && radius == 8 && r.Err() == nil && r.Remaining() == 0 {
					gotListener = true
				}
			case protocol.DebugSubscriptionRedstoneWireOrientations:
				_ = r.ReadVarInt()
				if bx == 8 && by == 64 && bz == 2 && r.Err() == nil && r.Remaining() == 0 {
					gotWire = true
				}
			case protocol.DebugSubscriptionEntityBlockIntersections:
				kind := r.ReadVarInt()
				if kind >= 0 && kind <= 2 && r.Err() == nil && r.Remaining() == 0 {
					gotIntersection = true
				}
			}
		case protocol.IDPlayDebugEntityValue:
			_ = r.ReadVarInt()
			sub := r.ReadVarInt()
			present := r.ReadBool()
			if !present {
				return false
			}
			switch sub {
			case protocol.DebugSubscriptionBees:
				if r.ReadBool() {
					r.ReadPosition()
				}
				if r.ReadBool() {
					r.ReadPosition()
				}
				_ = r.ReadVarInt()
				n := r.ReadVarInt()
				for range n {
					r.ReadPosition()
				}
				if r.Err() == nil && r.Remaining() == 0 {
					gotBee = true
				}
			case protocol.DebugSubscriptionBrains:
				_ = r.ReadString(32767)
				_ = r.ReadString(32767)
				_ = r.ReadI32()
				_ = r.ReadF32()
				_ = r.ReadF32()
				_ = r.ReadString(32767)
				_ = r.ReadBool()
				_ = r.ReadI32()
				for range 4 {
					n := r.ReadVarInt()
					for range n {
						_ = r.ReadString(32767)
					}
				}
				for range 2 {
					n := r.ReadVarInt()
					for range n {
						r.ReadPosition()
					}
				}
				if r.Err() == nil && r.Remaining() == 0 {
					gotBrain = true
				}
			case protocol.DebugSubscriptionBreezes:
				if r.ReadBool() {
					_ = r.ReadVarInt()
				}
				if r.ReadBool() {
					r.ReadPosition()
				}
				if r.Err() == nil && r.Remaining() == 0 {
					gotBreeze = true
				}
			case protocol.DebugSubscriptionGoalSelectors:
				n := r.ReadVarInt()
				for range n {
					_ = r.ReadVarInt()
					_ = r.ReadBool()
					_ = r.ReadString(255)
				}
				if r.Err() == nil && r.Remaining() == 0 {
					gotGoals = true
				}
			}
		case protocol.IDPlayDebugEvent:
			sub := r.ReadVarInt()
			switch sub {
			case protocol.DebugSubscriptionNeighborUpdates:
				r.ReadPosition()
				if r.Err() == nil && r.Remaining() == 0 {
					gotNeighbor = true
				}
			case protocol.DebugSubscriptionGameEvents:
				evID := r.ReadVarInt()
				_, _, _ = r.ReadF64(), r.ReadF64(), r.ReadF64()
				if evID >= 0 && r.Err() == nil && r.Remaining() == 0 {
					gotGameEvent = true
				}
			}
		}
		return gotStructures && gotPOI && gotVillage && gotHive && gotListener &&
			gotWire && gotIntersection && gotNeighbor && gotGameEvent &&
			gotBee && gotBrain && gotBreeze && gotGoals
	})

	for _, check := range []struct {
		name string
		got  bool
	}{
		{"structures", gotStructures},
		{"pois", gotPOI},
		{"village_sections", gotVillage},
		{"bee_hives", gotHive},
		{"game_event_listeners", gotListener},
		{"redstone_wire_orientations", gotWire},
		{"entity_block_intersections", gotIntersection},
		{"neighbor_updates", gotNeighbor},
		{"game_events", gotGameEvent},
		{"bees", gotBee},
		{"brains", gotBrain},
		{"breezes", gotBreeze},
		{"goal_selectors", gotGoals},
	} {
		if !check.got {
			t.Errorf("op did not receive valid %s debug packet", check.name)
		}
	}

	nonOp.ExpectNoneWithinTicks(srv, 4, func(id int32, _ []byte) bool {
		return id == protocol.IDPlayDebugBlockValue ||
			id == protocol.IDPlayDebugChunkValue ||
			id == protocol.IDPlayDebugEntityValue ||
			id == protocol.IDPlayDebugEvent ||
			id == protocol.IDPlayDebugSample
	})
}
