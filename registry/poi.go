package registry

var poiTypeOfBlock = func() [BlockCount]string {
	var types [BlockCount]string
	for block, typ := range map[Block]string{
		BlockBlastFurnace: "armorer", BlockSmoker: "butcher", BlockCartographyTable: "cartographer",
		BlockBrewingStand: "cleric", BlockComposter: "farmer", BlockBarrel: "fisherman",
		BlockFletchingTable: "fletcher", BlockCauldron: "leatherworker", BlockLavaCauldron: "leatherworker",
		BlockWaterCauldron: "leatherworker", BlockPowderSnowCauldron: "leatherworker",
		BlockLectern: "librarian", BlockStonecutter: "mason", BlockLoom: "shepherd",
		BlockSmithingTable: "toolsmith", BlockGrindstone: "weaponsmith", BlockBell: "meeting",
		BlockBeehive: "beehive", BlockBeeNest: "bee_nest", BlockNetherPortal: "nether_portal",
		BlockLodestone: "lodestone", BlockTestInstanceBlock: "test_instance",
	} {
		types[block] = "minecraft:" + typ
	}
	for b := range Block(BlockCount) {
		if b.InGroup(GroupBed) && b != BlockStrawBed {
			types[b] = "minecraft:home"
		}
		if b >= BlockLightningRod && b <= BlockWaxedOxidizedLightningRod {
			types[b] = "minecraft:lightning_rod"
		}
	}
	return types
}()

var poiStates = func() [StateCount]bool {
	var states [StateCount]bool
	for state := range uint16(StateCount) {
		typ := poiTypeOfBlock[BlockOf(state)]
		states[state] = typ != "" && (typ != "minecraft:home" || StateProps(state)["part"] == "head")
	}
	return states
}()

// IsPOI reports whether the block state is a point of interest.
func IsPOI(state uint16) bool { return int(state) < len(poiStates) && poiStates[state] }

// POITypeOf is the registry id of a block state's point-of-interest type, "" for none.
func POITypeOf(state uint16) string {
	if !IsPOI(state) {
		return ""
	}
	return poiTypeOfBlock[BlockOf(state)]
}

var poiIDOfBlock = func() [BlockCount]int32 {
	var ids [BlockCount]int32
	for i := range ids {
		ids[i] = -1
	}
	for b, typ := range poiTypeOfBlock {
		if typ == "" {
			continue
		}
		if id, ok := PointOfInterestID(typ); ok {
			ids[b] = id
		}
	}
	return ids
}()

// PointOfInterestTagID indexes a point-of-interest type tag, with built-in IDs stable across reloads.
type PointOfInterestTagID uint16

var basePOITagNames = builtinTagNames("minecraft:point_of_interest_type")

// PointOfInterestTagOf returns the ID of a point-of-interest type tag or an ID with no members for an unknown name.
func PointOfInterestTagOf(tag string) PointOfInterestTagID { return tagsNow.Load().poiTable.id(tag) }

// PointOfInterestTypeInTag reports whether the point-of-interest type name belongs to the tag.
func PointOfInterestTypeInTag(name string, tag PointOfInterestTagID) bool {
	id, ok := PointOfInterestID(name)
	return ok && tagsNow.Load().poiTable.InTag(id, tag)
}

// POITypeInTag reports whether a block state's point-of-interest type belongs to the tag.
func POITypeInTag(state uint16, tag PointOfInterestTagID) bool {
	if !IsPOI(state) {
		return false
	}
	return tagsNow.Load().poiTable.InTag(poiIDOfBlock[BlockOf(state)], tag)
}

// Typed IDs of the built-in point-of-interest type tags.
var (
	PointOfInterestTagIDAcquirableJobSite = mustPointOfInterestTag("minecraft:acquirable_job_site")
	PointOfInterestTagIDBeeHome           = mustPointOfInterestTag("minecraft:bee_home")
	PointOfInterestTagIDVillage           = mustPointOfInterestTag("minecraft:village")
)

func mustPointOfInterestTag(tag string) PointOfInterestTagID {
	id := PointOfInterestTagOf(tag)
	if id == unknownTag {
		panic("registry: unknown point of interest tag " + tag)
	}
	return id
}
