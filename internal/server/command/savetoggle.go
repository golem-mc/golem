package command

var SaveOff = saveToggle("save-off", false, "commands.save.disabled", "commands.save.alreadyOff")

var SaveOn = saveToggle("save-on", true, "commands.save.enabled", "commands.save.alreadyOn")

func saveToggle(name string, on bool, doneKey, alreadyKey string) Command {
	return Command{
		Name:  name,
		Level: PermLevelOwners,
		Build: func() *Node {
			return &Node{
				Type:       NodeLiteral,
				Name:       name,
				Executable: true,
				Required:   PermLevelOwners,
			}
		},
		Run: func(src Source, input string, args []string) error {
			if !src.SetSaving(on) {
				return refuse(src, alreadyKey)
			}
			return feedbackToAdmins(src, doneKey)
		},
	}
}
