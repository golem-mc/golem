package registry

// PotionID returns the ID a potion_contents component names the potion by, or false for a name the registry does not carry.
func PotionID(name string) (int32, bool) {
	name = Qualify(name)
	for id, potion := range potions {
		if potion.Name == name {
			return int32(id), true
		}
	}
	return 0, false
}

// MustPotion is PotionID for names this package is generated with.
func MustPotion(name string) int32 {
	id, ok := PotionID(name)
	if !ok {
		panic("unknown potion " + name)
	}
	return id
}

// PotionName returns the name a potion ID travels under, or false for an ID the registry does not carry.
func PotionName(id int32) (string, bool) {
	if id < 0 || int(id) >= len(potions) {
		return "", false
	}
	return potions[id].Name, true
}

// PotionEffects returns the effects drinking the potion named by the ID a potion_contents component carries gives, in the order the potion hands them out.
func PotionEffects(id int32) []EffectSpec {
	if id < 0 || int(id) >= len(potions) {
		return nil
	}
	return potions[id].Effects
}

// PotionTagMembers returns a potion tag's names in registry tag order.
func PotionTagMembers(tag string) ([]string, bool) {
	return CurrentTagLookup().PotionTagMembers(tag)
}

func (lookup *TagLookup) PotionTagMembers(tag string) ([]string, bool) {
	return lookup.builtinTagMembers("minecraft:potion", tag, PotionName)
}

// PotionTagID indexes a potion tag, with built-in IDs stable across reloads.
type PotionTagID uint16

var basePotionTagNames = builtinTagNames("minecraft:potion")

// PotionTagOf returns the ID of a potion tag or an ID with no members for an unknown name.
func PotionTagOf(tag string) PotionTagID { return tagsNow.Load().potionTable.id(tag) }

// PotionInTag reports whether the potion ID belongs to the tag.
func PotionInTag(id int32, tag PotionTagID) bool {
	return tagsNow.Load().potionTable.InTag(id, tag)
}

// Typed IDs of the built-in potion tags.
var (
	PotionTagIDDousesFire                  = mustPotionTag("minecraft:douses_fire")
	PotionTagIDExtinguishesEntities        = mustPotionTag("minecraft:extinguishes_entities")
	PotionTagIDHurtsWaterSensitiveEntities = mustPotionTag("minecraft:hurts_water_sensitive_entities")
	PotionTagIDRehydratesAxolotls          = mustPotionTag("minecraft:rehydrates_axolotls")
	PotionTagIDTradeable                   = mustPotionTag("minecraft:tradeable")
)

func mustPotionTag(tag string) PotionTagID {
	id := PotionTagOf(tag)
	if id == unknownTag {
		panic("registry: unknown potion tag " + tag)
	}
	return id
}
