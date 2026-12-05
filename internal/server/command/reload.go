package command

var Reload = Command{
	Name:   "reload",
	Level:  PermLevelGamemasters,
	Build:  reloadNode,
	Run:    discardResult(runReload),
	Result: runReload,
}

func reloadNode() *Node {
	return &Node{Type: NodeLiteral, Name: "reload", Required: PermLevelGamemasters, Executable: true}
}

func runReload(src Source, _ string, _ []string) (int32, error) {
	if err := feedbackToAdmins(src, "commands.reload.success"); err != nil {
		return 0, err
	}
	return 0, reportReload(src, src.DataPacks().ReloadAll())
}
