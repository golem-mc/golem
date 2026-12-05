package command

var SaveAll = Command{
	Name:  "save-all",
	Level: PermLevelOwners,
	Build: saveAllNode,
	Run:   runSaveAll,
}

const (
	saveAllSavingKey  = "commands.save.saving"
	saveAllSuccessKey = "commands.save.success"
	saveAllFailedKey  = "commands.save.failed"
)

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

func runSaveAll(src Source, input string, args []string) error {
	if err := src.Feedback(saveAllSavingKey); err != nil {
		return err
	}
	if !src.SaveAll(len(args) > 0) {
		return refuse(src, saveAllFailedKey)
	}
	return feedbackToAdmins(src, saveAllSuccessKey)
}
