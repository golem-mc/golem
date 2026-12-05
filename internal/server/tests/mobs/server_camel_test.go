package mobs

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const camelSaddled = `{LastPoseTick:0L,equipment:{saddle:{id:"minecraft:saddle",count:1}}}`

func camelType(t *testing.T) int32 {
	t.Helper()
	id, ok := registry.EntityTypeID("minecraft:camel")
	if !ok {
		t.Fatal("no camel entity type")
	}
	return id
}

func camelRiders(t *testing.T, names ...string) (*server.Server, []*servertest.Client, int32) {
	t.Helper()
	s, connect := servertest.Start(t, servertest.MobTestConfig(), servertest.OpsListing(t, names[0]))
	var clients []*servertest.Client
	for _, name := range names {
		c := connect()
		c.Join(name)
		c.MoveToGround(2.5, 64, 5.5, true)
		c.Settle()
		clients = append(clients, c)
	}
	s.StopTick()
	s.SetWorldAge(1000)
	clients[0].ChatCommand("summon minecraft:camel 5.5 64 5.5 " + camelSaddled)
	camel := clients[0].AwaitSpawn(camelType(t))
	for _, c := range clients[1:] {
		c.AwaitSpawn(camelType(t))
	}
	s.SetMobBaby(camel.EntityID, false) // a baby camel cannot dash, and the summon's roll may make one
	return s, clients, camel.EntityID
}

func TestTwoPlayersRideOneCamelInOneSetPassengersPacket(t *testing.T) {
	t.Parallel()
	_, clients, id := camelRiders(t, "First", "Second")
	first, second := clients[0], clients[1]
	first.UseOn(id)
	first.Settle()
	second.UseOn(id)
	var last []int32
	second.SettleAndCollect(func(packet int32, data []byte) {
		if packet == protocol.IDPlaySetPassengers {
			if vehicle, riders := servertest.ReadPassengers(second, data); vehicle == id {
				last = riders
			}
		}
	})
	want := []int32{first.PlayerEntityID, second.PlayerEntityID}
	if !slices.Equal(last, want) {
		t.Errorf("passengers %v, want %v", last, want)
	}
}

func TestCamelPassengerSeatsFollowScale(t *testing.T) {
	t.Parallel()
	const camel = "@e[type=minecraft:camel,tag=seat_test,limit=1]"
	const front, rear = "Front", "Rear"
	srv, _ := servertest.Join(t, servertest.HostileTestConfig(), front)
	servertest.DialServer(t, srv).Join(rear)
	servertest.HoldTicks(t, srv)

	run := func(t *testing.T, line, key string) protocol.Text {
		t.Helper()
		out := srv.RunLine(line)
		if len(out) != 1 || out[0].Translate != key {
			t.Fatalf("%s: got %v, want %s", line, out, key)
		}
		return out[0]
	}
	position := func(t *testing.T, selector string) [3]float64 {
		t.Helper()
		out := run(t, "data get entity "+selector+" Pos", "commands.data.entity.query")
		tag, err := nbt.ParseSNBT("{Pos:" + out.With[1].Plain() + "}")
		if err != nil {
			t.Fatal(err)
		}
		pos, ok := nbt.Get[nbt.List](tag, "Pos")
		if !ok || len(pos.Items) != 3 || pos.Elem != nbt.TypeDouble {
			t.Fatalf("%s position: %v", selector, tag)
		}
		return [3]float64{float64(pos.Items[0].(nbt.Double)), float64(pos.Items[1].(nbt.Double)), float64(pos.Items[2].(nbt.Double))}
	}
	run(t, `summon minecraft:camel 5.5 -59 5.5 {Age:0,NoAI:1b,NoGravity:1b,Rotation:[0f,0f],Tags:["seat_test"]}`, "commands.summon.success")
	for _, rider := range []string{front, rear} {
		run(t, "ride "+rider+" mount "+camel, "commands.ride.mount.success")
	}

	const standingHeight = 2.375
	const sittingHeight = standingHeight - 1.43
	const anchorAndRider = 0.375 + 0.6
	const drop = 1.43 - 0.2
	for _, tc := range []struct {
		name      string
		last      int64
		unscaledY [2]float64
	}{
		{"standing", 0, [2]float64{standingHeight, standingHeight}},
		{"sitting", -900, [2]float64{sittingHeight + 0.2, sittingHeight + 0.2}},
		{"sitting down", -973, [2]float64{sittingHeight + 1.43 - 0.5*drop, sittingHeight + 1.43 - 0.1*drop}},
		{"standing up", 977, [2]float64{standingHeight - 0.4*drop, standingHeight - (1-0.75*0.35)*drop}},
	} {
		if tc.last != 0 {
			run(t, fmt.Sprintf("data merge entity %s {LastPoseTick:%dL}", camel, tc.last), "commands.data.entity.modified")
		}
		for _, scale := range []float64{1, 2} {
			t.Run(fmt.Sprintf("%s/scale %g", tc.name, scale), func(t *testing.T) {
				srv.SetWorldAge(1000)
				run(t, fmt.Sprintf("attribute %s minecraft:scale base set %g", camel, scale), "commands.attribute.base_value.set.success")
				servertest.RunTicks(t, srv, 1)
				mount := position(t, camel)
				for i, rider := range []string{front, rear} {
					feet := position(t, rider)
					want := [3]float64{0, scale*tc.unscaledY[i] - anchorAndRider, scale * [2]float64{0.5, -0.7}[i]}
					got := [3]float64{feet[0] - mount[0], feet[1] - mount[1], feet[2] - mount[2]}
					for axis := range got {
						if math.Abs(got[axis]-want[axis]) > 1e-5 {
							t.Errorf("%s seat offset = %v, want %v", rider, got, want)
							break
						}
					}
				}
			})
		}
	}
}

