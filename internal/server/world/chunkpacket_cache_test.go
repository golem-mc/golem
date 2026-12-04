package world

import (
	"bytes"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestChunkPacketCacheTracksOnlyUpdateTagKinds(t *testing.T) {
	w, err := NewWorld(t.TempDir(), NewFlatGenerator())
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	pos := ChunkPos{}
	c, _ := w.Acquire(pos)
	defer w.Release(pos)

	w.SetBlock(1, GroundLevel, 1, registry.BlockHopper.DefaultState())
	hopper := w.EnsureBlockEntity(1, GroundLevel, 1, KindHopper)
	hopper.Use(func(b *BlockEntity) { b.Cooldown = HopperMoveInterval })
	// Set the terrain first so only the block entity insertion invalidates the packet.
	w.SetBlock(2, GroundLevel, 1, registry.BlockOakSign.DefaultState())
	hopperOnly := w.CachedChunkPacket(c)
	sign := w.EnsureBlockEntity(2, GroundLevel, 1, KindSign)
	before := w.CachedChunkPacket(c)
	if before == hopperOnly {
		t.Fatal("inserting a sign did not invalidate the hopper-only chunk packet")
	}

	gen := hopper.useGen.Load()
	hopper.Tick(func(b *BlockEntity) bool {
		b.HopperReady(1)
		return false
	})
	if got := hopper.Cooldown; got != HopperMoveInterval-1 {
		t.Errorf("hopper cooldown = %d after a tick, want %d", got, HopperMoveInterval-1)
	}
	if got := hopper.useGen.Load(); got != gen {
		t.Errorf("cooling hopper advanced useGen from %d to %d", gen, got)
	}
	if w.CachedChunkPacket(c) != before {
		t.Error("cooling hopper invalidated the cached chunk packet")
	}

	const message = "Edited while the hopper cooled"
	sign.Use(func(b *BlockEntity) { b.SignFront.Messages[0] = message })
	after := w.CachedChunkPacket(c)
	if after == before || !bytes.Contains(after.Data(), []byte(message)) {
		t.Error("sign edit did not reach the next cached chunk packet")
	}

	w.SetBlock(3, GroundLevel, 1, registry.BlockDecoratedPot.DefaultState())
	pot := w.EnsureBlockEntity(3, GroundLevel, 1, KindDecoratedPot)
	withPot := w.CachedChunkPacket(c)
	potGen := pot.useGen.Load()
	pot.UseLiveSlots(func(b *BlockEntity) { _ = b.Slots[0] })
	if got := pot.useGen.Load(); got != potGen {
		t.Errorf("read-only UseLiveSlots advanced useGen from %d to %d", potGen, got)
	}
	if w.CachedChunkPacket(c) != withPot {
		t.Error("read-only UseLiveSlots invalidated the cached chunk packet")
	}
	stack := protocol.ItemStack{ItemID: int32(registry.ItemDiamond), Count: 1}
	pot.UseLiveSlots(func(b *BlockEntity) { b.Put(0, stack) })
	if got := pot.useGen.Load(); got == potGen {
		t.Error("slot write through UseLiveSlots did not advance useGen")
	}
	if got := w.CachedChunkPacket(c); got == withPot || !bytes.Contains(got.Data(), []byte("minecraft:diamond")) {
		t.Error("slot write through UseLiveSlots did not reach the next cached chunk packet")
	}
	pot.UseLiveSlots(func(b *BlockEntity) { b.Put(0, protocol.ItemStack{}) })
	w.RemoveBlockEntity(3, GroundLevel, 1)
	w.SetBlock(3, GroundLevel, 1, registry.BlockAir.DefaultState())
	_ = w.CachedChunkPacket(c)

	w.RemoveBlockEntity(2, GroundLevel, 1)
	removed := w.CachedChunkPacket(c)
	if removed == after || !bytes.Equal(removed.Data(), hopperOnly.Data()) {
		t.Error("removing the sign did not restore the hopper-only payload")
	}

	replacement := w.EnsureBlockEntity(2, GroundLevel, 1, KindSign)
	replaced := w.CachedChunkPacket(c)
	if replaced == removed || !bytes.Equal(replaced.Data(), before.Data()) {
		t.Error("replacing the sign did not restore the blank sign payload")
	}
	const replacementMessage = "Written on the replacement"
	replacement.Use(func(b *BlockEntity) { b.SignFront.Messages[0] = replacementMessage })
	if got := w.CachedChunkPacket(c); got == replaced || !bytes.Contains(got.Data(), []byte(replacementMessage)) {
		t.Error("replacement sign edit did not reach the next cached chunk packet")
	}
}

func TestChunkPacketCacheInvalidation(t *testing.T) {
	for _, dimension := range []string{DimensionName, NetherName, EndName} {
		t.Run(dimension, func(t *testing.T) {
			var w *World
			if dimension == DimensionName {
				var err error
				w, err = NewWorld(t.TempDir(), NewFlatGenerator())
				if err != nil {
					t.Fatal(err)
				}
			} else {
				w = NewDimensionWorld(t.TempDir(), dimension == NetherName, NewFlatGenerator())
			}
			defer w.Close()
			c, _ := w.Acquire(ChunkPos{})
			var previous *protocol.CachedPacket
			var previousBytes []byte
			check := func(what string, changed bool) {
				t.Helper()
				got := w.CachedChunkPacket(c)
				if previous != nil {
					if (got != previous) != changed {
						t.Fatalf("%s: changed cache = %v, want %v", what, got != previous, changed)
					}
					if !bytes.Equal(previous.Data(), previousBytes) {
						t.Fatalf("%s: old packet was modified", what)
					}
				}
				if !bytes.Equal(got.Data(), chunkPacketReference(w, c)) {
					t.Fatalf("%s: cached bytes differ from reference", what)
				}
				if w.CachedChunkPacket(c) != got {
					t.Fatalf("%s: unchanged chunk rebuilt its packet", what)
				}
				previous, previousBytes = got, slices.Clone(got.Data())
			}
			check("initial", false)
			w.SetBlock(2, 70, 3, registry.BlockStates["minecraft:stone"])
			check("terrain and heightmap", true)
			w.SetBlock(2, 70, 3, registry.BlockStates["minecraft:stone"])
			check("same block", false)
			w.SetBlock(4, 70, 5, registry.BlockStates["minecraft:oak_sign"])
			be := w.EnsureBlockEntity(4, 70, 5, KindSign)
			check("new entity", true)
			be.Use(func(be *BlockEntity) { be.SignFront.Messages[0] = "Edited without a terrain write" })
			check("update tag", true)
			be.Use(func(be *BlockEntity) { be.SignFront.Messages[0] = "edited without a terrain write" })
			check("same-size update tag", true)
			w.SetBlock(6, 70, 7, registry.BlockStates["minecraft:chest"])
			chest := w.EnsureBlockEntity(6, 70, 7, KindChest)
			check("container", true)
			chest.Use(func(be *BlockEntity) { be.Put(0, protocol.ItemStack{ItemID: int32(registry.ItemDiamond), Count: 1}) })
			check("container contents stay off the wire", false)
			w.mu.Lock()
			c.setCarriedBlockEntity(nbt.Compound{
				"id": nbt.String("minecraft:banner"), "x": nbt.Int(8), "y": nbt.Int(70), "z": nbt.Int(9),
				"CustomName": nbt.String(`"Carried"`),
			})
			w.mu.Unlock()
			check("carried entity", true)
			w.mu.Lock()
			c.removeCarriedBlockEntity(8, 70, 9)
			w.mu.Unlock()
			check("removed carried entity", true)
			w.FlushLighting()
			relight := func(level byte) {
				w.mu.Lock()
				c.blockLight[5] = &[lightArrayLen]byte{level}
				c.invalidateLightForms()
				c.lightGen++
				w.mu.Unlock()
			}
			relight(15)
			check("light only", true)
			be.Use(func(be *BlockEntity) { be.SignFront.Messages[0] = "Edited during a relight" })
			relight(14)
			check("light and update tag", true)
			// The wire entries sit in a 16-entry stack buffer: cross its end.
			for i := range int32(15) {
				x, z := i%8, 10+i/8
				w.SetBlock(x, 71, z, registry.BlockStates["minecraft:chest"])
				w.EnsureBlockEntity(x, 71, z, KindChest)
				if n := i + 3; n == 16 || n == 17 || n == 18 {
					check(fmt.Sprintf("%d entities", n), true)
				}
			}
			be.Use(func(be *BlockEntity) { be.SignFront.Messages[0] = "Edited past the buffer" })
			check("update tag past 16 entities", true)

			var readers sync.WaitGroup
			for range 10 {
				readers.Go(func() {
					if w.CachedChunkPacket(c) != previous {
						t.Error("concurrent reader rebuilt the packet")
					}
				})
			}
			readers.Wait()
		})
	}
}

func TestChunkPacketCacheHitAllocations(t *testing.T) {
	w, err := NewWorld(t.TempDir(), NewFlatGenerator())
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	c, _ := w.Acquire(ChunkPos{})
	check := func(name string, maxAllocs float64) {
		t.Run(name, func(t *testing.T) {
			packet := w.CachedChunkPacket(c)
			allocs := testing.AllocsPerRun(100, func() {
				if w.CachedChunkPacket(c) != packet {
					t.Fatal("unchanged chunk rebuilt its packet")
				}
			})
			if allocs > maxAllocs {
				t.Errorf("cache hit allocated %.0f times, want at most %.0f", allocs, maxAllocs)
			}
		})
	}
	check("0blockentities", 0)
	for i := range int32(10) {
		x, z := i%4, i/4
		w.SetBlock(x, GroundLevel, z, registry.BlockChest.DefaultState())
		w.EnsureBlockEntity(x, GroundLevel, z, KindChest)
	}
	check("10blockentities", 0)
	for i := range int32(4) {
		w.SetBlock(i, GroundLevel+1, 5, registry.BlockCampfire.DefaultState())
		w.EnsureBlockEntity(i, GroundLevel+1, 5, KindCampfire).Use(func(be *BlockEntity) {
			for slot := range be.Slots {
				be.Slots[slot] = protocol.ItemStack{
					ItemID: int32(registry.ItemPorkchop), Count: 1, GlintOverride: protocol.GlintHidden,
				}
			}
		})
	}
	check("4campfiresglint", 0)
	p := NewPhysics(w)
	ride := movingPistonStateOf(dirEast, false)
	dirt := registry.BlockDirt.DefaultState()
	for i := range int32(4) {
		w.SetBlock(i, GroundLevel+1, 7, ride)
		p.pistonRideCreate([3]int32{i, GroundLevel + 1, 7}, ride, dirt, dirEast, true, false)
	}
	check("4pistonrides", 0)
}
