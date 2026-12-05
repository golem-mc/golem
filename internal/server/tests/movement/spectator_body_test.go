package movement

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

type bodyTraffic struct{ spawns, removals int }

func settleBodies(c *servertest.Client, id int32) bodyTraffic {
	c.T.Helper()
	var seen bodyTraffic
	c.SettleAndCollect(func(packetID int32, data []byte) {
		r := protocol.NewReader(data)
		switch packetID {
		case protocol.IDPlaySpawnEntity:
			if r.ReadVarInt() == id {
				seen.spawns++
			}
		case protocol.IDPlayRemoveEntities:
			n := r.ReadVarInt()
			for range n {
				if r.ReadVarInt() == id {
					seen.removals++
				}
			}
		}
	})
	return seen
}

func switchMode(t *testing.T, srv *server.Server, op *servertest.Client, name, mode string, want int32) {
	t.Helper()
	op.ChatCommand("gamemode " + mode + " " + name)
	op.SettleKeeping()
	if srv.PlayerGameMode(name) != want {
		t.Fatal("the game mode switch applies")
	}
	srv.RunTick()
}

func TestASpectatorsBodyLeavesSurvivalViewers(t *testing.T) {
	t.Parallel()
	srv, op, guest, guestID := servertest.StartExecuteWorldForTwo(t, "Operator", "Guest")
	srv.StopTick()
	guest.Settle()

	switchMode(t, srv, op, "Guest", "spectator", protocol.GameModeSpectator)
	if got := settleBodies(op, guestID); got.removals != 1 || got.spawns != 0 {
		t.Errorf("after the switch to spectator the viewer saw %+v, want one removal", got)
	}

	switchMode(t, srv, op, "Guest", "survival", protocol.GameModeSurvival)
	if got := settleBodies(op, guestID); got.spawns != 1 || got.removals != 0 {
		t.Errorf("after the switch back the viewer saw %+v, want one spawn", got)
	}
}

func TestASpectatorViewerSeesSurvivalBodies(t *testing.T) {
	t.Parallel()
	srv, op, guest, guestID := servertest.StartExecuteWorldForTwo(t, "Operator", "Guest")
	srv.StopTick()
	guest.Settle()

	switchMode(t, srv, op, "Operator", "spectator", protocol.GameModeSpectator)
	if got := settleBodies(op, guestID); got != (bodyTraffic{}) {
		t.Errorf("the spectator viewer saw %+v of a survival body, want nothing", got)
	}
}
