package growth

import (
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

type farmCell struct {
	x, y, z int32
	name    string
	props   map[string]string
}

func TestFarmBlocksChangeUnderRandomTicks(t *testing.T) {
	t.Parallel()
	moist := map[string]string{"moisture": "7"}
	rows := []struct {
		name  string
		cells []farmCell
		ticks int
		act   func(t *testing.T, c *servertest.Client)
		check func(t *testing.T, srv *server.Server, c *servertest.Client)
	}{
		{"nether wart ripens", []farmCell{
			{5, 63, 0, "minecraft:soul_sand", nil},
			{5, 64, 0, "minecraft:nether_wart", map[string]string{"age": "0"}}}, 20000, nil,
			func(t *testing.T, srv *server.Server, c *servertest.Client) {
				if age := servertest.CropsProps(t, srv.BlockAt(5, 64, 0), "minecraft:nether_wart")["age"]; age != "3" {
					t.Errorf("the wart ripened to age=%s, want 3", age)
				}
			}},
		{"cocoa pod ripens", []farmCell{
			{6, 64, 0, "minecraft:jungle_log", nil},
			{5, 64, 0, "minecraft:cocoa", map[string]string{"age": "0", "facing": "east"}}}, 20000, nil,
			func(t *testing.T, srv *server.Server, c *servertest.Client) {
				props := servertest.CropsProps(t, srv.BlockAt(5, 64, 0), "minecraft:cocoa")
				if age := props["age"]; age != "2" {
					t.Errorf("the pod ripened to age=%s, want 2", age)
				}
				if facing := props["facing"]; facing != "east" {
					t.Errorf("the ripened pod faces %s, want it kept east", facing)
				}
			}},
		{"picked berry bush regrows", []farmCell{
			{5, 63, 0, "minecraft:grass_block", nil},
			{5, 64, 0, "minecraft:sweet_berry_bush", map[string]string{"age": "1"}}}, 20000, nil,
			func(t *testing.T, srv *server.Server, c *servertest.Client) {
				if age := servertest.CropsProps(t, srv.BlockAt(5, 64, 0), "minecraft:sweet_berry_bush")["age"]; age != "3" {
					t.Errorf("the picked bush ripened back to age=%s, want 3", age)
				}
			}},
		{"grass dies under dirt", []farmCell{
			{5, 63, 0, "minecraft:grass_block", nil},
			{5, 64, 0, "minecraft:dirt", nil}}, 20000, nil,
			func(t *testing.T, srv *server.Server, c *servertest.Client) {
				dirt := servertest.CropsStateOf(t, "minecraft:dirt", nil)
				servertest.AwaitBlockUpdate(t, c, 5, 63, 0, dirt)
				if got := srv.BlockAt(5, 63, 0); got != dirt {
					t.Errorf("the grass under the dirt = %d, want %d (dirt)", got, dirt)
				}
			}},
		{"grass spreads onto dirt", []farmCell{
			{5, 63, 0, "minecraft:grass_block", nil},
			{6, 63, 0, "minecraft:dirt", nil},
			{6, 63, 1, "minecraft:dirt", nil}}, 20000, nil,
			func(t *testing.T, srv *server.Server, c *servertest.Client) {
				spread := servertest.CropsStateOf(t, "minecraft:grass_block", map[string]string{"snowy": "false"})
				for _, z := range []int32{0, 1} {
					if got := srv.BlockAt(6, 63, z); got != spread {
						t.Errorf("the dirt at (6, 63, %d) = %d, want %d (grass)", z, got, spread)
					}
				}
			}},
		{"farmland dries back to dirt", []farmCell{
			{5, 63, 0, "minecraft:farmland", moist}}, 20000, nil,
			func(t *testing.T, srv *server.Server, c *servertest.Client) {
				dirt := servertest.CropsStateOf(t, "minecraft:dirt", nil)
				servertest.AwaitBlockEventually(t, c, 5, 63, 0, dirt)
				if got := srv.BlockAt(5, 63, 0); got != dirt {
					t.Errorf("the dried farmland = %d, want %d (dirt)", got, dirt)
				}
			}},
		{"a hoe tills the ground", []farmCell{
			{6, 63, 0, "minecraft:dirt", nil}}, 0,
			func(t *testing.T, c *servertest.Client) {
				servertest.GiveFarmItem(t, c, "minecraft:iron_hoe")
				c.UseBlock(6, 63, 0)
			},
			func(t *testing.T, srv *server.Server, c *servertest.Client) {
				farmland := servertest.CropsStateOf(t, "minecraft:farmland", nil)
				servertest.AwaitBlockUpdate(t, c, 6, 63, 0, farmland)
				if got := srv.BlockAt(6, 63, 0); got != farmland {
					t.Errorf("the tilled ground = %d, want %d (farmland)", got, farmland)
				}
			}},
		{"cane grows to three", []farmCell{
			{5, 63, 0, "minecraft:dirt", nil},
			{4, 63, 0, "minecraft:water", nil},
			{5, 64, 0, "minecraft:sugar_cane", nil}}, 40000, nil,
			func(t *testing.T, srv *server.Server, c *servertest.Client) {
				cane := servertest.CropsStateOf(t, "minecraft:sugar_cane", nil)
				for _, y := range []int32{64, 65, 66} {
					if got := srv.BlockAt(5, y, 0); got != cane {
						t.Errorf("the cane at y=%d = %d, want %d (cane)", y, got, cane)
					}
				}
				if got := srv.BlockAt(5, 67, 0); got != 0 {
					t.Errorf("the cane grew a fourth block: %d, want 0 (air)", got)
				}
			}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Camper", servertest.OpsListing(t, "Camper"))
			srv.StopTick()
			servertest.SeedPhysics(t, srv, servertest.CropsSeed)
			srv.SetGameRuleValue(world.RuleRandomTickSpeed.String(), servertest.CropsTickSpeed)
			for _, cell := range row.cells {
				servertest.SetFarmBlock(t, c, srv, cell.x, cell.y, cell.z, cell.name, cell.props)
			}
			if row.act != nil {
				row.act(t, c)
			}
			srv.TickRandomTicks(row.ticks)
			row.check(t, srv, c)
		})
	}
}
