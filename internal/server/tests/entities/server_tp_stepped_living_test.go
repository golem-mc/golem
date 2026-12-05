package entities

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestTeleportCommandSteppedPathLastsOneTrackingInterval(t *testing.T) {
	t.Parallel()
	for _, kind := range []struct {
		name     string
		interval int32
	}{{"armor_stand", 3}, {"mannequin", 2}} {
		for _, frozen := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/frozen=%v", kind.name, frozen), func(t *testing.T) {
				t.Parallel()
				cfg := servertest.HostileTestConfig()
				cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
				srv, c := servertest.Join(t, cfg, "Watcher")
				servertest.HoldTicks(t, srv)
				srv.RunLine(fmt.Sprintf(`summon %s 0.5 100 0.5 {Tags:[s],NoGravity:1b}`, kind.name))
				servertest.RunTicks(t, srv, 1)
				c.Settle()
				if frozen {
					srv.RunLine(`tick freeze`)
				}
				var sync servertest.EntityPositionSync
				var id int32
				for i, y := range []float64{103, 112} {
					if i > 0 {
						servertest.RunTicks(t, srv, 6)
					}
					srv.RunLine(fmt.Sprintf(`tp @e[tag=s,limit=1] 0.5 %v 0.5`, y))
					seen := c.ReadTicks(srv, 8, func(pid int32, data []byte) bool {
						if pid != protocol.IDPlayTeleportEntity {
							return false
						}
						sync = servertest.ParseEntityPositionSync(data)
						return sync.Y == y && (i == 0 || sync.ID == id)
					})
					if i == 0 {
						id = sync.ID
					}
					if !seen {
						t.Fatalf("teleport %d: no Teleport Entity at y %v", i, y)
					}
				}
				if !sync.Stepped || sync.StepTicks != kind.interval {
					t.Errorf("second sync = %+v, want stepped over %d ticks", sync, kind.interval)
				}
			})
		}
	}
}

func TestDirtyDataOpensOneMovementTick(t *testing.T) {
	t.Parallel()
	const (
		stand     = 1
		mannequin = 2
	)
	cases := []struct {
		name        string
		kinds       int
		setup, line string
		opens       bool // the change is a synched one
		attributes  bool // the change dirties an attribute
		lead        int  // ticks between the line and the pass that sees it
	}{
		{"glow", stand | mannequin, ``, `effect give @e[tag=s,limit=1] glowing infinite 0 true`, true, false, 0},
		{"load", stand | mannequin, ``, `data merge entity @e[tag=s,limit=1] {Invulnerable:1b}`, true, false, 0},
		{"health", mannequin, ``, `damage @e[tag=s,limit=1] 1 generic`, true, false, 0},
		{"zero_damage", mannequin, ``, `damage @e[tag=s,limit=1] 0 generic`, false, false, 0},
		{"visible_refresh", mannequin, `effect give @e[tag=s,limit=1] speed 100 0 false`, `effect give @e[tag=s,limit=1] speed 200 0 false`, true, false, 0},
		{"hidden_refresh", mannequin, `effect give @e[tag=s,limit=1] speed 100 0 true`, `effect give @e[tag=s,limit=1] speed 200 0 true`, false, false, 0},
		{"hidden_first", mannequin, ``, `effect give @e[tag=s,limit=1] speed 100 0 true`, true, false, 0},
		{"omen_refresh", mannequin, `effect give @e[tag=s,limit=1] trial_omen 100 0 false`, `effect give @e[tag=s,limit=1] trial_omen 200 0 false`, false, false, 0},
		{"hidden_amplifier", mannequin, `effect give @e[tag=s,limit=1] speed 100 0 true`, `effect give @e[tag=s,limit=1] speed 100 1 true`, false, true, 0},
		{name: "damage_healed", kinds: mannequin, line: `summon splash_potion 0.5 103.5 0.5 {Motion:[0d,-1d,0d],Item:{id:"minecraft:splash_potion",count:1,components:{"minecraft:potion_contents":{custom_effects:[{id:"minecraft:instant_damage",duration:1},{id:"minecraft:instant_health",amplifier:1b,duration:1}]}}}}`, opens: true, lead: 1},
	}
	for _, kind := range []struct {
		name     string
		bit      int
		interval int
	}{{"armor_stand", stand, 3}, {"mannequin", mannequin, 2}} {
		t.Run(kind.name, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.HostileTestConfig()
			cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
			srv, c := servertest.Join(t, cfg, "Watcher")
			servertest.HoldTicks(t, srv)
			for _, tc := range cases {
				if tc.kinds&kind.bit == 0 {
					continue
				}
				for _, scheduled := range []bool{true, false} {
					{
						t.Run(fmt.Sprintf("%s/scheduled=%v", tc.name, scheduled), func(t *testing.T) {
							srv.RunLine(`kill @e[tag=s]`)
							srv.RunLine(fmt.Sprintf(`summon %s 0.5 100 0.5 {Tags:[s],NoGravity:1b,Health:20f}`, kind.name))
							if tc.setup != "" {
								srv.RunLine(tc.setup)
							}
							servertest.RunTicks(t, srv, 1)
							c.Settle()
							srv.RunLine(`tp @e[tag=s,limit=1] 0.5 101 0.5`)
							var id int32
							if !c.ReadTicks(srv, kind.interval, func(pid int32, data []byte) bool {
								if pid != protocol.IDPlayTeleportEntity {
									return false
								}
								sync := servertest.ParseEntityPositionSync(data)
								id = sync.ID
								return sync.Y == 101
							}) {
								t.Fatal("no calibration teleport")
							}
							c.Settle()
							idle := kind.interval - 1
							if !scheduled {
								idle = kind.interval
							}
							servertest.RunTicks(t, srv, idle-tc.lead)
							srv.RunLine(tc.line)
							servertest.RunTicks(t, srv, tc.lead)
							attributesOf := func(pid int32, data []byte) bool {
								return pid == protocol.IDPlayUpdateAttributes && protocol.NewReader(data).ReadVarInt() == id
							}
							attributesNow := c.ReadTicks(srv, 1, attributesOf)
							c.Settle()
							if tc.attributes && attributesNow != scheduled {
								t.Errorf("attributes on the change's tick: %v, want %v", attributesNow, scheduled)
							}
							attributesLater := false
							srv.RunLine(`tp @e[tag=s,limit=1] 0.5 105 0.5`)
							var sync servertest.EntityPositionSync
							if !c.ReadTicks(srv, kind.interval, func(pid int32, data []byte) bool {
								attributesLater = attributesLater || attributesOf(pid, data)
								if pid != protocol.IDPlayTeleportEntity {
									return false
								}
								sync = servertest.ParseEntityPositionSync(data)
								return sync.ID == id && sync.Y == 105
							}) {
								t.Fatal("no Teleport Entity")
							}
							attributesLater = c.ReadTicks(srv, 0, attributesOf) || attributesLater
							if tc.attributes && attributesLater == scheduled {
								t.Errorf("attributes with the next scheduled tick: %v, want %v", attributesLater, !scheduled)
							}
							want := int32(kind.interval)
							if tc.opens && !scheduled {
								want = int32(kind.interval - 1)
							}
							if !sync.Stepped || sync.StepTicks != want {
								t.Errorf("sync = %+v, want stepped over %d ticks", sync, want)
							}
						})
					}
				}
			}
		})
	}
}

