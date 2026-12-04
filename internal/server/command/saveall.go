package command

// SaveAll is the /save-all command.
var SaveAll = Command{
	Name:  "save-all",
	Level: PermLevelOwners,
	Build: saveAllNode,
	Run:   runSaveAll,
}

// The translation keys the /save-all command answers with.
// vanilla: SaveAllCommand
const (
	saveAllSavingKey  = "commands.save.saving"
	saveAllSuccessKey = "commands.save.success"
	saveAllFailedKey  = "commands.save.failed"
)

// saveAllNode builds the /save-all command tree, matching the vanilla
// report: the command runs bare, and takes the flush literal.
// vanilla: SaveAllCommand.register
func saveAllNode() *Node {
	return &Node{
		Type:       NodeLiteral,
		Name:       "save-all",
		Executable: true,
		Required:   PermLevelOwners,
		Children: []*Node{{
			Type:       NodeLiteral,
			Name:       "flush",
			Executable: true,
			Required:   PermLevelOwners,
		}},
	}
}

// runSaveAll runs /save-all. The tree offers only the bare command and the
// flush literal, so args is empty or "flush". A plain save writes in the
// background; flush returns once every file is written.
// vanilla: SaveAllCommand
func runSaveAll(src Source, input string, args []string) (int32, error) {
	if err := src.Feedback(saveAllSavingKey); err != nil {
		return 0, err
	}
	if !src.SaveAll(len(args) > 0) {
		return 0, refuse(src, saveAllFailedKey)
	}
	return resultOf(1, feedbackToAdmins(src, saveAllSuccessKey))
}
