package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: Entity.refreshDimensions, Entity.fudgePositionAfterSizeChange keep
// the old centre as a loaded scale attribute grows the box: 120 + 2.375/2 -
// 3.5625/2 = 119.40625.
func TestASummonedScaledCamelKeepsItsCentre(t *testing.T) {
	t.Parallel()
	const name = "CamelScale"
	srv, c, _ := servertest.JoinAs(t, goatRotationConfig(), name, servertest.OpsListing(t, name))
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	c.ChatCommand(`summon minecraft:camel 4.5 120 0.5 {Age:0,NoAI:1b,NoGravity:1b,attributes:[{id:"minecraft:scale",base:1.5d}]}`)
	camel, _ := registry.EntityTypeID("minecraft:camel")
	var y float64
	if !c.ReadTicks(srv, 10, func(id int32, data []byte) bool {
		if id != protocol.IDPlaySpawnEntity {
			return false
		}
		typ, e, _, _ := servertest.ReadSpawnEntity(t, data)
		y = e.Y
		return typ == camel
	}) {
		t.Fatal("no camel spawned")
	}
	if y != 119.40625 {
		t.Fatalf("camel Y %v, want 119.40625", y)
	}
}
