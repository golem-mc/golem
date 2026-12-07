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

func TestStandInPowderSnowFreezesUnlessWearingLeatherBoots(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, mannequinConfig(), "Watcher")
	servertest.HoldTicks(t, srv)
	srv.RunLine("setblock 2 190 2 powder_snow")
	srv.RunLine("setblock 6 190 2 powder_snow")
	srv.RunLine("summon armor_stand 2.5 190 2.5 {Tags:[bare],NoGravity:1b}")
	srv.RunLine("summon armor_stand 6.5 190 2.5 {Tags:[shod],NoGravity:1b,equipment:{feet:{id:leather_boots,count:1}}}")
	servertest.RunTicks(t, srv, 30)
	frozen := func(tag string) string {
		fb := srv.RunLine("data get entity @e[tag=" + tag + ",limit=1] TicksFrozen")
		if len(fb) != 1 || len(fb[0].With) != 2 {
			return ""
		}
		return fb[0].With[1].Plain()
	}
	if got := frozen("bare"); got != "30" {
		t.Errorf("bare stand TicksFrozen = %q, want 30", got)
	}
	if got := frozen("shod"); got != "" {
		t.Errorf("stand in leather boots TicksFrozen = %q, want none", got)
	}
}
