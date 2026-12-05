package servertest

import (
	"os"
	"runtime"
	"strconv"
	"sync"
	"testing"

	"github.com/golem-mc/golem/internal/config"

	"github.com/golem-mc/golem/internal/server/world"
)

type RegionFixture struct {
	Nether             bool
	Seed               int64
	Min, Max           world.ChunkPos
	GenerateStructures bool
}

var regionFixtures sync.Map // RegionFixture -> func() (directory, error)
var regionFixtureDir string

func (r RegionFixture) Copy(t testing.TB) string {
	t.Helper()
	if regionFixtureDir == "" {
		t.Fatal("RegionFixture.Copy requires RunMain in TestMain")
	}
	build, _ := regionFixtures.LoadOrStore(r, sync.OnceValues(func() (string, error) {
		dir, err := os.MkdirTemp(regionFixtureDir, "region-")
		if err == nil {
			err = r.generate(dir)
		}
		return dir, err
	}))
	src, err := build.(func() (string, error))()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	return dir
}

func (r RegionFixture) generate(dir string) error {
	var w *world.World
	if r.Nether {
		gen := world.NewNetherGenerator(r.Seed)
		if !r.GenerateStructures {
			gen.DisableStructures()
		}
		w = world.NewDimensionWorld(dir, true, gen)
	} else {
		gen := world.NewOverworldGenerator(r.Seed)
		if !r.GenerateStructures {
			gen.DisableStructures()
		}
		var err error
		w, err = world.NewWorld(dir, gen)
		if err != nil {
			return err
		}
	}
	defer w.Close()
	for x := r.Min.X; x <= r.Max.X; x++ {
		for z := r.Min.Z; z <= r.Max.Z; z++ {
			pos := world.ChunkPos{X: x, Z: z}
			w.Acquire(pos)
			w.Release(pos)
		}
	}
	return nil
}

var (
	arrivalMu   sync.Mutex
	arrivalFree = sync.NewCond(&arrivalMu)
	arrivals    int
)

func holdArrival(t testing.TB) {
	arrivalMu.Lock()
	for arrivals >= runtime.GOMAXPROCS(0) {
		arrivalFree.Wait()
	}
	arrivals++
	arrivalMu.Unlock()
	t.Cleanup(func() {
		arrivalMu.Lock()
		arrivals--
		arrivalMu.Unlock()
		arrivalFree.Broadcast()
	})
}

func NetherTestConfig(t *testing.T, cfg *config.Config) *config.Config {
	t.Helper()
	holdArrival(t)
	fixture := RegionFixture{Nether: true, Min: world.ChunkPos{X: -2, Z: -2}, Max: world.ChunkPos{X: 2, Z: 2}}
	cfg.LevelName = fixture.Copy(t)
	cfg.LevelSeed = strconv.FormatInt(fixture.Seed, 10)
	cfg.GenerateStructures = false
	cfg.ViewDistance = config.MinDistance
	cfg.SimulationDistance = config.MinDistance
	return cfg
}
