package network

import (
	"iter"
	"math"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/google/uuid"
)

type waypointPacket struct {
	operation int32
	id        uuid.UUID
	style     string
	colored   bool
	kind      int32
	x, y, z   int32
	angle     float32
}

func parseWaypoint(t *testing.T, data []byte) waypointPacket {
	t.Helper()
	r := protocol.NewReader(data)
	wp := waypointPacket{operation: r.ReadVarInt()}
	if !r.ReadBool() {
		t.Fatal("the waypoint's identifier is a string, want a UUID")
	}
	wp.id = r.ReadUUID()
	wp.style = r.ReadString(32767)
	wp.colored = r.ReadBool()
	if wp.colored {
		for range 3 {
			r.ReadU8() // red, green, blue
		}
	}
	switch wp.kind = r.ReadVarInt(); wp.kind {
	case protocol.WaypointTypeEmpty:
	case protocol.WaypointTypeVec3i:
		wp.x, wp.y, wp.z = r.ReadVarInt(), r.ReadVarInt(), r.ReadVarInt()
	case protocol.WaypointTypeChunk:
		wp.x, wp.z = r.ReadVarInt(), r.ReadVarInt()
	case protocol.WaypointTypeAzimuth:
		wp.angle = r.ReadF32()
	default:
		t.Fatalf("waypoint of unknown type %d", wp.kind)
	}
	if err := r.Err(); err != nil {
		t.Fatalf("waypoint packet: %v", err)
	}
	if r.Remaining() != 0 {
		t.Errorf("waypoint packet has %d bytes left over", r.Remaining())
	}
	return wp
}

func (wp waypointPacket) at(x, y, z int32) bool {
	return wp.x == x && wp.y == y && wp.z == z
}

type blockCell struct{ x, y, z int32 }

func blockOf(pos player.Position) blockCell {
	return blockCell{int32(math.Floor(pos.X)), int32(math.Floor(pos.Y)), int32(math.Floor(pos.Z))}
}

func waypointPackets(c *servertest.Client, d time.Duration) iter.Seq2[int32, []byte] {
	return func(yield func(int32, []byte) bool) {
		c.T.Helper()
		backlog := c.WaypointBacklog
		c.WaypointBacklog = nil
		for i, p := range backlog {
			if !yield(p.Id, p.Data) {
				c.WaypointBacklog = append(backlog[i+1:], c.WaypointBacklog...)
				return
			}
		}
		c.WatchWaypoints = true
		defer func() { c.WatchWaypoints = false }()
		for id, data := range c.Packets(d) {
			if !yield(id, data) {
				return
			}
		}
	}
}

func trackWaypoint(t *testing.T, c *servertest.Client, id uuid.UUID, operation int32) waypointPacket {
	t.Helper()
	for packetID, data := range waypointPackets(c, servertest.ExpectTimeout) {
		t.Helper()
		if packetID != protocol.IDPlayWaypoint {
			continue
		}
		wp := parseWaypoint(t, data)
		if wp.id != id {
			continue
		}
		if wp.operation != operation {
			t.Errorf("waypoint operation = %d, want %d", wp.operation, operation)
		}
		if wp.style != "minecraft:default" {
			t.Errorf("waypoint style = %q, want the default", wp.style)
		}
		if wp.colored {
			t.Error("waypoint carried a colour, want none")
		}
		return wp
	}
	t.Fatalf("no %d waypoint for %s arrived within %s", operation, id, servertest.ExpectTimeout)
	return waypointPacket{}
}

func expectNoWaypoint(t *testing.T, c *servertest.Client, window time.Duration, id uuid.UUID) {
	t.Helper()
	for packetID, data := range waypointPackets(c, window) {
		t.Helper()
		if packetID != protocol.IDPlayWaypoint {
			continue
		}
		if got := parseWaypoint(t, data); got.id == id {
			t.Fatalf("a waypoint for %s arrived, want the bar to hold none", id)
		}
	}
}

