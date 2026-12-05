package entities

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestAMobWithATransmitRangeIsOnTheLocatorBar(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Keeper", servertest.OpsListing(t, "Keeper"))
	c.WatchWaypoints = true
	servertest.HoldTicks(t, srv)

	srv.SpawnMob("minecraft:pig", 5.5, 64, 0.5)
	var pig = srv.Mobs()[0]
	c.ChatCommand("attribute @e[type=minecraft:pig,limit=1] minecraft:waypoint_transmit_range base set 1000")

	isOp := func(op int32) func(id int32, data []byte) bool {
		return func(id int32, data []byte) bool {
			if id != protocol.IDPlayWaypoint {
				return false
			}
			r := protocol.NewReader(data)
			return r.ReadVarInt() == op && r.ReadBool() && r.ReadUUID().String() == pig.UUID
		}
	}
	waypoint := func(op int32) {
		t.Helper()
		if !c.ReadTicks(srv, 5, isOp(op)) {
			t.Fatalf("no waypoint operation %d for the pig within 5 ticks", op)
		}
	}
	once := func(op int32) {
		t.Helper()
		waypoint(op)
		c.ExpectNoneWithinTicks(srv, 1, isOp(op))
	}
	once(protocol.WaypointTrack)

	srv.SetGameRule("locator_bar", false)
	once(protocol.WaypointUntrack)
	srv.SetGameRule("locator_bar", true)
	once(protocol.WaypointTrack)
	c.ChatCommand("attribute Keeper minecraft:waypoint_receive_range base set 0")
	once(protocol.WaypointUntrack)
	c.ChatCommand("attribute Keeper minecraft:waypoint_receive_range base set 60000000")
	once(protocol.WaypointTrack)

	c.ChatCommand("waypoint modify @e[type=minecraft:pig,limit=1] color hex FF0000")
	waypoint(protocol.WaypointUntrack)
	waypoint(protocol.WaypointTrack)

	c.ChatCommand("data get entity @e[type=minecraft:pig,limit=1] locator_bar_icon.color")
	servertest.AwaitSystemChatSaying(t, c, "commands.data.entity.query")
	c.ChatCommand("waypoint list")
	var list []byte
	c.ReadTicks(srv, 20, func(id int32, data []byte) bool {
		if id == protocol.IDPlaySystemChat && bytes.Contains(data, []byte("commands.waypoint.list.success")) {
			list = data
			return true
		}
		return false
	})
	if !bytes.Contains(list, []byte("Pig")) {
		t.Errorf("the waypoint list = %q, want it to name the pig", list)
	}

	c.ChatCommand("attribute @e[type=minecraft:pig,limit=1] minecraft:waypoint_transmit_range base set 0")
	once(protocol.WaypointUntrack)
}

func TestAnArmorStandAndAMannequinAreWaypoints(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Keeper", servertest.OpsListing(t, "Keeper"))
	c.WatchWaypoints = true
	servertest.HoldTicks(t, srv)

	const standUUID = "00000001-0000-0002-0000-000300000004"
	c.ChatCommand("summon armor_stand 5.5 64 0.5 {UUID:[I;1,2,3,4],attributes:[{id:\"minecraft:waypoint_transmit_range\",base:100d}]}")
	c.ChatCommand("summon mannequin 7.5 64 0.5 {attributes:[{id:\"minecraft:waypoint_transmit_range\",base:0d}]}")
	if !c.ReadTicks(srv, 10, func(id int32, data []byte) bool {
		if id != protocol.IDPlayWaypoint {
			return false
		}
		r := protocol.NewReader(data)
		return r.ReadVarInt() == protocol.WaypointTrack && r.ReadBool() && r.ReadUUID().String() == standUUID
	}) {
		t.Fatal("no waypoint track packet for the armor stand")
	}

	c.ChatCommand("waypoint list")
	var list []byte
	c.ReadTicks(srv, 20, func(id int32, data []byte) bool {
		if id == protocol.IDPlaySystemChat && bytes.Contains(data, []byte("commands.waypoint.list.success")) {
			list = data
			return true
		}
		return false
	})
	if !bytes.Contains(list, []byte("Armor Stand")) || bytes.Contains(list, []byte("Mannequin")) {
		t.Errorf("the waypoint list = %q, want the armor stand only", list)
	}

	c.ChatCommand("waypoint modify @e[type=mannequin,limit=1] color red")
	servertest.AwaitSystemChatSaying(t, c, "commands.waypoint.modify.color")
	c.ChatCommand("data get entity @e[type=mannequin,limit=1] locator_bar_icon.color")
	servertest.AwaitSystemChatSaying(t, c, "commands.data.entity.query")
	c.ChatCommand("waypoint list")
	if !c.ReadTicks(srv, 20, func(id int32, data []byte) bool {
		return id == protocol.IDPlaySystemChat && bytes.Contains(data, []byte("Mannequin"))
	}) {
		t.Error("the waypoint list does not name the mannequin whose icon was modified")
	}
}
