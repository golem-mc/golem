package entities

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: Entity.baseTick, LivingEntity.aiStep, ServerChunkCache.tick
func TestArmorStandShowsFireAfterContactTick(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		block string
		fire  string
	}{{"lava", "300s"}, {"campfire", "100s"}} {
		t.Run(tc.block, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
			servertest.HoldTicks(t, srv)
			srv.RunLine("tick freeze")
			srv.RunLine("setblock 5 64 5 " + tc.block)
			c.Settle()
			c.ChatCommand(`summon minecraft:armor_stand 5.5 64 5.5 {Glowing:1b,Tags:["firecheck"]}`)
			stand := c.ExpectArmorStandSpawn()
			if stand.Flags != protocol.EntityFlagGlowing {
				t.Fatalf("spawn flags = %#x, want glowing without fire", stand.Flags)
			}

			step := func() []uint8 {
				t.Helper()
				srv.RunLine("tick step 1")
				// One game step, then one frozen tick for the tracker.
				var flags []uint8
				c.ReadTicks(srv, 2, func(id int32, data []byte) bool {
					if id != protocol.IDPlayEntityMetadata {
						return false
					}
					r := protocol.NewReader(data)
					if r.ReadVarInt() != stand.EntityID {
						return false
					}
					if value, ok := servertest.ReadEntityFlags(r); ok {
						flags = append(flags, value)
					}
					return false
				})
				return flags
			}
			flags := step()
			fire := standCommandText(t, c, "data get entity @e[tag=firecheck,limit=1] Fire", "commands.data.entity.query").With[1].Plain()
			if fire != tc.fire {
				t.Errorf("Fire after contact = %s, want %s", fire, tc.fire)
			}
			if len(flags) != 0 {
				t.Fatalf("flags after contact = %#x, want no update with the game frozen", flags)
			}
			want := []uint8{protocol.EntityFlagGlowing | protocol.EntityFlagOnFire}
			if flags := step(); !slices.Equal(flags, want) {
				t.Fatalf("flags after the next step = %#x, want %#x", flags, want)
			}
		})
	}
}

// vanilla: BaseFireBlock.entityInside, ArmorStand.hurtServer
func TestArmorStandZeroBurningTimeInFire(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	srv.SetBlock(5, 63, 5, registry.BlockNetherrack.DefaultState())
	srv.SetBlock(5, 64, 5, registry.BlockFire.DefaultState())
	c.ChatCommand("summon minecraft:armor_stand 5.5 64 5.5")
	c.ExpectArmorStandSpawn()
	standCommandText(t, c, "attribute "+livingStand+" minecraft:burning_time base set 0", "commands.attribute.base_value.set.success")

	servertest.RunTicks(t, srv, 1)
	if got := standLivingData(t, c, "Fire"); got != "0s" {
		t.Errorf("Fire after one tick = %s, want 0s", got)
	}
	if got := standLivingData(t, c, "Health"); got != "20.0f" {
		t.Errorf("Health after one tick = %s, want 20.0f", got)
	}
}

// vanilla: Entity.baseTick, Entity.setSharedFlagOnFire, ServerEntity.sendDirtyEntityData
func TestArmorStandFireMetadataReachesExistingWatchers(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand(`summon minecraft:armor_stand 5.5 64 5.5 {Invulnerable:1b,Glowing:1b}`)
	stand := c.ExpectArmorStandSpawn()
	if stand.Flags != protocol.EntityFlagGlowing {
		t.Fatalf("spawn flags = %#x, want glowing without fire", stand.Flags)
	}

	expectFlags := func(want uint8) {
		t.Helper()
		if !c.ReadTicks(srv, 3, func(id int32, data []byte) bool {
			if id != protocol.IDPlayEntityMetadata {
				return false
			}
			r := protocol.NewReader(data)
			if r.ReadVarInt() != stand.EntityID {
				return false
			}
			entries, ok := servertest.ReadMetadata(r)
			if !ok {
				t.Fatal("invalid armor stand metadata")
			}
			for _, e := range entries {
				if e.Index == protocol.MetadataIndexEntityFlags {
					if e.ByteVal != want {
						t.Fatalf("flags = %#x, want %#x", e.ByteVal, want)
					}
					return true
				}
			}
			return false
		}) {
			t.Fatalf("no metadata updating stand flags to %#x", want)
		}
	}

	srv.SetBlock(5, 64, 5, registry.BlockLava.DefaultState())
	expectFlags(protocol.EntityFlagGlowing | protocol.EntityFlagOnFire)
	// An unchanged burning flag must not be sent every tick.
	c.ExpectNoneWithinTicks(srv, 3, servertest.PacketAbout(stand.EntityID, protocol.IDPlayEntityMetadata))
	srv.SetBlock(5, 64, 5, registry.BlockWater.DefaultState())
	expectFlags(protocol.EntityFlagGlowing)
	c.ExpectNoneWithinTicks(srv, 3, servertest.PacketAbout(stand.EntityID, protocol.IDPlayEntityMetadata))

	// The /data reply preserves the current fire flag until a tick; expiry
	// must then compare with the flag that tick sent.
	c.ChatCommand(`data merge entity @e[type=minecraft:armor_stand,limit=1] {Fire:2s,NoGravity:1b}`)
	expectFlags(protocol.EntityFlagGlowing)
	expectFlags(protocol.EntityFlagGlowing | protocol.EntityFlagOnFire)
	expectFlags(protocol.EntityFlagGlowing)

	// Expiry of actual fire must preserve the HasVisualFire override.
	c.ChatCommand(`data merge entity @e[type=minecraft:armor_stand,limit=1] {Fire:2s,HasVisualFire:1b}`)
	expectFlags(protocol.EntityFlagGlowing)
	expectFlags(protocol.EntityFlagGlowing | protocol.EntityFlagOnFire)
	c.ExpectNoneWithinTicks(srv, 3, servertest.PacketAbout(stand.EntityID, protocol.IDPlayEntityMetadata))
}

// vanilla: Entity.baseTick, ArmorStand.hurtServer
func TestMarkerArmorStandFireExpires(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand(`summon minecraft:armor_stand 5.5 64 5.5 {Marker:1b,Fire:2s,Tags:["markcheck"]}`)
	stand := c.ExpectArmorStandSpawn()
	fire := func() string {
		t.Helper()
		return standCommandText(t, c, "data get entity @e[tag=markcheck,limit=1] Fire", "commands.data.entity.query").With[1].Plain()
	}
	sawFlags := func(want uint8) bool {
		return c.ReadTicks(srv, 1, func(id int32, data []byte) bool {
			if id != protocol.IDPlayEntityMetadata {
				return false
			}
			r := protocol.NewReader(data)
			if r.ReadVarInt() != stand.EntityID {
				return false
			}
			flags, ok := servertest.ReadEntityFlags(r)
			if !ok {
				t.Fatalf("metadata packet carries no entity flags")
			}
			return flags&protocol.EntityFlagOnFire == want
		})
	}
	// Tracking runs before the step, so a tick tells the flag the tick
	// before it set.
	servertest.RunTicks(t, srv, 1)
	if got := fire(); got != "1s" {
		t.Fatalf("Fire after one tick = %s, want 1s", got)
	}
	if !sawFlags(protocol.EntityFlagOnFire) {
		t.Fatalf("on-fire bit not sent on the second tick")
	}
	if !sawFlags(0) {
		t.Fatalf("on-fire bit not cleared after fire expired")
	}
	if got := fire(); got != "0s" {
		t.Fatalf("Fire after two ticks = %s, want 0s", got)
	}
}
