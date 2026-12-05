package rules

import "github.com/golem-mc/golem/registry"

type CopperStatueClick int

const (
	CopperStatuePass CopperStatueClick = iota
	CopperStatueRevive
	CopperStatuePose
)

var nextCopperGolemPose = map[string]string{"standing": "sitting", "sitting": "running", "running": "star", "star": "standing"}

func CopperStatueClickOf(state uint16, held registry.Item) (CopperStatueClick, uint16) {
	block := registry.BlockOf(state)
	if !block.InGroup(registry.GroupCopperGolemStatue) {
		return CopperStatuePass, state
	}
	_, waxed := block.Unwaxed()
	_, weathers := block.Scraped()
	if held.InTag(registry.ItemTagIDAxes) {
		if waxed || weathers {
			return CopperStatuePass, state
		}
		return CopperStatueRevive, state
	}
	if !waxed && held == registry.ItemHoneycomb {
		return CopperStatuePass, state
	}
	next, ok := registry.WithProp(state, registry.PropCopperGolemPose, nextCopperGolemPose[registry.StateValue(state, registry.PropCopperGolemPose)])
	if !ok {
		return CopperStatuePass, state
	}
	return CopperStatuePose, next
}