func TestPlayersAppearOnEachOthersLocatorBars(t *testing.T) {
	t.Parallel()
	_, connect := servertest.Start(t, servertest.BlockTestConfig())

	watcher := connect().Join("Watcher")
	watcher.Settle()

	mover := connect().Join("Mover")
	moverID := protocol.OfflineUUID("Mover")
	watcherID := protocol.OfflineUUID("Watcher")

	moverStart := mover.LastTeleport
	watcherStart := watcher.LastTeleport
	moverAt := blockOf(moverStart)
	watcherAt := blockOf(watcherStart)

	wp := trackWaypoint(t, watcher, moverID, protocol.WaypointTrack)
	if wp.kind != protocol.WaypointTypeVec3i {
		t.Fatalf("the watcher's waypoint is of type %d, want a position", wp.kind)
	}
	if !wp.at(moverAt.x, moverAt.y, moverAt.z) {
		t.Errorf("the mover's waypoint points at (%d, %d, %d), want the block they stand on (%d, %d, %d)",
			wp.x, wp.y, wp.z, moverAt.x, moverAt.y, moverAt.z)
	}
	wp = trackWaypoint(t, mover, watcherID, protocol.WaypointTrack)
	if wp.kind != protocol.WaypointTypeVec3i {
		t.Fatalf("the watcher's waypoint is of type %d, want a position", wp.kind)
	}
	if !wp.at(watcherAt.x, watcherAt.y, watcherAt.z) {
		t.Errorf("the watcher's waypoint points at (%d, %d, %d), want the block they stand on (%d, %d, %d)",
			wp.x, wp.y, wp.z, watcherAt.x, watcherAt.y, watcherAt.z)
	}

	mover.MoveToGround(moverStart.X+1, moverStart.Y, moverStart.Z, true)
	wp = trackWaypoint(t, watcher, moverID, protocol.WaypointUpdate)
	if wp.kind != protocol.WaypointTypeVec3i {
		t.Fatalf("the update is of type %d, want a position", wp.kind)
	}
	if !wp.at(moverAt.x+1, moverAt.y, moverAt.z) {
		t.Errorf("the update points at (%d, %d, %d), want one block east of the track's (%d, %d, %d)",
			wp.x, wp.y, wp.z, moverAt.x+1, moverAt.y, moverAt.z)
	}

	mover.MoveToGround(moverStart.X+5, moverStart.Y, moverStart.Z, true)
	wp = trackWaypoint(t, watcher, moverID, protocol.WaypointTrack)
	if wp.kind != protocol.WaypointTypeVec3i {
		t.Fatalf("the re-track is of type %d, want a position", wp.kind)
	}
	if !wp.at(moverAt.x+5, moverAt.y, moverAt.z) {
		t.Errorf("the re-track points at (%d, %d, %d), want five blocks east of the track's (%d, %d, %d)",
			wp.x, wp.y, wp.z, moverAt.x+5, moverAt.y, moverAt.z)
	}
}

func TestAWaypointIsBlockFormInsideTheReceiversViewAndChunkFormOutside(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")
	watcher.Settle()
	mover := connect().Join("Mover")
	moverID := protocol.OfflineUUID("Mover")
	watcher.WatchWaypoints = true
	servertest.HoldTicks(t, srv)

	view := int32(config.MinDistance)
	moveTo := func(chunkX int32) waypointPacket {
		t.Helper()
		x := chunkX*16 + 8
		mover.MoveToGround(float64(x)+0.5, mover.LastTeleport.Y, 0.5, true)
		mover.Settle()
		var got waypointPacket
		if !watcher.ReadTicks(srv, 1, func(id int32, data []byte) bool {
			if id != protocol.IDPlayWaypoint {
				return false
			}
			wp := parseWaypoint(t, data)
			if wp.id != moverID || wp.operation != protocol.WaypointTrack {
				return false
			}
			if wp.kind == protocol.WaypointTypeChunk && wp.x != chunkX {
				return false
			}
			if wp.kind == protocol.WaypointTypeVec3i && wp.x != x {
				return false
			}
			got = wp
			return true
		}) {
			t.Fatalf("no waypoint track for the mover at chunk %d within a tick", chunkX)
		}
		return got
	}

	if wp := moveTo(view); wp.kind != protocol.WaypointTypeVec3i {
		t.Errorf("the waypoint at the view's edge is of type %d, want the block form", wp.kind)
	}
	wp := moveTo(view + 1)
	if wp.kind != protocol.WaypointTypeChunk {
		t.Fatalf("the waypoint just past the view is of type %d, want the chunk form", wp.kind)
	}
	if wp.x != view+1 || wp.z != 0 {
		t.Errorf("the chunk waypoint names (%d, %d), want (%d, 0)", wp.x, wp.z, view+1)
	}
}

