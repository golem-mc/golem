package registry

import "github.com/golem-mc/golem/internal/protocol"

// TradeCost is an item and count a trade asks for or gives.
type TradeCost struct {
	Item  string
	Count int32
	// Water is a component predicate: the stack's potion_contents is exactly the water potion.
	Water bool
}

// VillagerTrade is one data-pack villager_trade with constant numbers.
type VillagerTrade struct {
	Wants, Extra, Gives TradeCost
	GivesStack          *protocol.ItemStack
	MaxUses, XP         int32
	Discount            float32
	Variants            []string
	Modifiers           []LootFunction
	DoublePrice         []string
	DoublePriceTag      string
	Unsupported         bool
}

// TradeSet is a data-pack trade_set: Amount offers drawn from Trades.
type TradeSet struct {
	Amount         int
	Duplicates     bool
	Trades         []VillagerTrade
	RandomSequence string
}

// FindTradeSet returns the trade set of a profession's level, or of the wandering trader's tiers, by its name under minecraft:trade_set ("farmer/level_1").
func FindTradeSet(name string) (TradeSet, bool) {
	if packed := packTradeSets.Load(); packed != nil {
		if set, ok := (*packed)[name]; ok {
			return set, true
		}
	}
	set, ok := tradeSets[name]
	return set, ok
}
