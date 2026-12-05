package command

var Deop = Command{
	Name:  "deop",
	Level: PermLevelAdmins,
	Build: deopNode,
	Run:   runDeop,
}

func deopNode() *Node {
	return &Node{
		Type:     NodeLiteral,
		Name:     "deop",
		Required: PermLevelAdmins,
		Children: []*Node{
			{
				Type:        NodeArgument,
				Name:        "targets",
				Executable:  true,
				Parser:      ParserGameProfile,
				EntityArg:   profileTargets(),
				Suggests:    AskServerSuggestion,
				Completions: EntityCompletions,
			},
		},
	}
}

func runDeop(src Source, input string, args []string) (int32, error) {
	if len(args) == 0 {
		return 0, nil
	}
	return changeOp(src, input, args, false)
}
