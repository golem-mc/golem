package explosions

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// vanilla: PrimedTnt.getOwner, DamageSources.explosion
func TestSummonedTNTCreditsItsOwner(t *testing.T) {
	t.Parallel()
	const target = "@e[type=minecraft:tnt,limit=1]"
	replacement := nbt.Compound{"owner": nbt.UUIDToIntArray(protocol.OfflineUUID("Replacement"))}
	for _, tc := range []struct {
		name, edit, owner, damageType string
	}{
		{"original", "", "Owner", "minecraft:player_explosion"},
		{"replace", "data merge entity " + target + " " + nbt.Stringify(replacement), "Replacement", "minecraft:player_explosion"},
		{"remove", "data remove entity " + target + " owner", "", "minecraft:explosion"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, connect := servertest.Start(t, servertest.HostileTestConfig())
			owners := map[string]int32{"Owner": connect().JoinAs("Owner")}
			if tc.owner == "Replacement" {
				owners["Replacement"] = connect().JoinAs("Replacement")
			}
			victim := connect()
			victimID := victim.JoinAs("Bystander")
			servertest.HoldTicks(t, srv)

			tag := nbt.Compound{
				"fuse":  nbt.Short(2),
				"owner": nbt.UUIDToIntArray(protocol.OfflineUUID("Owner")),
			}
			srv.RunLine("summon minecraft:tnt 4.5 64 0.5 " + nbt.Stringify(tag))
			if tc.edit != "" {
				if feedback := srv.RunLine(tc.edit); len(feedback) != 1 || feedback[0].Translate != "commands.data.entity.modified" {
					t.Fatalf("%s answered %+v, want successful entity data write", tc.edit, feedback)
				}
			}

			wantCause := int32(0)
			if ownerID := owners[tc.owner]; ownerID != 0 {
				wantCause = ownerID + 1
			}
			checkTNTDamageSource(t, victim, srv, victimID, tc.damageType, wantCause)
		})
	}
}

func checkTNTDamageSource(t *testing.T, victim *servertest.Client, srv *server.Server, victimID int32, damageType string, cause int32) {
	t.Helper()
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
			if got, want := r.ReadVarInt(), registry.MustID("minecraft:damage_type", damageType); got != want {
				t.Errorf("damage type = %d, want %s (%d)", got, damageType, want)
			}
			if got := r.ReadVarInt(); got != cause {
				t.Errorf("encoded damage cause ID = %d, want %d", got, cause)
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
