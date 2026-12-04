package server

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func TestDepartingItemsKeepCountAfterWorldRemoval(t *testing.T) {
	s, w := newCommandBenchServer(t, 0)
	stack := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
	s.spawnItem(w, stack, 4, world.GroundLevel, 4, 0, 0, 0, 0)
	s.dropEntitiesIn(w)
	s.sweepDepartingEntities()
	if got := s.itemCount.Load(); got != 0 {
		t.Fatalf("item count after discarding its world = %d, want 0", got)
	}
}

func TestDepartingEntitiesCompactKilledKinds(t *testing.T) {
	s, _ := newCommandBenchServer(t, 0)
	summons := []string{
		`summon item 4 70 4 {Item:{id:"minecraft:stone",count:1}}`,
		`summon arrow 4 70 4`,
		`summon experience_orb 4 70 4 {Value:3s}`,
		`summon tnt 4 70 4 {fuse:80s}`,
		`summon falling_block 4 70 4 {BlockState:{Name:"minecraft:sand"},Time:1}`,
	}
	counts := func() [5]int {
		return [5]int{len(s.items), len(s.arrows), len(s.orbs), len(s.tnts), len(s.fallings)}
	}
	filed := func() [5]int {
		return [5]int{s.itemChunks.Len(), s.arrowChunks.Len(), s.orbChunks.Len(), s.tntChunks.Len(), s.fallingChunks.Len()}
	}
	for range 2 {
		for _, line := range summons {
			s.RunRconLine(line)
		}
		if want := [5]int{1, 1, 1, 1, 1}; counts() != want || filed() != want {
			t.Fatalf("after summons: lists %v, index %v, want %v", counts(), filed(), want)
		}
		s.RunRconLine("kill @e")
		if got := s.sweepDepartingEntities(); len(got) != 0 {
			t.Fatalf("dead bodies queued for save: %d", len(got))
		}
		if want := [5]int{}; counts() != want || filed() != want || s.itemCount.Load() != 0 {
			t.Fatalf("after sweep: lists %v, index %v, item count %d", counts(), filed(), s.itemCount.Load())
		}
	}
}

func TestDepartingEntitiesDistinguishWorldsAtSameChunk(t *testing.T) {
	s, overworld := newCommandBenchServer(t, 0)
	nether := s.dimensionByName("minecraft:the_nether").w
	pos := world.ChunkPos{}
	if !overworld.ChunkLoaded(pos) || nether == overworld || nether.ChunkLoaded(pos) {
		t.Fatal("expected the same chunk to be loaded only in the overworld")
	}
	newTNT := func(w *world.World) *tntEntity {
		it := s.newTNTEntity(w, 4, world.GroundLevel, 4, 80, 0, uuid.Nil, false)
		s.registerTNT(it)
		return it
	}
	kept := newTNT(overworld)
	moved := newTNT(overworld)
	away := newTNT(nether)
	moved.tnt.SetPos(20, world.GroundLevel, 4)
	got := s.sweepDepartingEntities()
	if len(got) != 2 || got[0].body != moved || got[0].pos != (world.ChunkPos{X: 1}) || got[1].body != away || got[1].w != nether {
		t.Fatalf("sweep did not queue the two unloaded bodies in registration order: %+v", got)
	}
	if len(s.tnts) != 1 || s.tnts[0] != kept || s.tntChunks.Len() != 1 || s.tntChunks.AnyUnloaded() {
		t.Fatal("sweep did not leave exactly the loaded TNT filed")
	}
}

func TestWakeLoadsSavedProjectileWithUnqualifiedID(t *testing.T) {
	s, _ := newCommandBenchServer(t, 0)
	dim := s.dimensionByName("minecraft:the_nether")
	for i, id := range []string{"fireball", "minecraft:fireball"} {
		pos := world.ChunkPos{X: int32(i)}
		tag, err := nbt.ParseOrderedSNBT(fmt.Sprintf(`{id:"%s",Pos:[%d.0d,70.0d,4.0d],UUID:[I;0,0,0,%d]}`, id, 16*i+4, i+1))
		if err != nil {
			t.Fatal(err)
		}
		if err := dim.w.SaveChunkEntitiesStamped(pos, dim.w.StampChunkEntities(pos), []nbt.Tag{tag}); err != nil {
			t.Fatal(err)
		}
		dim.w.FlushSaves()
		woken := dim.mobs.wake(pos, s, map[uuid.UUID]bool{}, false)
		n := 0
		for _, bodies := range woken.bodies {
			n += len(bodies)
		}
		if n != 1 {
			t.Errorf("%s woke %d bodies, want 1", id, n)
		}
	}
}
