package mobs

import (
	"bytes"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

const wolfType = "minecraft:wolf"

func wolfScene(t *testing.T, name string) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, _, c := wolfSceneWith(t, name, servertest.MobTestConfig())
	return srv, c
}

func wolfSceneWith(t *testing.T, name string, cfg *config.Config) (*server.Server, func() *servertest.Client, *servertest.Client) {
	t.Helper()
	srv, connect := servertest.Start(t, cfg, func(s *server.Server) {
		s.SetKeepAlive(time.Hour, time.Hour)
	})
	c := connect().Join(name)
	servertest.HoldTicks(t, srv)
	c.MoveToGround(0.5, 64, 0.5, true)
	srv.GiveSlot(name, player.HotbarSlot, protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:bone"), Count: 64})
	c.Settle()
	return srv, connect, c
}

func tamable(t *testing.T, srv *server.Server, id int32) server.TestTamable {
	t.Helper()
	st, ok := srv.MobTamable(id)
	if !ok {
		t.Fatal("the wolf is not in the herd")
	}
	return st
}

func useAndStatuses(c *servertest.Client, srv *server.Server, id int32) []uint8 {
	c.T.Helper()
	c.UseOn(id)
	var got []uint8
	c.ReadTicks(srv, 1, func(pid int32, data []byte) bool {
		if pid != protocol.IDPlayEntityEvent {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadI32() == id {
			got = append(got, r.ReadU8())
		}
		return false
	})
	return got
}

func TestABoneTamesAWolfAndSitsIt(t *testing.T) {
	t.Parallel()
	srv, c := wolfScene(t, "Owner")
	id := srv.SpawnMob(wolfType, 1.5, 64, 0.5)
	srv.SetMobNoAI(id)
	spent, smoke := 0, 0
	for ; !tamable(t, srv, id).Tame; spent++ {
		if spent == 60 {
			t.Fatal("60 bones did not tame the wolf")
		}
		got := useAndStatuses(c, srv, id)
		switch {
		case len(got) == 1 && got[0] == protocol.EntityEventTamed:
		case len(got) == 1 && got[0] == protocol.EntityEventTameFailed:
			smoke++
		default:
			t.Fatalf("a bone drew statuses %v, want one of smoke or hearts", got)
		}
		if left := srv.InventorySlot("Owner", player.HotbarSlot).Count; int(left) != 64-spent-1 {
			t.Fatalf("after %d bones the hand holds %d, want one spent a click", spent+1, left)
		}
	}
	if smoke != spent-1 {
		t.Errorf("%d clicks, %d smoke, want every click but the last to fail", spent, smoke)
	}
	st := tamable(t, srv, id)
	if st.Owner != protocol.OfflineUUID("Owner").String() {
		t.Errorf("owner = %s, want the clicking player", st.Owner)
	}
	if !st.OrderedToSit {
		t.Error("a freshly tamed wolf stands, want it sitting")
	}
	if hp, _ := srv.MobHealth(id); hp != 40 || st.MaxHealth != 40 {
		t.Errorf("tamed wolf health %v of %v, want 40 of 40", hp, st.MaxHealth)
	}
	before := srv.InventorySlot("Owner", player.HotbarSlot).Count
	if got := useAndStatuses(c, srv, id); len(got) != 0 {
		t.Errorf("a bone on a tame wolf drew statuses %v, want none", got)
	}
	if after := srv.InventorySlot("Owner", player.HotbarSlot).Count; after != before {
		t.Errorf("a bone on a tame wolf was spent: %d to %d", before, after)
	}
	if tamable(t, srv, id).OrderedToSit {
		t.Error("the owner's click did not stand the wolf up")
	}
}

func dist(ax, az, bx, bz float64) float64 { return math.Hypot(ax-bx, az-bz) }

func TestATameWolfFollowsItsOwnerUnlessSitting(t *testing.T) {
	t.Parallel()
	srv, c := wolfScene(t, "Owner")
	walker := srv.SpawnMob(wolfType, 10.5, 64, 0.5)
	sitter := srv.SpawnMob(wolfType, 2.5, 64, 0.5)
	for _, id := range []int32{walker, sitter} {
		srv.TameMobFor(id, "Owner")
	}
	c.UseOn(sitter)
	c.Settle()
	if !tamable(t, srv, sitter).OrderedToSit {
		t.Fatal("the owner's click did not sit the wolf")
	}
	srv.MoveMob(sitter, 10.5, 4.5)
	nearest := math.Inf(1)
	for range 120 {
		servertest.RunTicks(t, srv, 1)
		x, _, z, _ := srv.MobPos(walker)
		nearest = min(nearest, dist(x, z, 0.5, 0.5))
	}
	if nearest > 3 {
		t.Errorf("the standing wolf came no nearer than %.1f blocks to its owner, want within 3", nearest)
	}
	sx, _, sz, _ := srv.MobPos(sitter)
	if sx != 10.5 || sz != 4.5 {
		t.Errorf("the sitting wolf moved to (%v, %v)", sx, sz)
	}
	if !tamable(t, srv, sitter).SittingPose {
		t.Error("the sitting wolf is not in the sitting pose")
	}
}

func TestATameWolfFarFromItsOwnerTeleportsToThem(t *testing.T) {
	t.Parallel()
	srv, _ := wolfScene(t, "Owner")
	id := srv.SpawnMob(wolfType, 15.5, 64, 0.5)
	srv.TameMobFor(id, "Owner")
	servertest.RunTicks(t, srv, 8)
	x, _, z, _ := srv.MobPos(id)
	d := dist(x, z, 0.5, 0.5)
	if d > 5 || (math.Abs(x-0.5) < 2 && math.Abs(z-0.5) < 2) {
		t.Errorf("the wolf stands at (%v, %v), %.1f from its owner, want a spot two or three blocks off", x, z, d)
	}
}

func TestATameWolfIsSavedWithItsOwner(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.LevelName = t.TempDir()
	srv, _, c := wolfSceneWith(t, "Owner", cfg)
	srv.GiveSlot("Owner", player.HotbarSlot, protocol.ItemStack{})
	id := srv.SpawnMob(wolfType, 3.5, 64, 3.5)
	srv.SetMobNoAI(id)
	srv.TameMobFor(id, "Owner")
	c.UseOn(id)
	c.Settle()
	uid, _ := srv.MobUUID(id)
	srv.FlushMobs()
	saved := servertest.SavedMobsByUUID(t, cfg.LevelName)[uuid.MustParse(uid)]
	if saved == nil {
		t.Fatal("the wolf is not in the saved entities")
	}
	words, _ := nbt.Get[nbt.IntArray](saved, "Owner")
	if got := servertest.FixtureUUID(words...); got != protocol.OfflineUUID("Owner") {
		t.Errorf("saved owner = %v, want the owner's UUID", got)
	}
	if sitting, _ := nbt.Get[nbt.Byte](saved, "Sitting"); sitting != 1 {
		t.Errorf("saved Sitting = %d, want 1", sitting)
	}
}

type wolfMeta struct {
	flags            int
	collar           int
	owner            uuid.UUID
	hasOwner         bool
	begging, begTold bool
	angerEnd         int64
	angerTold        bool
}

func readWolfMeta(t *testing.T, r *protocol.Reader) wolfMeta {
	t.Helper()
	entries, ok := servertest.ReadMetadata(r)
	if !ok {
		t.Fatal("wolf metadata did not decode")
	}
	m := wolfMeta{flags: -1, collar: -1}
	if e := servertest.MetaOf(entries, protocol.MetadataIndexTamableFlags); e != nil {
		m.flags = int(e.ByteVal)
	}
	if e := servertest.MetaOf(entries, protocol.MetadataIndexWolfCollar); e != nil {
		m.collar = int(e.VarintVal)
	}
	if e := servertest.MetaOf(entries, protocol.MetadataIndexWolfAngerEnd); e != nil {
		m.angerEnd, m.angerTold = e.LongVal, true
	}
	if e := servertest.MetaOf(entries, protocol.MetadataIndexWolfBegging); e != nil {
		m.begging, m.begTold = e.FlagVal, true
	}
	if e := servertest.MetaOf(entries, protocol.MetadataIndexTamableOwner); e != nil {
		m.hasOwner, m.owner = e.FlagVal, e.UUIDVal
	}
	return m
}

func TestATeleportingWolfAvoidsLavaFireAndWater(t *testing.T) {
	t.Parallel()
	srv, _ := wolfScene(t, "Owner")
	stone := servertest.BlockState(t, "minecraft:stone")
	hazards := []uint16{
		servertest.BlockState(t, "minecraft:lava"),
		servertest.BlockState(t, "minecraft:water"),
		servertest.BlockState(t, "minecraft:fire"),
	}
	for x := int32(-4); x <= 4; x++ {
		for z := int32(-4); z <= 4; z++ {
			for y := int32(62); y <= 65; y++ {
				srv.SetBlock(x, y, z, 0)
			}
			srv.SetBlock(x, 63, z, stone)
			srv.SetBlock(x, 64, z, hazards[(x+z+8)%3])
		}
	}
	id := srv.SpawnMob(wolfType, 15.5, 64, 0.5)
	srv.TameMobFor(id, "Owner")
	servertest.RunTicks(t, srv, 2)
	if x, _, _, _ := srv.MobPos(id); x < 10 {
		t.Errorf("the wolf was put at x=%v, in a hazard", x)
	}
}

func TestATamedWolfsDeathIsToldToItsOwnerOnly(t *testing.T) {
	t.Parallel()
	for _, shown := range []bool{true, false} {
		t.Run(map[bool]string{true: "shown", false: "hidden"}[shown], func(t *testing.T) {
			t.Parallel()
			cfg := servertest.MobTestConfig()
			cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
			srv, connect, owner := wolfSceneWith(t, "Owner", cfg)
			other := connect().Join("Other")
			other.Settle()
			owner.Settle()
			srv.SetGameRule(world.RuleShowDeathMsg.String(), shown)
			id := srv.SpawnMob(wolfType, 1.5, 64, 0.5)
			srv.SetMobNoAI(id)
			if !srv.TameMobFor(id, "Owner") {
				t.Fatal("wolf not tamed")
			}
			identity, ok := srv.MobUUID(id)
			if !ok {
				t.Fatal("wolf has no UUID")
			}
			var want protocol.Buffer
			want.PutText(protocol.Text{Translate: "death.attack.genericKill", With: []protocol.Text{
				servertest.EntityDisplayComponent(wolfType, "entity.minecraft.wolf", uuid.MustParse(identity)),
			}})
			want.PutBool(false)
			srv.KillMob(id)
			servertest.RunTicks(t, srv, 1)
			told := func(c *servertest.Client) (got bool) {
				c.SettleAndCollect(func(pid int32, data []byte) {
					if pid == protocol.IDPlaySystemChat && bytes.Contains(data, []byte("death.attack.genericKill")) {
						got = true
						if !bytes.Equal(data, want.Bytes()) {
							t.Errorf("pet death message = % X, want % X", data, want.Bytes())
						}
					}
				})
				return got
			}
			if got := told(owner); got != shown {
				t.Errorf("owner told %v, want %v", got, shown)
			}
			if told(other) {
				t.Error("a stranger was told of the wolf's death")
			}
		})
	}
}

func TestATamedWolfLandingInALadderCellDiesFromAHighPlace(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, _, owner := wolfSceneWith(t, "Owner", cfg)
	srv.RunLine("fill 4 64 1 4 65 3 stone")
	srv.RunLine("setblock 3 64 2 ladder[facing=west]")
	id := srv.SpawnMob(wolfType, 2.95, 64.3, 2.5)
	if !srv.TameMobFor(id, "Owner") {
		t.Fatal("wolf not tamed")
	}
	identity, ok := srv.MobUUID(id)
	if !ok {
		t.Fatal("wolf has no UUID")
	}
	srv.RunLine("data merge entity " + identity + " {Health:1f,OnGround:0b,Motion:[1d,-0.5d,0d],fall_distance:30d}")
	owner.Settle()
	servertest.RunTicks(t, srv, 1)

	var want protocol.Buffer
	want.PutText(protocol.Text{Translate: "death.fell.accident.generic", With: []protocol.Text{
		servertest.EntityDisplayComponent(wolfType, "entity.minecraft.wolf", uuid.MustParse(identity)),
	}})
	want.PutBool(false)
	var got []byte
	owner.SettleAndCollect(func(pid int32, data []byte) {
		if pid == protocol.IDPlaySystemChat && bytes.Contains(data, []byte("death.")) {
			got = data
		}
	})
	if !bytes.Equal(got, want.Bytes()) {
		t.Errorf("pet death message = %q, want %q", got, want.Bytes())
	}
}

func TestATamedWolfFallingFromARemovedLadderDiesFromAnOtherClimbable(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, _, owner := wolfSceneWith(t, "Owner", cfg)
	srv.RunLine("fill 4 64 1 4 75 3 stone")
	srv.RunLine("fill 3 64 2 3 75 2 ladder[facing=west]")
	id := srv.SpawnMob(wolfType, 3.5, 73.5, 2.5)
	if !srv.TameMobFor(id, "Owner") {
		t.Fatal("wolf not tamed")
	}
	identity, ok := srv.MobUUID(id)
	if !ok {
		t.Fatal("wolf has no UUID")
	}
	srv.RunLine("data merge entity " + identity + " {Health:1f}")
	servertest.RunTicks(t, srv, 1)
	srv.RunLine("fill 3 64 2 3 75 2 air")
	owner.Settle()
	servertest.RunTicks(t, srv, 40)

	var want protocol.Buffer
	want.PutText(protocol.Text{Translate: "death.fell.accident.other_climbable", With: []protocol.Text{
		servertest.EntityDisplayComponent(wolfType, "entity.minecraft.wolf", uuid.MustParse(identity)),
	}})
	want.PutBool(false)
	var got []byte
	owner.SettleAndCollect(func(pid int32, data []byte) {
		if pid == protocol.IDPlaySystemChat && bytes.Contains(data, []byte("death.")) {
			got = data
		}
	})
	if !bytes.Equal(got, want.Bytes()) {
		t.Errorf("pet death message = %q, want %q", got, want.Bytes())
	}
}

func TestAWolfLoadsItsMaxHealthFromItsTameState(t *testing.T) {
	t.Parallel()
	owner := nbt.IntArray{1, 2, 3, 4}
	attrs := func(base float64) nbt.List {
		return nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{nbt.Compound{"id": nbt.String("minecraft:max_health"), "base": nbt.Double(base)}}}
	}
	for _, tc := range []struct {
		name string
		tag  nbt.Compound
		want float64
	}{
		{"owned without attributes", nbt.Compound{"Owner": owner}, 8},
		{"owned with a saved base", nbt.Compound{"Owner": owner, "attributes": attrs(40)}, 40},
		{"untamed with an edited base", nbt.Compound{"attributes": attrs(30)}, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := wolfScene(t, "Loader")
			tc.tag["id"] = nbt.String(wolfType)
			tc.tag["Tags"] = nbt.List{Elem: nbt.TypeString, Items: []nbt.Tag{nbt.String("loaded")}}
			srv.SpawnMobFromTag(tc.tag, 3.5, 64, 3.5)
			for _, line := range []string{"get", "base get"} {
				got := srv.RunLine("attribute @e[tag=loaded,limit=1] minecraft:max_health " + line)
				if len(got) != 1 || got[0].With[len(got[0].With)-1].Plain() != strconv.FormatFloat(tc.want, 'f', 1, 64) {
					t.Errorf("attribute max_health %s = %+v, want %v", line, got, tc.want)
				}
			}
		})
	}
}
