package server

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/google/uuid"
)

func TestSavedEntitiesGolden(t *testing.T) {
	s, _ := newCommandBenchServer(t, 0)
	dim := s.dimensionByName("minecraft:the_nether")
	nether := dim.w
	lines := []string{
		`item 4 70 4 {Item:{id:"minecraft:stone",count:1}}`,
		`arrow 4 70 4`,
		`experience_orb 4 70 4 {Value:3s}`,
		`tnt 4 70 4 {fuse:80s}`,
		`falling_block 4 70 4 {BlockState:{Name:"minecraft:sand"},Time:1}`,
		`painting 4 70 4 {variant:"minecraft:kebab",facing:2b}`,
		`item_frame 6 70 4 {Facing:2b}`,
		`oak_boat 4 70 4`,
		`minecart 4 70 4`,
		`armor_stand 4 70 4`,
		`pig 4 70 4 {Passengers:[{id:"minecraft:end_crystal",UUID:[I;0,0,0,99]}]}`,
		`end_crystal 4 70 4`,
		`mannequin 4 70 4`,
		`marker 4 70 4`,
		`snowball 4 70 4`,
		`area_effect_cloud 4 70 4`,
		`firework_rocket 4 70 4`,
		`eye_of_ender 4 70 4`,
		`evoker_fangs 4 70 4`,
	}
	for i, l := range lines {
		s.RunRconLine(fmt.Sprintf(`execute in minecraft:the_nether run summon %s`, withUUID(l, i+1)))
	}
	hash := func(parts ...[]byte) string {
		h := sha256.New()
		for _, p := range parts {
			h.Write(p)
		}
		return fmt.Sprintf("%x", h.Sum(nil))
	}
	tagBytes := func(tags []nbt.Tag) []byte {
		var b []byte
		for _, tag := range tags {
			b, _ = nbt.AppendEncode(b, "", tag)
		}
		return b
	}
	pos := world.ChunkPos{}
	saved := tagBytes(s.liveEntityTags()[nether][pos])
	for nether.ChunkLoaded(pos) {
		nether.Release(pos)
		nether.FlushSaves()
	}
	departures := s.sweepDepartingEntities()
	p := &player.Player{UUID: uuid.New(), EntityID: s.nextEntity()}
	p.SetPosition(player.Position{X: 2.5, Y: float64(world.GroundLevel), Z: 4.5})
	c := &client{srv: s, player: p, sentViewWorld: nether, sentView: newChunkSet(pos, 2)}
	c.sentView.add(pos)
	c.dim.Store(dim)
	c.out = &mailbox{c: c, wake: make(chan struct{}, 1)}
	s.assignPlayerSlot(c)
	s.clients[p.UUID] = c
	t.Cleanup(func() { s.mu.Lock(); clear(s.clients); s.mu.Unlock() })
	drain := func() []byte {
		var packets []byte
		c.out.mu.Lock()
		for _, o := range c.out.queue {
			packets = append(packets, byte(o.id), byte(o.id>>8))
			packets = append(packets, o.data...)
			if o.shared != nil {
				packets = append(packets, o.shared.Data()...)
			}
		}
		c.out.queue = nil
		c.out.mu.Unlock()
		return packets
	}

	in := s.resetMobTickInputs()
	known := s.readMobTickInputs(in)
	fx := newMobEffects(s)
	fx.departures = departures
	s.stepOffDepartingVehicles(fx.departures)
	s.mobsMu.Lock()
	tick := mobDimTick{s: s, dim: dim, h: dim.mobs, w: nether, known: known, prepared: true}
	tick.leaveUnloadedChunks(&fx, in)
	s.mobsMu.Unlock()
	fx.apply(s, in)
	nether.FlushSaves()
	leave := drain()
	file, _, err := nether.LoadChunkEntities(pos)
	if err != nil {
		t.Fatal(err)
	}
	if n := passengerCount(file, "minecraft:pig"); n != 1 {
		t.Fatalf("saved pig carries %d passengers", n)
	}
	if n := pigs(dim); n != 0 {
		t.Fatalf("%d pigs stay in the herd after the unload", n)
	}
	woken, fresh := s.wakeChunkOnce(dim, pos)
	if !fresh {
		t.Fatal("the unloaded chunk did not wake")
	}
	s.registerWake(woken)
	if n := pigs(dim); n != 1 {
		t.Fatalf("%d pigs in the herd after the wake, want 1", n)
	}
	packets := drain()
	got := []string{hash(saved), hash(tagBytes(file)), hash(leave), hash(packets)}
	want := []string{
		"fcdd0ce7e288fcdacbd56b391e9d46ef21403c8e9858aca46891dcac6bc15612",
		"b506db4fd6f7df838ae7affaaa35c030e5abd1f5611632fa1e350436e7d61119",
		"e5ed0d98e9536228939d55f2cd37c914261aa9378467197ce995c37518273e3d",
		"f924f9dd2bfdb475da2230dcb6bb52589a8eb4e1394d218ffe00dfdd5447b72b",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("departures %d hashes %q", len(departures), got)
	}
}

func withUUID(line string, n int) string {
	id := fmt.Sprintf("UUID:[I;0,0,0,%d]", n)
	if strings.HasSuffix(line, "}") {
		return line[:len(line)-1] + "," + id + "}"
	}
	return line + " {" + id + "}"
}

func passengerCount(file []nbt.Tag, id string) int {
	for _, tag := range file {
		c, ok := tag.(nbt.CompoundTag)
		if !ok {
			continue
		}
		if got, _ := nbt.Get[nbt.String](c.Entries(), "id"); string(got) == id {
			list, _ := nbt.Get[nbt.List](c.Entries(), "Passengers")
			return len(list.Items)
		}
	}
	return 0
}

func pigs(dim *dimension) int {
	n := 0
	for _, m := range dim.mobs.herd {
		if m.Type == entity.TypePig {
			n++
		}
	}
	return n
}
