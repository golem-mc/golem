package entities

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: LivingEntity.getPassengerRidingPosition, EntityTypes.HORSE
func TestHorsePassengerAttachmentFollowsScale(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, livingSavedConfig(), "Rider", servertest.OpsListing(t, "Rider"))
	servertest.HoldTicks(t, srv)
	c.Settle()

	const horse = "@e[tag=scaled_horse,limit=1]"
	const rider = "@e[tag=scaled_rider,limit=1]"
	const attachmentY = float64(float32(1.44375))
	c.ChatCommand(`summon horse 6.5 64 6.5 {Age:0,NoAI:1b,NoGravity:1b,Tags:["scaled_horse"]}`)
	servertest.AwaitSystemChatSaying(t, c, "commands.summon.success")
	c.ChatCommand(`summon text_display 8.5 64 6.5 {Tags:["scaled_rider"],text:"Rider"}`)
	servertest.AwaitSystemChatSaying(t, c, "commands.summon.success")
	c.ChatCommand("ride " + rider + " mount " + horse)
	servertest.AwaitSystemChatSaying(t, c, "commands.ride.mount.success")

	pos := func(selector string, axis int) float64 {
		t.Helper()
		field := fmt.Sprintf("Pos[%d]", axis)
		got := livingData(t, c, selector, field)
		value, err := strconv.ParseFloat(strings.TrimSuffix(got, "d"), 64)
		if err != nil {
			t.Fatalf("%s %s = %q: %v", selector, field, got, err)
		}
		return value
	}
	for _, scale := range []int{1, 2} {
		c.ChatCommand(fmt.Sprintf("attribute %s minecraft:scale base set %d", horse, scale))
		servertest.AwaitSystemChatSaying(t, c, "commands.attribute.base_value.set.success")
		servertest.RunTicks(t, srv, 1)

		want := [3]float64{0, attachmentY * float64(scale), 0}
		got := [3]float64{pos(rider, 0) - pos(horse, 0), pos(rider, 1) - pos(horse, 1), pos(rider, 2) - pos(horse, 2)}
		for axis := range want {
			if math.Abs(got[axis]-want[axis]) > 1e-6 {
				t.Errorf("scale %d: rider offset = %v, want %v", scale, got, want)
				break
			}
		}
	}
}