func TestLocatorBarUsesTheReceiversChunkTrackingView(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = 4
	srv, connect := servertest.Start(t, cfg)
	srv.SetGameRule("locator_bar", false)
	watcher := connect().Join("Watcher")
	watcher.WatchWaypoints = true
	diagonal := connect().Join("Diagonal")
	axis := connect().Join("Axis")
	servertest.HoldTicks(t, srv)

	diagonal.MoveToGround(64.5, 64, 64.5, true)
	axis.MoveToGround(64.5, 64, 0.5, true)
	diagonal.Settle()
	axis.Settle()
	srv.SetGameRule("locator_bar", true)

	want := map[uuid.UUID]waypointPacket{
		protocol.OfflineUUID("Diagonal"): {kind: protocol.WaypointTypeChunk, x: 4, z: 4},
		protocol.OfflineUUID("Axis"):     {kind: protocol.WaypointTypeVec3i, x: 64, y: 64},
	}
	if !watcher.ReadTicks(srv, 5, func(id int32, data []byte) bool {
		if id != protocol.IDPlayWaypoint {
			return false
		}
		got := parseWaypoint(t, data)
		expect, ok := want[got.id]
		if !ok {
			return false
		}
		if got.operation != protocol.WaypointTrack || got.kind != expect.kind || !got.at(expect.x, expect.y, expect.z) {
			t.Errorf("waypoint for %s = operation %d, form %d at (%d, %d, %d), want track in form %d at (%d, %d, %d)",
				got.id, got.operation, got.kind, got.x, got.y, got.z, expect.kind, expect.x, expect.y, expect.z)
		}
		delete(want, got.id)
		return len(want) == 0
	}) {
		t.Fatalf("missing waypoint tracks after 5 ticks: %v", want)
	}
}

func TestLocatorBarSettlesPairsWithOneOrTwoMovingPlayers(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, first := servertest.Join(t, cfg, "First", func(srv *server.Server) {
		srv.SetGameRule("locator_bar", false)
		servertest.FreezeUntilHeld(t, srv)
	})
	stationary := servertest.DialServer(t, srv).Join("Stationary")
	second := servertest.DialServer(t, srv).Join("Second")
	servertest.HoldTicks(t, srv)

	move := func(client *servertest.Client, x, z float64) {
		t.Helper()
		client.MoveToGround(x, client.LastTeleport.Y, z, true)
		client.Settle()
	}
	move(first, 15.5, 0.5)
	move(stationary, 48.5, 0.5)
	move(second, 20.5, 0.5)
	srv.SetGameRule("locator_bar", true)
	servertest.RunTicks(t, srv, 1)
	clients := []*servertest.Client{first, stationary, second}
	for _, client := range clients {
		client.WatchWaypoints = true
		client.Settle()
	}

	firstID, stationaryID, secondID := protocol.OfflineUUID("First"), protocol.OfflineUUID("Stationary"), protocol.OfflineUUID("Second")
	y := blockOf(first.LastTeleport).y
	block := func(id uuid.UUID, op, x, z int32) waypointPacket {
		return waypointPacket{id: id, operation: op, kind: protocol.WaypointTypeVec3i, style: "minecraft:default", x: x, y: y, z: z}
	}
	untrack := func(id uuid.UUID) waypointPacket {
		return waypointPacket{id: id, operation: protocol.WaypointUntrack, kind: protocol.WaypointTypeEmpty, style: "minecraft:default"}
	}
	checkTick := func(phase string, want ...[]waypointPacket) {
		t.Helper()
		servertest.RunTicks(t, srv, 1)
		for i, client := range clients {
			var got []waypointPacket
			client.ReadTicks(srv, 0, func(id int32, data []byte) bool {
				if id == protocol.IDPlayWaypoint {
					got = append(got, parseWaypoint(t, data))
				}
				return false
			})
			if len(got) == 2 && len(want[i]) == 2 && got[0].id == want[i][1].id {
				slices.Reverse(got)
			}
			if !slices.Equal(got, want[i]) {
				t.Errorf("%s receiver %d got %+v, want %+v", phase, i, got, want[i])
			}
		}
	}

	move(first, 16.5, 0.5)
	checkTick("one mover",
		[]waypointPacket{block(stationaryID, protocol.WaypointTrack, 48, 0)},
		[]waypointPacket{{id: firstID, operation: protocol.WaypointUpdate, kind: protocol.WaypointTypeChunk, style: "minecraft:default", x: 1}},
		[]waypointPacket{block(firstID, protocol.WaypointUpdate, 16, 0)},
	)

	move(first, 16.5, 1.5)
	move(second, 20.5, 1.5)
	checkTick("two movers",
		[]waypointPacket{block(secondID, protocol.WaypointUpdate, 20, 1)},
		[]waypointPacket{block(firstID, protocol.WaypointTrack, 16, 1), block(secondID, protocol.WaypointUpdate, 20, 1)},
		[]waypointPacket{block(firstID, protocol.WaypointUpdate, 16, 1)},
	)

	srv.SetGameRule("locator_bar", false)
	checkTick("rule off",
		[]waypointPacket{untrack(stationaryID), untrack(secondID)},
		[]waypointPacket{untrack(firstID), untrack(secondID)},
		[]waypointPacket{untrack(firstID), untrack(stationaryID)},
	)
	srv.SetGameRule("locator_bar", true)
	checkTick("rule on",
		[]waypointPacket{block(stationaryID, protocol.WaypointTrack, 48, 0), block(secondID, protocol.WaypointTrack, 20, 1)},
		[]waypointPacket{block(firstID, protocol.WaypointTrack, 16, 1), block(secondID, protocol.WaypointTrack, 20, 1)},
		[]waypointPacket{block(firstID, protocol.WaypointTrack, 16, 1), block(stationaryID, protocol.WaypointTrack, 48, 0)},
	)
	checkTick("idle", nil, nil, nil)
}

