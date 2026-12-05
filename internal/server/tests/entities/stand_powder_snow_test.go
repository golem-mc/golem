package entities

import (
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestStandTouchingPowderSnowClearsItsFallDistanceAndKeepsRising(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, mannequinConfig(), "Watcher")
	servertest.HoldTicks(t, srv)
	srv.RunLine("setblock 2 190 2 powder_snow")
	srv.RunLine("summon armor_stand 2.5 190.8 2.5 {Tags:[snow],fall_distance:3.0d,Motion:[0.0d,0.16d,0.0d]}")
	servertest.RunTicks(t, srv, 1)
	read := func(path string) float64 {
		t.Helper()
		fb := srv.RunLine("data get entity @e[tag=snow,limit=1] " + path)
		if len(fb) != 1 || len(fb[0].With) != 2 {
			t.Fatalf("querying %s returned %v", path, fb)
		}
		v, err := strconv.ParseFloat(strings.TrimSuffix(fb[0].With[1].Plain(), "d"), 64)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := read("fall_distance"); got != 0 {
		t.Errorf("fall distance = %v, want 0", got)
	}
	if got := read("Pos[1]"); got < 190.95 || got > 190.97 {
		t.Errorf("y = %v, want about 190.96", got)
	}
}
