package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: Entity.load, Entity.saveWithoutId, Entity.setGlowingTag
func TestProjectileAndFixtureLookData(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	r := servertest.NewMetadataRecorder(t, srv, c)
	r.Ticks = 0

	kinds := []string{
		"snowball", "egg", "ender_pearl", "experience_bottle", "splash_potion", "lingering_potion",
		"wind_charge", "breeze_wind_charge", "llama_spit", "shulker_bullet", "fireball", "small_fireball",
		"dragon_fireball", "wither_skull", "end_crystal", "firework_rocket", "leash_knot",
	}
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			typ, _ := registry.EntityTypeID("minecraft:" + kind)
			target := "@e[type=minecraft:" + kind + ",limit=1]"
			if kind == "leash_knot" {
				srv.SetBlock(4, 70, 4, registry.BlockOakFence.DefaultState())
			}
			data := "Glowing:1b,HasVisualFire:1b,NoGravity:1b,Air:100s,fall_distance:2.5d"
			if kind == "snowball" || kind == "firework_rocket" {
				data += ",Silent:1b"
			}
			if kind == "firework_rocket" {
				data += ",Invulnerable:1b,LifeTime:1000"
			}
			packets := r.Run("summon minecraft:" + kind + " 4.5 70 4.5 {" + data + "}")
			id := servertest.SpawnedID(packets, typ)
			if id == 0 {
				t.Fatal("no spawn received")
			}
			checkFlagsMetadata(t, packets, id, protocol.EntityFlagGlowing)
			if got, sent := noGravityIn(t, packets); !sent || !got {
				t.Errorf("spawn metadata NoGravity = %t (sent %t), want true", got, sent)
			}
			fields := map[string]string{
				"Glowing": "1b", "HasVisualFire": "1b", "NoGravity": "1b", "Air": "100s", "fall_distance": "2.5d",
			}
			if kind == "snowball" || kind == "firework_rocket" {
				fields["Silent"] = "1b"
				checkSilentMetadata(t, packets, id, true)
			}
			if kind == "firework_rocket" {
				fields["Invulnerable"] = "1b"
			}
			for key, want := range fields {
				reply := srv.RunRconLine("data get entity " + target + " " + key)
				if len(reply) != 1 || reply[0].Translate != "commands.data.entity.query" ||
					len(reply[0].With) != 2 || reply[0].With[1].Plain() != want {
					var got []string
					for _, text := range reply {
						got = append(got, text.Plain())
					}
					t.Errorf("/data get %s %s = %q, want %s", kind, key, got, want)
				}
			}

			if kind == "snowball" || kind == "firework_rocket" {
				packets = r.Run("data merge entity " + target + " {Glowing:0b,HasVisualFire:0b,Silent:0b,NoGravity:0b}")
				checkFlagsMetadata(t, packets, id, 0)
				checkSilentMetadata(t, packets, id, false)
				if got, sent := noGravityIn(t, packets); !sent || got {
					t.Errorf("cleared metadata NoGravity = %t (sent %t), want false", got, sent)
				}
				packets = r.Run("data merge entity " + target + " {Glowing:1b,HasVisualFire:1b}")
				checkFlagsMetadata(t, packets, id, protocol.EntityFlagGlowing)
				checkFlagsMetadata(t, r.Read(1), id, protocol.EntityFlagGlowing|protocol.EntityFlagOnFire)
				r.Run("data merge entity " + target + " {HasVisualFire:0b}")
				checkFlagsMetadata(t, r.Read(1), id, protocol.EntityFlagGlowing)
			}
			r.Run("kill " + target)
		})
	}
}

// vanilla: FireworkRocketEntity.tick
func TestSilentFireworkLaunch(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Listener", servertest.OpsListing(t, "Listener"))
	servertest.HoldTicks(t, srv)
	launch := registry.SoundEntityFireworkRocketLaunch.Holder().ID
	for _, silent := range []string{"1b", "0b"} {
		c.ChatCommand("summon firework_rocket 4.5 70 4.5 {LifeTime:1000,Silent:" + silent + "}")
		servertest.AwaitSystemChatSaying(t, c, "commands.summon.success")
		sounds, _ := soundsSeen(c, srv, 1)
		if got, want := sounds[launch], silent == "0b"; got != want {
			t.Errorf("Silent:%s launch sound = %t, want %t", silent, got, want)
		}
	}
}
