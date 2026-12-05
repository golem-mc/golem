package rules

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func buildFrame(w testWorld, x, y, z int32, interior uint16) {
	for i := x - 1; i <= x+2; i++ {
		w.set(i, y-1, z, ObsidianState)
		w.set(i, y+3, z, ObsidianState)
	}
	for j := y; j <= y+2; j++ {
		w.set(x-1, j, z, ObsidianState)
		w.set(x+2, j, z, ObsidianState)
	}
	if interior != 0 {
		for i := x; i <= x+1; i++ {
			for j := y; j <= y+2; j++ {
				w.set(i, j, z, interior)
			}
		}
	}
}

func litPortal(w testWorld) {
	buildFrame(w, 0, 64, 0, NetherPortalX)
}

func TestACompleteFrameShapesAValidPortal(t *testing.T) {
	w := testWorld{}
	buildFrame(w, 0, 64, 0, 0)
	w.set(0, 64, 0, FireState)

	cells, ok := PortalShape(w, 1, 0, 0, 64, 0, true)
	if !ok {
		t.Fatal("PortalShape said nothing of a complete frame with a fire in it")
	}
	want := map[[3]int32]bool{
		{0, 64, 0}: true, {0, 65, 0}: true, {0, 66, 0}: true,
		{1, 64, 0}: true, {1, 65, 0}: true, {1, 66, 0}: true,
	}
	if len(cells) != len(want) {
		t.Fatalf("the interior has %d cells, want %d", len(cells), len(want))
	}
	for _, cell := range cells {
		if !want[cell] {
			t.Errorf("cell %+v is in the interior, want only the six inside the frame", cell)
		}
		delete(want, cell)
	}
	if len(want) > 0 {
		t.Errorf("the interior is missing %+v", want)
	}

	if _, ok := PortalShape(w, 0, 1, 0, 64, 0, true); ok {
		t.Error("PortalShape found a Z-running portal in an X-running frame, want no such shape")
	}
}

func TestABrokenFrameAndAPunchedHoleShapeNothing(t *testing.T) {
	w := testWorld{}
	litPortal(w)
	delete(w, [3]int32{2, 66, 0})

	if _, ok := PortalShape(w, 1, 0, 0, 64, 0, false); ok {
		t.Error("PortalShape accepted a frame with a broken corner, want it refused")
	}

	w = testWorld{}
	litPortal(w)
	delete(w, [3]int32{1, 65, 0})

	if _, ok := PortalShape(w, 1, 0, 0, 64, 0, false); ok {
		t.Error("PortalShape accepted a hole in the interior, want it refused")
	}
	if _, ok := PortalShape(w, 1, 0, 0, 64, 0, true); !ok {
		t.Error("PortalShape refused air in the interior the ignition is lighting into, want it accepted")
	}
}

func TestAPortalCollapsesWhenItsFrameBreaks(t *testing.T) {
	w := testWorld{}
	litPortal(w)
	w.set(2, 65, 0, airState)

	collapsing := CollapsingPortals(w, 2, 65, 0)
	if len(collapsing) != 1 {
		t.Fatalf("CollapsingPortals returned %d positions, want the one portal block beside the break", len(collapsing))
	}
	if collapsing[0] != [3]int32{1, 65, 0} {
		t.Errorf("CollapsingPortals returned %+v, want the portal block at (1, 65, 0)", collapsing[0])
	}
}

func TestPortalSearchTakesTheNearestInTheSquare(t *testing.T) {
	w := testWorld{}
	w.set(10, 64, 5, NetherPortalZ)
	w.set(10, 65, 5, NetherPortalZ)
	w.set(0, 64, 13, NetherPortalZ)
	w.set(17, 70, 0, NetherPortalZ)
	w.set(-3, 70, 0, NetherPortalZ)

	search := PortalSearch{At: world.SpawnPos{X: 0, Y: 65, Z: 0}, Radius: 16, InBorder: func(x, _ int32) bool { return x >= 0 }}
	n := 0
	for pos := range search.Chunks() {
		search.ScanChunk(w, pos, 0, 127)
		n++
	}
	if n != 9 {
		t.Errorf("scanned %d chunks, want the 9 touching x and z -16..16", n)
	}
	spot, ok := search.Found()
	if !ok || spot != (world.SpawnPos{X: 10, Y: 64, Z: 5}) {
		t.Errorf("found %+v (%v), want the foot of the nearest column (10, 64, 5)", spot, ok)
	}

	empty := PortalSearch{At: world.SpawnPos{X: 0, Y: 65, Z: 0}, Radius: 16}
	empty.ScanChunk(testWorld{}, world.ChunkPos{}, 0, 127)
	if _, ok := empty.Found(); ok {
		t.Error("a search of an empty chunk found a portal, want none")
	}
}

type siteWorld struct {
	testWorld
	floor, minX int32
}

var siteStone = registry.MustState("minecraft:stone", nil)

func (w siteWorld) BlockAt(x, y, z int32) uint16 {
	if s, ok := w.testWorld[[3]int32{x, y, z}]; ok {
		return s
	}
	if y < w.floor {
		return siteStone
	}
	return airState
}

func (w siteWorld) MotionBlockingHeight(x, z int32) int32 {
	for y := int32(127); y >= 0; y-- {
		if w.BlockAt(x, y, z) != airState {
			return y
		}
	}
	return -1
}

func (w siteWorld) ContainsBlock(x, _ int32) bool { return x >= w.minX }

func (w siteWorld) ClampBlock(x, z int32) (int32, int32) { return max(x, w.minX), z }

func newSiteWorld(floor int32) siteWorld {
	return siteWorld{testWorld: testWorld{}, floor: floor, minX: -1 << 20}
}

func buildIn(t *testing.T, w siteWorld, axis [2]int32) world.SpawnPos {
	t.Helper()
	corner, changes, ok := BuildNetherPortal(w, w, world.SpawnPos{X: 0, Y: 64, Z: 0}, PortalBuildRadius, axis, 0, 127)
	if !ok {
		t.Fatal("BuildNetherPortal found no site and built no platform")
	}
	for _, ch := range changes {
		w.set(ch.X, ch.Y, ch.Z, ch.State)
	}
	return corner
}

func checkPortal(t *testing.T, w siteWorld, corner world.SpawnPos, axis [2]int32, state uint16) {
	t.Helper()
	for width := int32(-1); width < 3; width++ {
		for height := int32(-1); height < 4; height++ {
			x, y, z := corner.X+width*axis[0], corner.Y+height, corner.Z+width*axis[1]
			want := state
			if width == -1 || width == 2 || height == -1 || height == 3 {
				want = ObsidianState
			}
			if got := w.BlockAt(x, y, z); got != want {
				t.Errorf("(%d, %d, %d) = %d, want %d", x, y, z, got, want)
			}
		}
	}
}

func TestABuiltPortalStandsOnTheFloorAtTheOriginAlongTheSourceAxis(t *testing.T) {
	for _, axis := range [][2]int32{{1, 0}, {0, 1}} {
		w := newSiteWorld(64)
		state := NetherPortalX
		if axis[1] != 0 {
			state = NetherPortalZ
		}
		corner := buildIn(t, w, axis)
		if corner != (world.SpawnPos{X: 0, Y: 64, Z: 0}) {
			t.Errorf("axis %v: built at %+v, want the origin", axis, corner)
		}
		checkPortal(t, w, corner, axis, state)
	}
}
