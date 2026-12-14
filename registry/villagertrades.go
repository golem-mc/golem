package registry

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

// TradeCost is an item and count a trade asks for or gives.
type TradeCost struct {
	Item          string
	Count         int32
	CountProvider LootNumber
	// Water is a component predicate: the stack's potion_contents is exactly the water potion.
	Water      bool
	Components nbt.Compound
}

// VillagerTrade is one data-pack villager_trade.
type VillagerTrade struct {
	Wants, Extra, Gives TradeCost
	GivesStack          *protocol.ItemStack
	MaxUses, XP         int32
	MaxUsesProvider     LootNumber
	XPProvider          LootNumber
	Discount            float32
	DiscountProvider    LootNumber
	Variants            []string
	MerchantPredicate   LootCondition
	Modifiers           []LootFunction
	DoublePrice         []string
	DoublePriceTag      string
}

// TradeSet is a data-pack trade_set: Amount offers drawn from Trades.
type TradeSet struct {
	Amount         int
	AmountProvider LootNumber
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
