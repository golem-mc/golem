package items

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/world"
)

type itemTraffic struct {
	removed map[int32]bool
	stack   map[int32]protocol.ItemStack
}

func watchItemTraffic(srv *server.Server, t *testing.T, c *servertest.Client, n int) itemTraffic {
	t.Helper()
	seen := itemTraffic{removed: map[int32]bool{}, stack: map[int32]protocol.ItemStack{}}
	c.ReadTicks(srv, n, func(packetID int32, data []byte) bool {
		switch packetID {
		case protocol.IDPlayRemoveEntities:
			r := protocol.NewReader(data)
			for n := r.ReadVarInt(); n > 0; n-- {
				seen.removed[r.ReadVarInt()] = true
			}
		case protocol.IDPlayEntityMetadata:
			stack := servertest.ItemStackMetadata(data)
			if !stack.Empty() {
				seen.stack[servertest.MetadataEntityID(data)] = stack
			}
		}
		return false
	})
	return seen
}

func TestTwoStacksOfAnItemLyingTogetherMergeIntoOne(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalConfig()
	srv, c := servertest.Join(t, cfg, "Watcher")

	first := srv.SpawnItemEntity(3.5, 70.125, 3.5, "minecraft:dirt", 2)
	second := srv.SpawnItemEntity(3.6, 70.125, 3.5, "minecraft:dirt", 3)
	if first == 0 || second == 0 {
		t.Fatal("spawning the item entities failed")
	}

	seen := watchItemTraffic(srv, t, c, 80)
	if !seen.removed[first] {
		t.Errorf("the two-stack's body was never removed, want the smaller stack taken into the larger (removals %v)", seen.removed)
	}
	if got := seen.stack[second]; got.ItemID == 0 || got.Count != 5 {
		t.Errorf("the survivor's metadata showed %+v, want three dirt grown to five", got)
	}
	if seen.removed[second] {
		t.Error("the three-stack's body was removed, want the larger stack to survive")
	}
	if got := seen.stack[first]; got.Count != 0 && got.Count != 2 {
		t.Errorf("the two-stack's metadata showed %+v after its removal, want the introducing pair alone", got)
	}

	servertest.PollUntil(t, 5*time.Second, func() bool {
		return len(srv.ItemsInDimension(world.DimensionName)) == 1
	})
	items := srv.ItemsInDimension(world.DimensionName)
	if len(items) != 1 {
		t.Fatalf("the world holds %d items after the merge, want the one survivor", len(items))
	}
	if items[0].Item != "minecraft:dirt" || items[0].Count != 5 {
		t.Errorf("the survivor holds %q x%d, want the merged five dirt", items[0].Item, items[0].Count)
	}
	if items[0].X < 3.55 || items[0].X > 3.65 {
		t.Errorf("the survivor lies at x=%v, want its own 3.6 and not the taken-in body's 3.5", items[0].X)
	}
	if got := srv.ItemCount(); got != 1 {
		t.Errorf("the server holds %d items, want the one survivor", got)
	}
}
