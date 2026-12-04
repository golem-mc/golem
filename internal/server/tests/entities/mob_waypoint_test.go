package entities

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// A mob whose waypoint_transmit_range is above 0 is a transmitter on every
// player's locator bar, and untracks when the range drops back to 0.
// vanilla: LivingEntity.isTransmittingWaypoint, onAttributeUpdated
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
	// once also fails on a second send of the same operation one tick later.
	// It is not used where the next operation may arrive in that tick.
	once := func(op int32) {
		t.Helper()
		waypoint(op)
		c.ExpectNoneWithinTicks(srv, 1, isOp(op))
	}
	once(protocol.WaypointTrack)

	// The pig keeps transmitting while the bar is switched off or the
	// receiver's range is zeroed: one untrack, then one track on restoring.
	srv.SetGameRule("locator_bar", false)
	once(protocol.WaypointUntrack)
	srv.SetGameRule("locator_bar", true)
	once(protocol.WaypointTrack)
	c.ChatCommand("attribute Keeper minecraft:waypoint_receive_range base set 0")
	once(protocol.WaypointUntrack)
	c.ChatCommand("attribute Keeper minecraft:waypoint_receive_range base set 60000000")
	once(protocol.WaypointTrack)

	// A new icon arrives as an untrack and a track.
	c.ChatCommand("waypoint modify @e[type=minecraft:pig,limit=1] color hex FF0000")
	waypoint(protocol.WaypointUntrack)
	waypoint(protocol.WaypointTrack)

	// The icon is saved with the mob, and the mob is on /waypoint list.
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