func TestARidersJumpMakesASaddledCamelDash(t *testing.T) {
	t.Parallel()
	srv, clients, id := camelRiders(t, "Rider")
	rider := clients[0]
	rider.UseOn(id)
	rider.Settle()
	srv.TickMobs(1)
	rider.Send(protocol.IDPlayPlayerCommand, func(b *protocol.Buffer) {
		b.PutVarInt(rider.PlayerEntityID)
		b.PutVarInt(protocol.PlayerCommandStartRidingJump)
		b.PutVarInt(80)
	})
	dashed, sounded := false, false
	record := func(packet int32, data []byte) {
		switch packet {
		case protocol.IDPlaySoundEffect:
			sounded = sounded || servertest.SoundOf(data) == "minecraft:entity.camel.dash"
		case protocol.IDPlayEntityMetadata:
			r := protocol.NewReader(data)
			if r.ReadVarInt() != id {
				return
			}
			entries, _ := servertest.ReadMetadata(r)
			if dash := servertest.MetaOf(entries, protocol.MetadataIndexCamelDash); dash != nil && dash.FlagVal {
				dashed = true
			}
		}
	}
	rider.SettleAndCollect(record)
	srv.TickMobs(1)
	rider.SettleAndCollect(record)
	if !sounded {
		t.Error("the dash made no dash sound")
	}
	if !dashed {
		t.Error("DASH (metadata 19) was not told")
	}
}

func TestTwoCamelsFedCactusBreedABaby(t *testing.T) {
	t.Parallel()
	srv, c := servertest.BreedingPlayer(t, "survival", "Rancher", "minecraft:cactus", 8, func(s *server.Server) {
		s.SetWorldAge(1000)
		servertest.FreezeUntilHeld(t, s)
	})
	servertest.HoldTicks(t, srv)
	a := srv.SpawnMob("minecraft:camel", 1.5, 64, 2.5)
	b := srv.SpawnMob("minecraft:camel", 3.5, 64, 2.5)
	for range 2 {
		if !servertest.ASpawnOfWithinTicks(c, srv, 3, camelType(t)) {
			t.Fatal("a camel was not told within 3 ticks")
		}
	}
	c.UseOn(a)
	c.AwaitEntityEvent(a, loveHearts)
	c.UseOn(b)
	c.AwaitEntityEvent(b, loveHearts)
	servertest.UntilTicks(t, srv, 400, "the baby camel", func() bool { return srv.MobCount() == 3 })

	baby := c.AwaitSpawn(camelType(t))
	if flag := servertest.MetaOf(c.AwaitMetadataFor(baby.EntityID), protocol.MetadataIndexBaby); flag == nil || !flag.FlagVal {
		t.Error("the bred camel is not a baby")
	}
}

func TestForwardInputStandsARiddenSittingCamelUp(t *testing.T) {
	t.Parallel()
	s, connect := servertest.Start(t, servertest.MobTestConfig(), servertest.OpsListing(t, "Rider"))
	rider := connect()
	rider.Join("Rider")
	rider.MoveToGround(2.5, 64, 5.5, true)
	rider.Settle()
	s.StopTick()
	s.SetWorldAge(1000)
	rider.ChatCommand("summon minecraft:camel 5.5 64 5.5 {LastPoseTick:-900L,equipment:{saddle:{id:\"minecraft:saddle\",count:1}}}")
	id := rider.AwaitSpawn(camelType(t)).EntityID
	s.TickMobs(1)
	rider.UseOn(id)
	rider.Settle()
	rider.Send(protocol.IDPlayPlayerInput, func(b *protocol.Buffer) { b.PutU8(protocol.InputForward) })
	rider.Settle()
	s.TickMobs(1)
	stood := false
	rider.SettleAndCollect(func(packet int32, data []byte) {
		if packet != protocol.IDPlayEntityMetadata {
			return
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != id {
			return
		}
		entries, _ := servertest.ReadMetadata(r)
		if tick := servertest.MetaOf(entries, protocol.MetadataIndexCamelLastPoseChangeTick); tick != nil && tick.LongVal > 0 {
			stood = true
		}
	})
	if !stood {
		t.Error("the camel did not stand up on forward input")
	}
}

func TestPlayerBoardsACamelCarryingOneMob(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	s, c := servertest.Join(t, cfg, "Rider", servertest.OpsListing(t, "Rider"))
	servertest.HoldTicks(t, s)
	c.MoveToGround(2.5, 64, 5.5, true)
	s.SetWorldAge(1000)
	c.ChatCommand(`summon minecraft:camel 5.5 64 5.5 {LastPoseTick:0L,Passengers:[{id:"minecraft:cow",NoAI:1b}]}`)
	camel := c.AwaitSpawn(camelType(t))
	s.SetMobBaby(camel.EntityID, false)
	cows := s.MobIDsOfKind("minecraft:cow")
	if len(cows) != 1 {
		t.Fatalf("cows = %v", cows)
	}
	c.Settle()
	c.UseOn(camel.EntityID)
	data := c.ExpectWithinTicks(s, 0, protocol.IDPlaySetPassengers)
	vehicle, riders := servertest.ReadPassengers(c, data)
	if vehicle != camel.EntityID {
		t.Errorf("vehicle %d, want %d", vehicle, camel.EntityID)
	}
	if want := []int32{c.PlayerEntityID, cows[0]}; !slices.Equal(riders, want) {
		t.Errorf("passengers %v, want %v", riders, want)
	}
}
