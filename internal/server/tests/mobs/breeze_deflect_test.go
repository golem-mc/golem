package mobs

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

func breezeAhead(t *testing.T, name string) (*server.Server, *servertest.Client, int32) {
	t.Helper()
	srv, c := servertest.Join(t, servertest.BowTestConfig(), name, servertest.OpsListing(t, name))
	c.ChatCommand(`summon minecraft:breeze 8.5 64 4.5 {NoAI:1b}`)
	return srv, c, c.AwaitSpawn(protocol.EntityTypeBreeze).EntityID
}

func breezeHealth(t *testing.T, srv *server.Server, id int32) float64 {
	t.Helper()
	hp, ok := srv.MobHealth(id)
	if !ok {
		t.Fatal("the breeze is gone")
	}
	return hp
}

func TestAnArrowTurnsBackOffABreeze(t *testing.T) {
	t.Parallel()
	srv, c, breeze := breezeAhead(t, "Archer")
	c.ChatCommand(`summon minecraft:arrow 4.5 64.9 4.5 {Motion:[1.5d,0d,0d],NoGravity:1b}`)
	c.AwaitSpawn(protocol.EntityTypeArrow)

	heard := c.ReadTicks(srv, 20, func(id int32, data []byte) bool {
		return id == protocol.IDPlayEntitySoundEffect && servertest.SoundIs(data, "minecraft:entity.breeze.deflect")
	})
	if !heard {
		t.Error("no entity.breeze.deflect within 20 ticks")
	}
	if hp := breezeHealth(t, srv, breeze); hp != 30 {
		t.Errorf("the breeze's health = %v, want 30: an arrow is turned back, not taken", hp)
	}
	arrows := srv.ArrowsInDimension(world.DimensionName)
	if len(arrows) != 1 {
		t.Fatalf("%d arrows fly, want the one turned back", len(arrows))
	}
	if vx := arrows[0].VX; vx > -0.75*math.Pow(0.99, 25) || vx < -0.75 {
		t.Errorf("the arrow flies %v along x, want its 1.5 reversed and halved", vx)
	}
}
