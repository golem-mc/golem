package command

var Stop = Command{
	Name:  "stop",
	Level: PermLevelOwners,
	Build: stopNode,
	Run:   runStop,
}

const commandStopKey = "commands.stop.stopping"

func stopNode() *Node {
	return &Node{
		Type:       NodeLiteral,
		Name:       "stop",
		Executable: true,
		Required:   PermLevelOwners,
	}
}

func runStop(src Source, input string, args []string) error {
	if err := feedbackToAdmins(src, commandStopKey); err != nil {
		return err
	}
	src.StopServer()
	return nil
}
