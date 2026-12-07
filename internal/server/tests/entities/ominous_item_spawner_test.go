package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestOminousItemSpawnerLaunchesFireworksAndTridents(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	for _, tc := range []struct {
		item  string
		typ   int32
		field string
		want  string
	}{
		{"firework_rocket", protocol.EntityTypeFireworkRocket, "ShotAtAngle", "1b"},
		{"trident", protocol.EntityTypeTrident, "pickup", "0b"},
	} {
		t.Run(tc.item, func(t *testing.T) {
			c.ChatCommand(`summon minecraft:ominous_item_spawner 4.5 76 4.5 {spawn_item_after_ticks:1L,item:{id:"minecraft:` + tc.item + `",count:1}}`)
			servertest.AwaitSystemChatSaying(t, c, "commands.summon.success")
			owner, ok := entityDataValue(t, c, "@e[type=ominous_item_spawner,limit=1]", "UUID")
			if !ok {
				t.Fatal("missing spawner UUID")
			}
			traffic := servertest.ReadThrownTraffic(c, srv, 1)
			if traffic.SpawnOfType(protocol.EntityTypeItem) != nil {
				t.Errorf("spawner dropped %s as an item", tc.item)
			}
			shot := traffic.SpawnOfType(tc.typ)
			if shot == nil {
				t.Fatalf("no %s projectile spawned", tc.item)
			}
			if shot.X != 4.5 || shot.Y != 76 || shot.Z != 4.5 || shot.Vy >= 0 || shot.OwnerID != 0 {
				t.Errorf("launch = %+v, want downward from the spawner with no live owner", shot)
			}
			target := "@e[type=" + tc.item + ",limit=1]"
			if got, _ := entityDataValue(t, c, target, tc.field); got != tc.want {
				t.Errorf("%s = %q, want %q", tc.field, got, tc.want)
			}
			if got, _ := entityDataValue(t, c, target, "Owner"); got != owner {
				t.Errorf("Owner = %q, want spawner UUID %q", got, owner)
			}
		})
	}
}
