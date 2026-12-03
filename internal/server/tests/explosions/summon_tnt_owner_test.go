package explosions

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// vanilla: PrimedTnt.getOwner, DamageSources.explosion
func TestSummonedTNTCreditsItsOwner(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.HostileTestConfig())
	ownerID := connect().JoinAs("Owner")
	victim := connect()
	victimID := victim.JoinAs("Bystander")
	servertest.HoldTicks(t, srv)

	tag := nbt.Compound{
		"fuse":  nbt.Short(2),
		"owner": nbt.UUIDToIntArray(protocol.OfflineUUID("Owner")),
	}
	srv.RunLine("summon minecraft:tnt 4.5 64 0.5 " + nbt.Stringify(tag))

	var tntID int32
	if !victim.ReadTicks(srv, 10, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlaySpawnEntity:
			if eid, kind := spawnEntityHead(data); kind == protocol.EntityTypeTnt {
				tntID = eid
			}
		case protocol.IDPlayDamageEvent:
			r := protocol.NewReader(data)
			if r.ReadVarInt() != victimID {
				return false
			}
			if tntID == 0 {
				t.Fatal("the bystander was hurt before seeing the summoned TNT")
			}
			if got, want := r.ReadVarInt(), registry.MustID("minecraft:damage_type", "minecraft:player_explosion"); got != want {
				t.Errorf("damage type = %d, want player_explosion (%d)", got, want)
			}
			if got := r.ReadVarInt(); got != ownerID+1 {
				t.Errorf("damage cause ID = %d, want the owner (%d)", got, ownerID+1)
			}
			if got := r.ReadVarInt(); got != tntID+1 {
				t.Errorf("damage direct ID = %d, want the TNT (%d)", got, tntID+1)
			}
			return true
		}
		return false
	}) {
		t.Fatal("the summoned TNT sent no Damage Event for the bystander")
	}
}
