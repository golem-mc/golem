package entity

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/nbt"
)

func TestBrainGolden(t *testing.T) {
	pos := func(n int32) *GlobalPos { return &GlobalPos{"minecraft:overworld", n, n + 1, n + 2} }
	extra := func(saved nbt.Compound) {
		brain := saved["Brain"].(nbt.CompoundTag)
		brain.Entries()["memories"].(nbt.CompoundTag).Set("minecraft:extra_unmodelled", nbt.Compound{"value": nbt.Int(9), "ttl": nbt.Long(5)})
	}
	cases := []struct {
		name  string
		typ   MobType
		setup func(m *Mob)
		extra bool
	}{
		{"axolotl", TypeAxolotl, func(m *Mob) {
			m.axolotl.huntingCooldown, m.axolotl.playDead, m.axolotl.temptationCooldown = 111, 222, 333
		}, false},
		{"frog", TypeFrog, func(m *Mob) { m.pregnant, m.longJump().cooldown = true, 44 }, false},
		{"goat", TypeGoat, func(m *Mob) { m.longJump().cooldown, m.Goat.ram.cooldown = 45, 46 }, false},
		{"piglin", TypePiglin, func(m *Mob) { m.barter.huntRest = 555 }, false},
		{"brute", TypePiglinBrute, func(m *Mob) { m.barter.home = pos(1) }, false},
		{"nautilus", TypeNautilus, func(m *Mob) {
			m.Nautilus.attackCooldown, m.Nautilus.chargeCooldown = 12, 13
			m.Nautilus.angryUUID, m.Nautilus.angerUntil = uuid.MustParse("11111111-2222-3333-4444-555555555555"), m.Age+77
		}, false},
		{"sniffer", TypeSniffer, func(m *Mob) {
			m.Sniffer.sniffCooldown = 66
			m.Sniffer.explored = []snifferSpot{{"minecraft:overworld", Waypoint{1, 2, 3}}}
		}, false},
		{"tadpole", TypeTadpole, func(m *Mob) { m.tadpole.temptationCooldown = 88 }, false},
		{"allay", TypeAllay, func(m *Mob) {
			a := &m.Allay
			a.liked, a.note, a.noteTicks, a.pickupWait, a.pickupWaitSet = uuid.MustParse("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"), pos(7), 99, 100, true
		}, false},
		{"warden", TypeWarden, func(m *Mob) {
			s := &m.Warden
			s.digCooldown, s.emerging, s.sonicCooldown, s.sonicSoundDelay, s.sonicSoundCooldown = 1, 2, 3, 4, 5
			s.roarSoundDelay, s.roarSoundCooldown, s.touchCooldown, s.sniffCooldown = 6, 7, 8, 9
			s.vibrationCooldown, s.recentProjectile, s.sniffing = 10, 11, true
		}, true},
		{"villager", TypeVillager, func(m *Mob) {
			v := &m.vb
			v.home, v.jobSite, v.potentialJobSite, v.meetingPoint = pos(10), pos(20), pos(30), pos(40)
			v.lastSlept, v.lastWoken, v.lastWorkedAtPoi, v.lastRestock, v.restocksToday = 51, 52, 53, 54, 2
		}, true},
	}
	var out strings.Builder
	for i, tc := range cases {
		m := NewMob(tc.typ, int32(i+1), 0, 64, 0, 1)
		tc.setup(m)
		first := nbt.Compound{}
		m.SaveTo(first, nil)
		if tc.extra {
			extra(first)
		}
		back := NewMob(tc.typ, int32(i+100), 0, 64, 0, 2)
		back.LoadFrom(first, nil, nil)
		second := nbt.Compound{}
		back.SaveTo(second, nil)
		fmt.Fprintf(&out, "%s first: %v\n%s second: %v\n", tc.name, brainOf(first), tc.name, brainOf(second))
	}
	const path = "testdata/brain_golden.txt"
	if os.Getenv("GOLEM_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != out.String() {
		t.Fatalf("brain golden mismatch:\n%s", out.String())
	}
}

func brainOf(saved nbt.Compound) string {
	return fmt.Sprintf("%v %v %v", saved["Brain"], saved["LastRestock"], saved["RestocksToday"])
}
