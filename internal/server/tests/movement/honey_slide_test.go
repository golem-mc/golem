package movement

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

func TestSlidingDownAHoneyBlockObtainsHoneyBlockSlide(t *testing.T) {
	t.Parallel()
	const adv, criterion = "minecraft:adventure/honey_block_slide", "honey_block_slide"
	cases := []struct {
		name string
		x    float64
		step float64
		want bool
	}{
		{"throttled slide against the side", 3.28, 0.1274, true},
		{"too slow against the side", 3.28, 0.0784, false},
		{"clear of the column", 4.5, 0.1274, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Slider")
			honey := servertest.MustState(t, "minecraft:honey_block", nil)
			for y := int32(64); y <= 100; y++ {
				srv.SetBlock(2, y, 0, honey)
			}
			servertest.HoldTicks(t, srv)
			y := 100.5
			c.MoveToGround(tc.x, y, 0.5, false)
			c.Settle()
			for range 25 {
				y -= tc.step
				c.MoveToGround(tc.x, y, 0.5, false)
				c.Settle()
				servertest.RunTicks(t, srv, 1)
			}
			if got := srv.AdvancementObtained("Slider", adv, criterion); got != tc.want {
				t.Errorf("honey_block_slide obtained = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSlidingDownAHoneyBlockResetsFallDistance(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		x          float64
		wantHealth float64
	}{
		{"sliding down honey column", 3.28, 20},
		{"falling clear of honey column", 4.5, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Slider")
			honey := servertest.MustState(t, "minecraft:honey_block", nil)
			stone := servertest.MustState(t, "minecraft:stone", nil)
			srv.SetBlock(3, 63, 0, stone)
			srv.SetBlock(4, 63, 0, stone)
			for y := int32(64); y <= 88; y++ {
				srv.SetBlock(2, y, 0, honey)
			}
			servertest.HoldTicks(t, srv)
			const step = 0.1274
			y := 88.5
			c.MoveToGround(tc.x, y, 0.5, false)
			for y-step > 64 {
				y -= step
				c.MoveToGround(tc.x, y, 0.5, false)
			}
			c.MoveToGround(tc.x, 64, 0.5, true)
			c.Settle()
			if got := srv.PlayerHealth("Slider"); got != tc.wantHealth {
				t.Errorf("health after landing = %v, want %v", got, tc.wantHealth)
			}
		})
	}
}

func TestAnItemSlidesDownAHoneyBlockSide(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Slider")
	c.MoveToGround(8.5, 64, 8.5, true) // out of pickup reach
	c.Settle()
	honey := servertest.MustState(t, "minecraft:honey_block", nil)
	stone := servertest.MustState(t, "minecraft:stone", nil)
	for y := int32(64); y <= 69; y++ {
		srv.SetBlock(0, y, 0, honey)
		srv.SetBlock(0, y, 4, stone)
	}
	servertest.HoldTicks(t, srv)
	slider := srv.SpawnItemEntity(0.5+0.4375+0.125+0.01, 69.0, 0.5, "minecraft:stone", 1)
	faller := srv.SpawnItemEntity(1+0.125+0.01, 69.0, 4.5, "minecraft:stone", 1)
	if slider == 0 || faller == 0 {
		t.Fatal("the items did not spawn")
	}
	itemY := func(id int32) float64 {
		for _, it := range srv.ItemsInDimension(world.DimensionName) {
			if it.ID == id {
				return it.Y - entity.ItemHalfSize
			}
		}
		t.Fatalf("item %d is gone", id)
		return 0
	}
	last := itemY(slider)
	for tick := range 20 {
		servertest.RunTicks(t, srv, 1)
		y := itemY(slider)
		if drop := last - y; tick >= 5 && drop > 0.17 {
			t.Errorf("tick %d: the item beside the honey fell %.4f, want at most 0.17", tick, drop)
		}
		last = y
	}
	if last <= 65.5 {
		t.Errorf("the item beside the honey is at y=%.3f after 20 ticks, want above 65.5", last)
	}
	if y := itemY(faller); y > 64.01 {
		t.Errorf("the item beside the stone is at y=%.3f after 20 ticks, want on the floor at 64", y)
	}
}