func TestDirtyDataFollowsMovement(t *testing.T) {
	t.Parallel()
	for _, kind := range []struct {
		name     string
		interval int
		lines    []string
	}{
		{"armor_stand", 3, []string{`effect give @e[tag=s,limit=1] glowing infinite 0 true`}},
		{"mannequin", 2, []string{`effect give @e[tag=s,limit=1] glowing infinite 0 true`, `damage @e[tag=s,limit=1] 1 generic`, `effect give @e[tag=s,limit=1] speed 100 0 false`}},
	} {
		t.Run(kind.name, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.HostileTestConfig()
			cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
			srv, c := servertest.Join(t, cfg, "Watcher")
			servertest.HoldTicks(t, srv)
			for _, line := range kind.lines {
				for _, frozen := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/frozen=%v", line, frozen), func(t *testing.T) {
						srv.RunLine(`kill @e[tag=s]`)
						srv.RunLine(fmt.Sprintf(`summon %s 0.5 100 0.5 {Tags:[s],NoGravity:1b,Health:20f}`, kind.name))
						servertest.RunTicks(t, srv, 1)
						c.Settle()
						if frozen {
							srv.RunLine(`tick freeze`)
							defer srv.RunLine(`tick unfreeze`)
						}
						srv.RunLine(`tp @e[tag=s,limit=1] 0.5 101 0.5`)
						var id int32
						if !c.ReadTicks(srv, kind.interval, func(pid int32, data []byte) bool {
							if pid != protocol.IDPlayTeleportEntity {
								return false
							}
							sync := servertest.ParseEntityPositionSync(data)
							id = sync.ID
							return sync.Y == 101
						}) {
							t.Fatal("no calibration teleport")
						}
						c.Settle()
						srv.RunLine(line)
						srv.RunLine(`tp @e[tag=s,limit=1] 0.5 105 0.5`)
						metaFirst := false
						if !c.ReadTicks(srv, kind.interval, func(pid int32, data []byte) bool {
							switch pid {
							case protocol.IDPlayEntityMetadata:
								metaFirst = metaFirst || servertest.MetadataEntityID(data) == id
							case protocol.IDPlayTeleportEntity:
								sync := servertest.ParseEntityPositionSync(data)
								return sync.ID == id && sync.Y == 105
							}
							return false
						}) {
							t.Fatal("no Teleport Entity")
						}
						if metaFirst {
							t.Error("metadata arrived before the movement")
						}
						var after []string
						c.ReadTicks(srv, 0, func(pid int32, data []byte) bool {
							if pid == protocol.IDPlayEntityMetadata && servertest.MetadataEntityID(data) == id {
								after = append(after, "meta")
							}
							if pid == protocol.IDPlayUpdateAttributes && protocol.NewReader(data).ReadVarInt() == id {
								after = append(after, "attributes")
							}
							return false
						})
						want := []string{"meta"}
						if strings.Contains(line, "speed") {
							want = append(want, "attributes")
						}
						if !slices.Equal(after, want) {
							t.Errorf("after the movement: %v, want %v", after, want)
						}
					})
				}
			}
		})
	}
}