func TestTheLocatorBarRuleTakesWaypointsOffAndBack(t *testing.T) {
	t.Parallel()
	srv, op := servertest.Join(t, servertest.BlockTestConfig(), "Op", servertest.OpsListing(t, "Op"))
	op.Settle()

	mover := servertest.DialServer(t, srv).Join("Mover")
	moverID := protocol.OfflineUUID("Mover")
	opID := protocol.OfflineUUID("Op")
	opStart, moverStart := op.LastTeleport, mover.LastTeleport

	trackWaypoint(t, op, moverID, protocol.WaypointTrack)
	trackWaypoint(t, mover, opID, protocol.WaypointTrack)
	servertest.HoldTicks(t, srv)

	op.ChatCommand("gamerule locator_bar false")
	servertest.AwaitCommandFeedback(t, op, "commands.gamerule.set", "locator_bar", "false")
	servertest.RunTicks(t, srv, 1)

	wp := trackWaypoint(t, op, moverID, protocol.WaypointUntrack)
	if wp.kind != protocol.WaypointTypeEmpty {
		t.Errorf("the untrack is of type %d, want the empty entry", wp.kind)
	}
	wp = trackWaypoint(t, mover, opID, protocol.WaypointUntrack)
	if wp.kind != protocol.WaypointTypeEmpty {
		t.Errorf("the untrack is of type %d, want the empty entry", wp.kind)
	}

	clients := []*servertest.Client{op, mover}
	for _, c := range clients {
		c.WatchWaypoints = true
	}
	const offTicks = 5
	for tick := 1; tick <= offTicks; tick++ {
		op.MoveToGround(opStart.X, opStart.Y, opStart.Z+float64(tick), true)
		mover.MoveToGround(moverStart.X+float64(tick), moverStart.Y, moverStart.Z, true)
		for _, c := range clients {
			c.SettleKeeping()
		}
		servertest.RunTicks(t, srv, 1)
		for i, c := range clients {
			c.ReadTicks(srv, 0, func(id int32, data []byte) bool {
				if id == protocol.IDPlayWaypoint {
					t.Errorf("disabled tick %d, receiver %d got waypoint %+v", tick, i, parseWaypoint(t, data))
				}
				return false
			})
		}
	}

	op.ChatCommand("gamerule locator_bar true")
	servertest.AwaitCommandFeedback(t, op, "commands.gamerule.set", "locator_bar", "true")
	servertest.RunTicks(t, srv, 1)

	opAt, moverAt := blockOf(opStart), blockOf(moverStart)
	opAt.z += offTicks
	moverAt.x += offTicks
	for _, check := range []struct {
		receiver *servertest.Client
		id       uuid.UUID
		want     blockCell
	}{
		{op, moverID, moverAt},
		{mover, opID, opAt},
	} {
		wp := trackWaypoint(t, check.receiver, check.id, protocol.WaypointTrack)
		if wp.kind != protocol.WaypointTypeVec3i || !wp.at(check.want.x, check.want.y, check.want.z) {
			t.Errorf("re-track for %s has form %d at (%d, %d, %d), want block position %+v",
				check.id, wp.kind, wp.x, wp.y, wp.z, check.want)
		}
	}
}

