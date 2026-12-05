package levelgen

type FortressPieceSave struct {
	ID          string
	BB          BoundingBox
	Orientation int
	GenDepth    int
	Flag        string
	FlagValue   bool
	Seed        int32
	HasSeed     bool
}

var fortressPieceIDs = [...]string{
	FortressBridgeStraight:        "minecraft:nebs",
	FortressBridgeCrossing:        "minecraft:nebcr",
	FortressRoomCrossing:          "minecraft:nerc",
	FortressStairsRoom:            "minecraft:nesr",
	FortressMonsterThrone:         "minecraft:nemt",
	FortressCastleEntrance:        "minecraft:nece",
	FortressSmallCorridor:         "minecraft:nesc",
	FortressSmallCorridorCrossing: "minecraft:nescsc",
	FortressRightTurn:             "minecraft:nescrt",
	FortressLeftTurn:              "minecraft:nesclt",
	FortressCorridorStairs:        "minecraft:neccs",
	FortressTBalcony:              "minecraft:nectb",
	FortressStalkRoom:             "minecraft:necsr",
	FortressEndFiller:             "minecraft:nebef",
}

var fortressOrientation = [4]int{2, 3, 0, 1}

func (s *FortressStart) SavedPieces() []FortressPieceSave {
	out := make([]FortressPieceSave, len(s.pieces))
	for i, p := range s.pieces {
		sp := FortressPieceSave{ID: fortressPieceIDs[p.Kind], BB: p.bb, Orientation: fortressOrientation[p.dir], GenDepth: p.depth}
		switch p.Kind {
		case FortressMonsterThrone:
			sp.Flag, sp.FlagValue = "Mob", p.placed.Load()
		case FortressRightTurn, FortressLeftTurn:
			sp.Flag, sp.FlagValue = "Chest", p.NeedsChest && !p.placed.Load()
		case FortressEndFiller:
			sp.Seed, sp.HasSeed = p.Seed, true
		}
		out[i] = sp
	}
	return out
}