func TestAWaypointUntracksWhenItsPlayerCrossesDimensions(t *testing.T) {
	srv, connect := servertest.Start(t, servertest.MobTestConfig())

	watcher := connect().Join("Watcher")
	watcher.Settle()

	traveller := connect().Join("Traveller")
	travellerID := protocol.OfflineUUID("Traveller")
	trackWaypoint(t, watcher, travellerID, protocol.WaypointTrack)

	watcherID := protocol.OfflineUUID("Watcher")
	trackWaypoint(t, traveller, watcherID, protocol.WaypointTrack)

	srv.MovePlayerToDimension("Traveller", world.NetherName, 8, 40, 8)
	traveller.Settle()
	trackWaypoint(t, watcher, travellerID, protocol.WaypointUntrack)
	trackWaypoint(t, traveller, watcherID, protocol.WaypointUntrack)

	srv.MovePlayerToDimension("Traveller", world.DimensionName, 0.5, 64, 0.5)
	wp := trackWaypoint(t, watcher, travellerID, protocol.WaypointTrack)
	if wp.kind != protocol.WaypointTypeVec3i {
		t.Fatalf("the returning waypoint is of type %d, want a position", wp.kind)
	}
	if !wp.at(0, 64, 0) {
		t.Errorf("the returning waypoint points at (%d, %d, %d), want the arrival (0, 64, 0)",
			wp.x, wp.y, wp.z)
	}
}

func TestSpectatorPlayersSendNoWaypoints(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig(), servertest.OpsListing(t, "Op"))

	op := connect().Join("Op")
	op.Settle()

	mover := connect().Join("Mover")
	moverID := protocol.OfflineUUID("Mover")
	opID := protocol.OfflineUUID("Op")
	moverStart := mover.LastTeleport
	moverAt := blockOf(moverStart)

	trackWaypoint(t, op, moverID, protocol.WaypointTrack)
	trackWaypoint(t, mover, opID, protocol.WaypointTrack)

	op.ChatCommand("gamemode spectator Mover")
	op.SettleKeeping()
	if srv.PlayerGameMode("Mover") != protocol.GameModeSpectator {
		t.Fatal("the switch to spectator applies")
	}
	trackWaypoint(t, op, moverID, protocol.WaypointUntrack)

	op.ChatCommand("gamemode spectator Op")
	op.SettleKeeping()
	if srv.PlayerGameMode("Op") != protocol.GameModeSpectator {
		t.Fatal("the op's switch to spectator applies")
	}
	wp := trackWaypoint(t, op, moverID, protocol.WaypointTrack)
	if !wp.at(moverAt.x, moverAt.y, moverAt.z) {
		t.Errorf("the waypoint the spectate pairs points at (%d, %d, %d), want the mover's block (%d, %d, %d)",
			wp.x, wp.y, wp.z, moverAt.x, moverAt.y, moverAt.z)
	}
	mover.MoveToGround(moverStart.X+5, moverStart.Y, moverStart.Z, true)
	wp = trackWaypoint(t, op, moverID, protocol.WaypointTrack)
	if !wp.at(moverAt.x+5, moverAt.y, moverAt.z) {
		t.Errorf("the waypoint during the spectate points at (%d, %d, %d), want where the step landed (%d, %d, %d)",
			wp.x, wp.y, wp.z, moverAt.x+5, moverAt.y, moverAt.z)
	}

	op.ChatCommand("gamemode survival Mover")
	op.SettleKeeping()
	if srv.PlayerGameMode("Mover") != protocol.GameModeSurvival {
		t.Fatal("the switch back to survival applies")
	}
	expectNoWaypoint(t, op, 500*time.Millisecond, moverID)
}

func teleportTo(t *testing.T, c *servertest.Client, name string, x, y, z float64) {
	t.Helper()
	coords := []string{strconv.FormatFloat(x, 'f', 6, 64), strconv.FormatFloat(y, 'f', 6, 64), strconv.FormatFloat(z, 'f', 6, 64)}
	c.ChatCommand("tp @s " + coords[0] + " " + coords[1] + " " + coords[2])
	servertest.AwaitCommandFeedbackText(t, c, "commands.teleport.success.location.single",
		servertest.PlayerDisplayComponent(name),
		protocol.Text{Text: coords[0]}, protocol.Text{Text: coords[1]}, protocol.Text{Text: coords[2]})
	servertest.ExpectTeleport(t, c)
	c.MoveToGround(x, y, z, true)
}
